package stages

import (
	"context"
	"encoding/json"
	"maps"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/jihoon22-lee/CODEYE/internal/guide"
	"github.com/jihoon22-lee/CODEYE/internal/worker/stages/stagedoc"
	"github.com/jihoon22-lee/CODEYE/internal/worker/stagetools"
)

func executionStage(stage string) bool {
	return stage == "test" || stage == "app" || stage == "load"
}

// One trial log per conversation. A completed command can only be attached
// to a plan that already existed. Neither finish nor a later retry can
// rewrite the expected value after seeing the output.
type trialLog struct {
	mu       sync.Mutex
	scope    map[string]guide.Entry
	problems func() []guide.Entry
	hand     *guide.Hand
	evidence *evidence
	stage    string
	mask     func(string) string
	records  []stagedoc.Trial
	fields   map[string][]string // Empty for literal application output. Fixed across repeats.
}

func (l *trialLog) pending() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	left := maps.Clone(l.scope)
	for _, t := range l.records {
		if t.Observed() {
			delete(left, t.ProblemID)
		} else {
			left[t.ProblemID] = nil
		}
	}
	return slices.Sorted(maps.Keys(left))
}

func (l *trialLog) Definitions() []stagetools.Definition {
	text := func(label string) map[string]any { return map[string]any{"type": "string", "description": label} }
	spec, _ := json.Marshal(map[string]any{
		"type": "object", "additionalProperties": false, "required": []string{"action", "problem_id"},
		"properties": map[string]any{
			"action":           map[string]any{"type": "string", "enum": []string{"plan", "observe", "repeat"}},
			"format":           map[string]any{"type": "string", "enum": []string{"fields", "line"}, "description": "Plan only. Default fields: identical ordered name=value fields in all four lines. Use line only when testing the exact text produced by the application."},
			"problem_id":       text("An assigned problem ID, or a new problem already recorded here."),
			"expected":         text("Plan only. Exact single output line expected for correct application behaviour under the original condition."),
			"control":          text("Plan only. Name the ordinary input on the same path, the one factor changed and the important values held fixed. Isolate the alleged cause from other limits or changes in timing."),
			"control_expected": text("Plan only. Exact output line expected from the ordinary input."),
			"experiment":       text("Observe only. Command ID of the original condition."),
			"actual":           text("Observe only. Exact observed line in the experiment output."),
			"normal":           text("Observe only. A different command ID for the normal control."),
			"control_actual":   text("Observe only. Exact observed line from the control."),
		}})
	return []stagetools.Definition{{Name: "trial", Description: "Plan an experiment before running it. Then attach observed values from two completed commands. If the control failed because of an incorrect setup, repeat once with only the same problem_id after correcting setup.", InputSchema: spec}}
}

var observationKey = regexp.MustCompile(`^[a-zA-Z][a-zA-Z_0-9]*$`)

// In a measurement script both inputs need the same projection, including
// on exceptions. Compare the original lines only, never rewritten values.
func observationFields(line string) []string {
	var names []string
	seen := make(map[string]bool)
	for part := range strings.SplitSeq(line, " ") {
		k, v, ok := strings.Cut(part, "=")
		if !ok || !observationKey.MatchString(k) || seen[k] || v == "" ||
			strings.IndexFunc(v, unicode.IsSpace) >= 0 || strings.IndexFunc(v, unicode.IsControl) >= 0 || strings.ContainsAny(v, "<>\"'`") ||
			v == "?" || v == "..." || v == "…" {
			return nil
		}
		names = append(names, k)
		seen[k] = true
	}
	return names
}

func (l *trialLog) instructions(id string) stagetools.Result {
	s := "계획을 저장했다. 원래 조건과 정상 입력을 각각 새로 실행하고 출력 한 줄씩을 그대로 연결한다."
	if keys := l.fields[id]; len(keys) > 0 {
		s += " 두 입력 모두 예외가 발생해도 다음 항목만 같은 순서로 출력한다. " + strings.Join(keys, ", ")
	}
	return stagetools.Result{Text: s}
}

func (l *trialLog) source(id string) guide.Entry {
	if p := l.scope[id]; p != nil {
		return p
	}
	for _, p := range l.problems() {
		if p.Str("id") == id {
			return p
		}
	}
	return nil
}

func (l *trialLog) quote(command, text string, plan *stagedoc.Trial) bool {
	c, ok := l.evidence.command(command)
	if !ok || c.Stage != l.stage || !c.Finished() || c.ExitCode == nil || *c.ExitCode != 0 || !plan.AfterPlan(c.ID, c.StartedAt) || c.EndedAt == nil ||
		c.OutputDropped != 0 || c.OutputBytes > maxSavedOutput || !stagedoc.TrialText(text) || l.mask(text) != text {
		return false
	}
	for line := range strings.SplitSeq(l.evidence.output(command), "\n") {
		if strings.TrimSpace(line) == text {
			return true
		}
	}
	return false
}

func (l *trialLog) Call(_ context.Context, name string, raw json.RawMessage) stagetools.Result {
	l.mu.Lock()
	defer l.mu.Unlock()
	var in struct {
		Action string `json:"action"`
		Format string `json:"format"`
		stagedoc.Trial
	}
	if name != "trial" || json.Unmarshal(orEmpty(raw), &in) != nil || in.ProblemID == "" {
		return refusedText(refuseArguments, "action과 problem_id를 적는다")
	}
	i, attempts := -1, 0
	for n, q := range l.records {
		if q.ProblemID == in.ProblemID {
			i, attempts = n, attempts+1
		}
	}
	switch in.Action {
	case "plan":
		p := l.source(in.ProblemID)
		if p == nil || i >= 0 || p.Str("result_item") == guide.ItemImprovement {
			return refusedText(refuseEntry, "배정받은 문제나 방금 기록한 새 문제의 id로 한 번만 계획한다")
		}
		t := stagedoc.Trial{ProblemID: in.ProblemID, Condition: normalized(p.Str("condition")), Expected: in.Expected, Control: in.Control, ControlExpected: in.ControlExpected}
		for _, text := range []string{t.Condition, t.Expected, t.Control, t.ControlExpected} {
			if !stagedoc.TrialText(text) || text != l.mask(text) {
				return refusedText(refuseEntry, "발생 조건과 정상 입력, 기대 출력 두 값을 각각 짧은 한 줄로 확인한다")
			}
		}
		if t.Condition == t.Control || in.Experiment != "" || in.Normal != "" || in.Actual != "" || in.ControlActual != "" {
			return refusedText(refuseEntry, "관측 전에 원래 조건과 구별되는 정상 입력을 정한다")
		}
		var keys []string
		switch in.Format {
		case "", "fields":
			keys = observationFields(t.Expected)
			if len(keys) == 0 || !slices.Equal(keys, observationFields(t.ControlExpected)) {
				return refusedText(refuseEntry, "두 기대값에 같은 순서로 이름=값 항목을 한 칸씩 띄어 쓴다. 이름은 영문자로 시작하며 영문, 숫자, 밑줄을 쓴다. 따옴표, 공백, 자리표시자가 없는 실제 값을 정한다. 예를 들어 result=ok count=1 과 result=ok count=2. 제품의 출력 문구 자체를 시험할 때만 format=line을 쓴다")
			}
		case "line":
			// The literal wording, including punctuation, is the test subject.
		default:
			return refusedText(refuseArguments, "계측값에는 format=fields, 제품 출력 문구 자체에는 format=line을 쓴다")
		}
		if l.scope[t.ProblemID] == nil && !l.hand.BindTrialCondition(t.ProblemID, t.Condition) {
			return refusedText(refuseEntry, "문제의 발생 조건이 바뀌었다. 현재 기록과 정상 대조를 다시 확인하고 계획한다")
		}
		if len(keys) > 0 {
			if l.fields == nil {
				l.fields = map[string][]string{}
			}
			l.fields[t.ProblemID] = keys
		}
		t.PlannedAt = time.Now().UTC()
		t.CommandsAtPlan = len(l.evidence.commands())
		l.records = append(l.records, t)
		return l.instructions(t.ProblemID)
	case "repeat":
		var fields map[string]json.RawMessage
		if attempts != 1 || json.Unmarshal(raw, &fields) != nil || len(fields) != 2 || fields["action"] == nil || fields["problem_id"] == nil {
			return refusedText(refuseEntry, "정상 대조가 어긋난 시험만 같은 기대값과 조건으로 한 번 더 계획한다. action과 problem_id만 보낸다")
		}
		t, ok := l.records[i].Repeat(time.Now().UTC(), len(l.evidence.commands()))
		if !ok {
			return refusedText(refuseEntry, "완료된 정상 대조가 예상과 다를 때만 다시 계획한다")
		}
		l.records = append(l.records, t)
		return l.instructions(t.ProblemID)
	case "observe":
		if i < 0 || in.Format != "" || l.records[i].Observed() || in.Expected != "" || in.Control != "" || in.ControlExpected != "" || in.Experiment == in.Normal {
			return refusedText(refuseEntry, "먼저 계획하고 서로 다른 두 명령의 관측값만 기록한다. 계획과 관측은 바꿀 수 없다")
		}
		t := &l.records[i]
		if keys := l.fields[in.ProblemID]; len(keys) > 0 && (!slices.Equal(keys, observationFields(in.Actual)) || !slices.Equal(keys, observationFields(in.ControlActual))) {
			return refusedText(refuseEntry, "관측 항목이나 표기가 계획과 다르다. 기대값과 입력은 유지하고 시험 코드의 출력 형식만 맞춘 뒤 두 조건을 다시 실행한다. 예외일 때도 같은 순서로 이름=값 항목만 쓴다. "+strings.Join(keys, ", "))
		}
		if !l.quote(in.Experiment, in.Actual, t) || !l.quote(in.Normal, in.ControlActual, t) {
			return refusedText(refuseEntry, "계획 뒤 이 대화에서 정상 종료한 두 명령과 대조한다. 실패한 시험 장치의 오류는 근거로 쓸 수 없다. 판정 대신 결과 값을 한 줄로 출력하고 그대로 인용한다")
		}
		t.Experiment, t.Actual, t.Normal, t.ControlActual = in.Experiment, in.Actual, in.Normal, in.ControlActual
		if t.ControlActual != t.ControlExpected {
			if attempts == 1 {
				return stagetools.Result{Text: "앞선 두 관측을 저장했다. 정상 대조가 달라 재현 근거에 쓸 수 없다. 시험 준비가 잘못된 경우에만 준비를 바로잡고 action=repeat와 problem_id로 한 번 더 계획할 수 있다. 제품의 동작이나 기대값을 바꾸지 않는다."}
			}
			return stagetools.Result{Text: "다시 관측한 정상 대조도 기대와 다르다. 두 기록을 유지하고 확인하지 못한 범위를 남긴다."}
		}
		return stagetools.Result{Text: "두 명령에서 관측을 확인했다. 관련 점검 결과에 두 명령 번호와 문제 id를 연결한다."}
	}
	return refusedText(refuseArguments, "action은 plan, observe 또는 repeat다")
}

package stages

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/guide"
	"github.com/jihoon22-lee/CODEYE/internal/worker/stages/stagedoc"
	"github.com/jihoon22-lee/CODEYE/internal/worker/stagetools"
)

// The recording tools' names.
const (
	toolRecord  = "record"
	toolRecords = "records"
	toolFinish  = "finish"
)

// Codes of recording calls that were not carried out.
const (
	refuseEntry     = "invalid_entry"
	refuseFinish    = "not_finished"
	refuseWords     = "form_words"
	refuseStore     = "record_not_stored"
	refuseFinished  = "conversation_finished"
	refuseOutput    = "output_limit"
	refuseArguments = "invalid_arguments"
)

// finishRefusals is how often a finish that leaves something open is sent
// back: a model that forgot goes on, one that insists is taken at its word
// and the platform decides the status.
const finishRefusals = 2

// A partial that leaves something open is sent back once in a stage whose
// records can say not_tried: what a model did not get to is not yet
// something that could not be tried. A conversation with less than retryTime
// left ends as it says.
const (
	partialRefusals = 1
	retryTime       = 5 * time.Minute
	// maxNamed and maxWhy bound what a finish that is sent back names.
	maxNamed = 40
	maxWhy   = 200
)

// pen is the recording set of one conversation: what it records goes into
// the stage's book, and finish is its last word.
type pen struct {
	annotation   annotationSheet
	trials       *trialLog
	askedTrials  bool
	subjects     map[string]guide.Entry
	requests     map[string]string
	observations []stagedoc.Trial
	causes       map[string]stagedoc.Cause
	recordMu     sync.Mutex
	direct       bool
	referee      bool
	usage        *documentReader
	terms        map[string]usageDocument
	read         *reviewEvidence
	citations    *documentReader
	review       *reviewEvidence
	rules        *documentReader
	stage        *guide.Stage
	hand         *guide.Hand
	// open lists what the records still leave open for this conversation.
	open func() []guide.Gap
	// mask hides secret values in what finish says; the book masks entries.
	mask func(string) string
	// unseen lists the screens used without a picture kept, nil without a
	// browser.
	unseen func() []string
	// unanswered lists what the last analysis left and no record answers for,
	// nil without one.
	unanswered func() []guide.Entry
	// left is the time the conversation still has.
	left func() time.Duration

	mu   sync.Mutex
	said *guide.Proposal
	// draft is the finish that was sent back for its words alone.
	draft *guide.Proposal
	// sentBack counts the refused finishes by the status they named.
	sentBack map[string]int
	// pictures: the conversation was asked for the pictures it left out;
	// tests: it was asked for the tests it could not run; earlier: it was
	// asked for what the last analysis left.
	pictures, tests, earlier bool
	done                     chan struct{}
}

func newPen(stage *guide.Stage, hand *guide.Hand, open func() []guide.Gap, mask func(string) string, left func() time.Duration) *pen {
	return &pen{stage: stage, hand: hand, open: open, mask: mask, left: left, sentBack: map[string]int{}, done: make(chan struct{})}
}

// finished is what the conversation said when it ended the stage, or nil.
func (p *pen) finished() *guide.Proposal {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.said
}

// last is finished for a conversation that says no more: a finish that was
// only to be put in other words counts as it was.
func (p *pen) last() *guide.Proposal {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.said == nil {
		return p.draft
	}
	return p.said
}

func (p *pen) Definitions() []stagetools.Definition {
	if p.annotation != nil {
		return p.annotation.definitions()
	}
	list := map[string]any{"type": "string", "enum": p.stage.Lists, "description": "The list's name."}
	text := func(s string) map[string]any { return map[string]any{"type": "string", "description": s} }
	schema := func(required []string, props map[string]any) json.RawMessage {
		b, err := json.Marshal(map[string]any{"type": "object", "properties": props, "required": required})
		if err != nil {
			panic(err)
		}
		return b
	}
	record := map[string]any{"list": list, "entry": map[string]any{"type": "object", "description": "The entry, in the form given for this stage."}}
	if p.requests != nil {
		record["trial_stage"] = map[string]any{"type": "string", "enum": []string{"test", "app", "load"}, "description": "Applicable execution for this claim: a new test, an application journey, or a concurrent/restart check."}
		record["needs_trial"] = map[string]any{"type": "boolean", "description": "Execution is needed to settle this condition, for example a restart, competing updates or an observed user action."}
	}
	if p.usage != nil {
		fields := map[string]any{
			"basis":           map[string]any{"type": "string", "enum": []string{"caller", "contract", "example", "entry"}},
			"condition":       map[string]any{"type": "string", "enum": []string{"ordinary", "exception", "prior_read"}, "description": "Use prior_read only when the claim requires an older value to be used after a change. A rule violated even on the current value does not require a prior read."},
			"location":        text("One location from entry.locations showing that the application or its callers support this input and order."),
			"quote":           text("Exact source showing how this input can arise, or the public operation that must enforce a documented constraint. A helper signature does not establish that."),
			"read_location":   text("For prior_read only. Where the earlier value is read and kept."),
			"read_quote":      text("For prior_read only. Source showing that original read."),
			"change_location": text("For prior_read only. Where that state can change before use."),
			"change_quote":    text("For prior_read only. Source showing that intervening change. Use location and quote for the actual subsequent use of the old value."),
			"rule_location":   text("Location from entry.locations for the behavior the product should guarantee in this case."),
			"rule_quote":      text("A distinct excerpt read there showing the expected behavior. Use a documented rule, existing test, caller or necessary invariant, never the expectation of the generated trial."),
		}
		for _, term := range p.terms {
			if term.kind == "setup" {
				fields["setup"] = map[string]any{"type": "string", "enum": []string{"stated", "prepared"}, "description": "For a setup promise only. Use stated for an expressly supported starting environment, prepared only if it fails even after preparation."}
			}
			if term.kind == "setup" || term.checkScope() {
				fields["scope_location"] = text("For stated setup or document.check_scope, the document location governing the starting condition or the input under review.")
				fields["scope_quote"] = text("Exact text establishing the scope. For document.check_scope, cite the qualifying clause separately from the promised effect in rule_quote.")
			}
		}
		record["use"] = schema([]string{"basis", "condition", "location", "quote", "rule_location", "rule_quote"}, fields)
	} else if p.subjects != nil {
		record["common_cause"] = schema([]string{"location", "cause", "trigger", "effect"}, map[string]any{
			"location": text("One source line in both the original claim and the verdict, in file:line form."),
			"cause":    text("The exact faulty operation or rule."),
			"trigger":  text("Specific input, preconditions and execution path."),
			"effect":   text("User-visible result for that input."),
		})
	}
	if p.citations != nil {
		record["quote"] = text("For promises only, the exact sentence or clause read at entry.location supporting the condition and expected result. Put it outside entry.")
	}
	if p.review != nil {
		required := []string{"condition", "impact", "path", "observed"}
		fields := map[string]any{
			"condition": text("The exact original triggering condition, including the input."),
			"impact":    text("The exact originally claimed impact."),
			"path":      text("How that input reaches the cited check, naming both files for calls across files."),
			"observed":  text("What the cited code or command establishes for that same input. Check every citation in this conversation. For code, read the original and cited lines. For commands, inspect each cited result."),
		}
		if p.rules != nil {
			required = append(required, "behavior")
			fields["behavior"] = map[string]any{"type": "string", "enum": []string{"present", "absent", "unknown"}, "description": "Does the original behavior occur on the same input? Answer independently of whether it is intended."}
			fields["rule_location"] = text("For present only. A location in entry.locations explicitly requiring this result on this input, independent of the reported implementation.")
			fields["rule_quote"] = text("For present only. Quote the exact requirement or existing test read there. An absent requirement is not a refutation.")
			if p.review.problem.Str("promise_id") != "" {
				fields["document"] = schema([]string{"relation"}, map[string]any{
					"relation":       map[string]any{"type": "string", "enum": []string{"matches", "limited", "conflict", "unknown"}, "description": "For present only. Does the cited promise itself require this behavior, explicitly limit its scope, conflict with another current instruction, or remain unclear?"},
					"location":       text("For limited, the disputed passage within promise_location. Include it in entry.locations."),
					"quote":          text("For limited, the original clause read there."),
					"scope_location": text("For limited, the documented restriction on that promise. Include it in entry.locations."),
					"scope_quote":    text("For limited, the distinct passage read there specifying the governing version, input or exception."),
				})
			}
		}
		record["comparison"] = schema(required, fields)
	}
	return []stagetools.Definition{
		{Name: toolRecord, Description: "Record one entry of one list. The same name again replaces the entry.", InputSchema: schema([]string{"list", "entry"}, record)},
		{Name: toolRecords, Description: "Show what is recorded so far.", InputSchema: schema([]string{}, map[string]any{"list": list})},
		{Name: toolFinish, Description: "End this stage once everything is recorded.", InputSchema: schema([]string{"status"}, map[string]any{
			"status":  map[string]any{"type": "string", "enum": []string{guide.StatusDone, guide.StatusPartial, guide.StatusNotDone, guide.StatusNotApplicable}, "description": "How the stage ended."},
			"reason":  text("Why it is not done. Needed unless status is done."),
			"unblock": text("What the user has to do so that it can be done. Needed for not_done."),
		})},
	}
}

func (p *pen) Call(_ context.Context, name string, args json.RawMessage) stagetools.Result {
	if p.annotation != nil && name != toolFinish {
		return p.annotation.submit(name, args)
	}
	switch name {
	case toolRecord:
		return p.record(args)
	case toolRecords:
		var in struct {
			List string `json:"list"`
		}
		if json.Unmarshal(orEmpty(args), &in) != nil {
			return refusedText(refuseArguments, "list는 글이다")
		}
		b, faults := p.hand.Records(in.List)
		if faults != nil {
			return faultText(faults)
		}
		return stagetools.Result{Text: string(b)}
	case toolFinish:
		return p.finish(args)
	}
	return stagetools.Refused(stagetools.RefuseUnknownTool, name)
}

func orEmpty(args json.RawMessage) json.RawMessage {
	if len(args) == 0 {
		return json.RawMessage(`{}`)
	}
	return args
}

// A peer may use hypotheses to decide what to read. Its own citations
// must still have been inspected through its private reader.
func (p *pen) inspected(list string, raw json.RawMessage) bool {
	var entry guide.Entry
	if json.Unmarshal(raw, &entry) != nil {
		return false
	}
	if list == "checks" && p.stage.ID == "code_review" && entry.Str("focus") != "errors" {
		return false
	}
	if list != listProblems && list != listVerdicts && list != "checks" {
		return true
	}
	if list == listProblems || list == listVerdicts && entry.Str("verdict") == guide.VerdictByCode {
		if len(entry.Strs("locations")) == 0 {
			return false
		}
	}
	p.read.mu.Lock()
	defer p.read.mu.Unlock()
	if list == "checks" && entry.Str("result") == "missing" && len(p.read.lines) == 0 {
		return false
	}
	if list == listVerdicts && entry.Str("verdict") == guide.VerdictByCode && p.subjects != nil {
		places := p.subjects[entry.Str("problem_id")].Strs("locations")
		if len(places) > 0 && !slices.ContainsFunc(places, p.read.saw) {
			return false
		}
	}
	for _, at := range entry.Strs("locations") {
		if !p.read.saw(at) {
			return false
		}
	}
	for _, path := range entry.Strs("files") {
		if len(p.read.lines[path]) == 0 {
			return false
		}
	}
	return true
}

func (p *pen) record(args json.RawMessage) stagetools.Result {
	p.recordMu.Lock()
	defer p.recordMu.Unlock()
	var in struct {
		TrialStage string          `json:"trial_stage"`
		NeedsTrial bool            `json:"needs_trial"`
		Cause      *commonCause    `json:"common_cause"`
		List       string          `json:"list"`
		Entry      json.RawMessage `json:"entry"`
		Comparison comparison      `json:"comparison"`
		Quote      string          `json:"quote"`
		Use        *usageSource    `json:"use"`
	}
	if json.Unmarshal(orEmpty(args), &in) != nil || in.List == "" || len(in.Entry) == 0 {
		return refusedText(refuseArguments, "list에 목록 이름, entry에 JSON 객체 하나를 준다")
	}
	if p.usage != nil {
		var v guide.Entry
		if in.List != listVerdicts || json.Unmarshal(in.Entry, &v) != nil || p.subjects[v.Str("problem_id")] == nil {
			return refusedText(refuseEntry, "list는 verdicts다. entry.problem_id에 이번 대화의 ID를 그대로 적는다. 배정된 ID · "+strings.Join(slices.Sorted(maps.Keys(p.subjects)), ", "))
		}
		id := v.Str("problem_id")
		retry := func(reason string) stagetools.Result {
			return refusedText(refuseEntry, "problem_id "+id+" · "+reason+" 근거가 부족하면 use를 생략하고 entry에 같은 problem_id, verdict=unconfirmed, occurs와 확인하지 못한 이유(reason)를 적는다.")
		}
		if in.Cause != nil || in.NeedsTrial || in.TrialStage != "" || !useDecision(v) {
			return retry("verdict는 confirmed_by_code 또는 unconfirmed다. 코드로 확정할 때는 entry.locations에 구현 위치를 포함한다. severity, evidence, common_cause와 시험 요청 필드는 생략한다.")
		}
		if v.Str("verdict") == guide.VerdictByCode {
			if reason := p.usage.useGap(v, in.Use); reason != "" {
				return retry(reason)
			}
			if doc, ok := p.terms[id]; ok {
				if reason := p.usage.documentGap(v, in.Use, doc); reason != "" {
					return retry(reason)
				}
			}
		}
	}
	if p.trials != nil && p.stage.ID == "test" && in.List == "checks" {
		var check guide.Entry
		if json.Unmarshal(in.Entry, &check) == nil {
			if check.Str("origin") == "existing" || check.Str("origin") == "new" && !p.trials.evidence.made(check.Str("test_path")) {
				return refusedText(refuseEntry, "기존 시험은 기본 검사에 이미 반영했다. 작업 사본에 새로 만든 시험의 결과만 new로 적고 추가 시험이 없으면 no_test와 이유를 쓴다")
			}
			for _, id := range check.Strs("evidence") {
				if c, ok := p.trials.evidence.command(id); !ok || c.Stage != p.stage.ID || !c.Finished() {
					return refusedText(refuseEntry, "이 단계에서 실제로 끝난 추가 시험의 명령 번호를 적는다")
				}
			}
		}
	}
	if p.subjects != nil && in.List == listVerdicts {
		var v guide.Entry
		if json.Unmarshal(in.Entry, &v) != nil {
			return refusedText(refuseArguments, "entry에 판정 기록 하나를 준다")
		}
		if p.referee && excludesProblem(v.Str("verdict")) {
			return refusedText(refuseEntry, "이견을 검토하는 대화에서는 문제를 제외하지 않는다. 반대 근거와 남은 의문은 unconfirmed의 reason에 적는다.")
		}
		if p.requests != nil && (in.NeedsTrial || in.TrialStage != "") && excludesProblem(v.Str("verdict")) {
			return refusedText(refuseEntry, "실행이 필요한 문제는 먼저 제외할 수 없다. unconfirmed에 대조할 조건을 남기고 실행을 요청한다.")
		}
		if v.Str("verdict") == guide.VerdictReproduced {
			id := v.Str("problem_id")
			bound := slices.ContainsFunc(p.observations, func(q stagedoc.Trial) bool {
				return q.Condition == normalized(p.subjects[id].Str("condition")) && q.Supports(id, v.Strs("evidence"))
			})
			if !bound || p.subjects[id].Str("result_item") == guide.ItemImprovement {
				return refusedText(refuseEntry, "재현 판정에는 이 문제의 발생 조건과 일치하는 실행 관측이 필요하다. 정상 대조가 기댓값과 일치하고 원래 조건은 달라야 한다. evidence에 두 명령을 모두 적는다. 관측이 없으면 confirmed_by_code나 unconfirmed로 남긴다")
			}
		}
	}
	if p.direct && !p.inspected(in.List, in.Entry) {
		return refusedText(refuseEntry, "근거가 이 대화에서 확인한 범위를 벗어났다. read_file로 실제 호출 경로와 인용 범위를 직접 읽고 배정받은 기능의 파일과 줄만 인용한다. 읽을 수 없으면 이유와 함께 not_tried 또는 unconfirmed로 남긴다.")
	}
	var source stagedoc.RequirementSource
	if p.citations != nil && in.List == listFiles {
		var e guide.Entry
		if json.Unmarshal(in.Entry, &e) == nil && e.Str("result") == "read" && !p.citations.sawText(e.Str("path")) {
			return refusedText(refuseEntry, "읽었다고 기록하려면 이 문서나 폴더 안의 원문을 read_file로 직접 확인한다. 읽지 않았으면 skipped와 이유를 적는다.")
		}
	}
	if p.citations != nil && in.List == listPromises {
		var ok bool
		source, ok = p.citations.confirm(in.Entry, in.Quote)
		if !ok {
			return refusedText(refuseEntry, "해당 줄을 직접 읽고, 그 약속의 조건과 결과가 있는 원문을 줄 범위와 함께 기록한다. quote는 entry 밖의 문자열이다. 근거가 없으면 약속으로 쓰지 않는다.")
		}
	}
	if p.review != nil && in.List == listVerdicts {
		checked, gap := p.review.compare(in.Entry, in.Comparison, p.rules)
		if gap != "" {
			return refusedText(refuseEntry, gap)
		}
		in.Entry = checked
	}
	out, faults, err := p.hand.Record(in.List, in.Entry)
	if p.subjects != nil && in.List == listVerdicts && err == nil && faults == nil {
		p.noteCause(in.Entry, in.Cause)
		if p.requests != nil {
			var e guide.Entry
			if json.Unmarshal(in.Entry, &e) == nil {
				id := e.Str("problem_id")
				delete(p.requests, id)
				if executionStage(in.TrialStage) {
					p.requests[id] = in.TrialStage
				} else if in.NeedsTrial {
					p.requests[id] = "auto"
				}
			}
		}
	}
	if source.ID != "" && err == nil && faults == nil {
		p.citations.keep(source)
	}
	text := ""
	switch {
	case err != nil:
		return refusedText(refuseStore, "플랫폼이 기록을 저장하지 못했다. 한 번 더 기록한다")
	case faults != nil:
		return faultText(faults)
	case len(out.Words) > 0 && p.left() >= retryTime:
		return inOtherWords(out.Words, "같은 이름으로 다시 기록한다")
	case out.Dropped:
		text = fmt.Sprintf("뺐다. %s에는 이제 %d건이 있다.", in.List, out.Count)
	case out.Replaced:
		text = fmt.Sprintf("바꿔 기록했다. %s %d건.", in.List, out.Count)
	default:
		text = fmt.Sprintf("기록했다. %s %d건.", in.List, out.Count)
	}
	if out.Own {
		text += " 이름, 종류, 확인 방법은 사람이 적은 그대로 두고 위치만 바꿨다."
	}
	if out.Masked {
		text += " 비밀 값으로 보이는 글자는 가렸다."
	}
	return stagetools.Result{Text: text}
}

func (p *pen) finish(args json.RawMessage) stagetools.Result {
	var in guide.Proposal
	if json.Unmarshal(orEmpty(args), &in) != nil {
		return refusedText(refuseArguments, "status, reason, unblock은 글이다")
	}
	in.Status, in.Reason, in.Unblock = strings.TrimSpace(in.Status), p.sentence(in.Reason), p.sentence(in.Unblock)
	switch {
	case !guide.ValidStatus(in.Status):
		return refusedText(refuseFinish, "status는 done, partial, not_done, not_applicable 가운데 하나다")
	case in.Status != guide.StatusDone && in.Reason == "":
		return refusedText(refuseFinish, "reason에 막은 것의 이름과 못 한 일을 적는다")
	case in.Status == guide.StatusNotDone && in.Unblock == "":
		return refusedText(refuseFinish, "unblock에 사용자가 할 일을 적는다")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.said != nil {
		return stagetools.Result{Text: "이미 끝냈다. 더 할 일이 없다."}
	}
	if p.trials != nil && !p.askedTrials && in.Status == guide.StatusDone {
		if left := p.trials.pending(); len(left) > 0 {
			p.askedTrials = true
			return refusedText(refuseFinish, "대조를 마치지 않은 문제 id가 있다. 각각 codeye_trial로 계획과 두 관측 결과를 기록한다. 확인할 수 없으면 partial과 이유를 적는다. "+strings.Join(left, ", "))
		}
	}
	var gaps []guide.Gap
	var unseen []string
	if p.sentBack[in.Status] < p.refusals(in.Status) {
		if p.unseen != nil && !p.pictures {
			unseen = p.unseen()
		}
		if gaps = p.open(); len(gaps)+len(unseen) > 0 {
			p.sentBack[in.Status]++
			p.pictures = p.pictures || len(unseen) > 0
		}
	}
	notRun, before := p.notRun(in.Status), p.leftBefore(in.Status)
	p.tests, p.earlier = p.tests || len(notRun) > 0, p.earlier || len(before) > 0
	if len(gaps)+len(unseen)+len(notRun)+len(before) > 0 {
		return refusedText(refuseFinish, p.leftOpen(in.Status, gaps, unseen, notRun, before))
	}
	if p.draft == nil && in.Status != guide.StatusDone && p.left() >= retryTime {
		if words := p.hand.FormWords(in.Reason, in.Unblock); len(words) > 0 {
			p.draft = &in
			return inOtherWords(words, "다시 끝낸다")
		}
	}
	p.said = &in
	close(p.done)
	return stagetools.Result{Text: "단계를 끝냈다. 더 할 일이 없다."}
}

// refusals is how often a finish with status is sent back while something is
// open.
func (p *pen) refusals(status string) int {
	switch {
	case p.annotation != nil:
		if status == guide.StatusDone && p.left() >= retryTime {
			return 1
		}
		return 0
	case len(p.stage.Skips) > 0 && p.left() < retryTime:
		return 0
	case status == guide.StatusDone:
		return finishRefusals
	case status == guide.StatusPartial && len(p.stage.Skips) > 0:
		return partialRefusals
	}
	return 0
}

// notRun are the tests the conversation could not run, until it was asked
// for them: once, and with time to run them. The tests another conversation
// left are not its to run.
func (p *pen) notRun(status string) []guide.Entry {
	if p.tests || !p.retries(status) {
		return nil
	}
	return p.hand.NotRun()
}

// leftBefore is what the last analysis left and no record answers for, until
// the conversation was asked for it: once, and with time to look.
func (p *pen) leftBefore(status string) []guide.Entry {
	if p.earlier || p.unanswered == nil || !p.retries(status) {
		return nil
	}
	return p.unanswered()
}

// retries reports a finish that leaves time to do something more, and does not
// say that nothing can be done.
func (p *pen) retries(status string) bool {
	return p.left() >= retryTime && (status == guide.StatusDone || status == guide.StatusPartial)
}

// leftOpen is what a finish that is sent back is answered with.
func (p *pen) leftOpen(status string, gaps []guide.Gap, unseen []string, notRun, before []guide.Entry) string {
	if p.annotation != nil && len(gaps) > 0 {
		return gaps[0].String() + " 아직 제출하지 않은 기록만 적은 뒤 끝낸다. 자료가 모자라면 partial과 이유를 적는다."
	}
	lines := []string{"done으로 끝내기에는 남은 것이 있다."}
	if status == guide.StatusPartial {
		lines[0] = "partial로 끝내기 전에 더 해 볼 것이 있다."
	}
	if len(p.stage.Skips) == 0 {
		for _, g := range gaps {
			lines = append(lines, "- "+g.String())
		}
		for _, e := range notRun {
			lines = append(lines, "- "+e.Str("name")+"("+e.Str("command_id")+"): "+shorter(e.Str("note"), maxWhy))
		}
		if len(notRun) > 0 {
			lines = append(lines, "  돌리지 못한 테스트다. 막은 것을 없애고 다시 돌려 같은 name으로 적는다. 이미 다시 돌렸으면 두 기록의 name을 같게 고친다.")
		}
		last := "마저 하고 기록한 다음 다시 끝낸다. 할 수 없으면 partial과 이유로 끝낸다."
		if len(before) > 0 {
			if domain.Stage(p.stage.ID) == domain.StageDocuments && len(gaps) == 0 {
				// Only a question: a promise that is gone leaves nothing to do.
				lines[0], last = "끝내기 전에 확인할 것이 있다.", "확인한 다음 다시 끝낸다."
			}
			lines = append(lines, askedBefore(before)...)
		}
		return strings.Join(append(lines, last), "\n")
	}
	var skipped []string
	for _, g := range gaps {
		var open []string
		for _, n := range g.Names {
			if why, ok := g.Skipped[n]; ok {
				skipped = append(skipped, strings.TrimSuffix("  - "+n+": "+shorter(why, maxWhy), ": "))
			} else {
				open = append(open, n)
			}
		}
		if len(open) > 0 {
			lines = append(lines, "- "+g.What+": "+strings.Join(atMost(open, maxNamed), ", ")+". 해 보지 않고 not_tried로만 적지 않는다.")
		}
	}
	if len(skipped) > 0 {
		lines = append(lines, "- not_tried로 적은 것:")
		lines = append(lines, atMost(skipped, maxNamed)...)
		key := strings.Join(p.stage.Records[p.stage.Skips[0]], ", ")
		stage := domain.Stage(p.stage.ID)
		if p.stage.Commands == guide.CommandsNone && (stage == domain.StageConformance || stage == domain.StageCodeReview) {
			// A read-only reviewer cannot substitute a test double for the missing implementation.
			lines = append(lines, "  실제 호출 경로와 최종 결과를 원문, 구현, 기존 시험 기록에서 다시 찾는다. 근거가 있으면 같은 "+key+
				"로 다시 기록한다. 근거가 없으면 확인한 범위와 필요한 자료를 남기고 not_tried를 유지한다. 중간 값만으로 최종 동작을 추정하지 않는다.")
		} else {
			lines = append(lines, "  이 컴퓨터에 없는 운영체제, 장치, 브라우저, 권한이나 바깥 계정 때문이 아니면 지금 해 본다. 자료, 로컬 서버, 저장소, 가짜 명령이 없는 것은 이유가 아니다. 만들어서 해 본다. "+
				"해 본 뒤 같은 "+key+"로 다시 기록하면 바뀐다.")
		}
	}
	if len(unseen) > 0 {
		lines = append(lines, "- 저장한 화면이 없는 화면 항목: "+strings.Join(atMost(unseen, maxNamed), ", ")+". 브라우저로 화면을 저장하고, 그 항목의 기록을 screenshot을 넣어 같은 id로 다시 적는다.")
	}
	return strings.Join(append(lines, "하나씩 해 보고 기록한 다음 다시 끝낸다. 해 볼 수 없는 것만 남았으면 partial과 이유로 끝낸다."), "\n")
}

// askedBefore names what the last analysis left: promises of its documents,
// or what stopped its build.
func askedBefore(before []guide.Entry) []string {
	var lines []string
	last := "  지난 분석에서 막힌 곳이다. 하나씩 다시 해 보고, 아직 막혔으면 같은 id로 blockers에, 되거나 필요 없어졌으면 cleared에 적는다."
	for _, e := range before {
		if at := e.Str("location"); at != "" {
			lines = append(lines, "- "+e.Str("id")+": "+shorter(e.Str("text"), maxWhy)+" ("+at+")")
			last = "  지난 분석의 약속이다. 지금 글에도 있으면 같은 id로 지금의 줄과 함께 적는다. 사라졌으면 적지 않는다."
		} else {
			lines = append(lines, "- "+e.Str("id")+": "+shorter(e.Str("reason"), maxWhy))
		}
	}
	return append(atMost(lines, maxNamed), last)
}

func atMost(l []string, n int) []string {
	if len(l) <= n {
		return l
	}
	return append(slices.Clone(l[:n]), fmt.Sprintf("밖 %d개", len(l)-n))
}

func shorter(s string, runes int) string {
	if r := []rune(s); len(r) > runes {
		return string(r[:runes]) + "..."
	}
	return s
}

// sentence is a text of a finish: trimmed, with secret values masked.
func (p *pen) sentence(s string) string {
	return p.mask(strings.ToValidUTF8(strings.TrimSpace(s), "\uFFFD"))
}

// refusedText is a refusal whose explanation the model reads as it stands.
func refusedText(code, text string) stagetools.Result {
	r := stagetools.Refused(code, "")
	r.Text += "\n" + text
	return r
}

// inOtherWords sends back a text the reader of the report gets, for the words
// of the form in it. That is asked once for a text, while there is time to
// write it again (retryTime), and the text counts until it is: nothing is lost
// with a model that does not.
func inOtherWords(words []guide.Word, again string) stagetools.Result {
	lines := []string{"사용자가 읽는 글에 기록 양식의 낱말이 있다. 우리말로 바꿔 " + again + "."}
	var commands []string
	for _, w := range words {
		if w.Plain == "" {
			commands = append(commands, w.Found)
		} else {
			lines = append(lines, "- "+w.Found+": "+w.Plain)
		}
	}
	if len(commands) > 0 {
		lines = append(lines, "- "+strings.Join(atMost(commands, maxNamed), ", ")+": 번호 대신 그 명령으로 한 일")
	}
	return refusedText(refuseWords, strings.Join(append(lines, "분석하는 프로젝트에 있는 이름이면 바꾸지 않고 백틱(`)으로 감싼다."), "\n"))
}

func faultText(faults []guide.Fault) stagetools.Result {
	lines := []string{"기록하지 않았다. 다음을 고쳐 다시 기록한다."}
	for _, f := range faults {
		lines = append(lines, "- "+f.String())
	}
	return refusedText(refuseEntry, strings.Join(lines, "\n"))
}

// meter bounds one conversation: how much its tools hand out, how many of
// the screens they save it is shown as pictures, and how long it has left.
// The recording tools go on answering when the rest is used up.
type meter struct {
	limit    int64
	pictures int
	deadline time.Time
	over     func() bool
	now      func() time.Time

	mu     sync.Mutex
	served int64
	// shown is how many pictures the conversation was given.
	shown int
	// readBack is what the recording tools answered.
	readBack int64
	warned   int
}

// extend moves the time limit back, for time the conversation did not have.
func (m *meter) extend(to time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.deadline, m.warned = to, 0
}

// reread counts what the recording tools answer. Only a long answer, the
// records read back, is refused past the limit.
func (m *meter) reread(n int64) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.readBack+n > recordsBytes && n > 4<<10 {
		return false
	}
	m.readBack += n
	return true
}

// timeNotes are the moments, before the time limit, a tool result says so.
var timeNotes = []time.Duration{10 * time.Minute, 3 * time.Minute}

// take counts n bytes, or reports that they are too many.
func (m *meter) take(n int64) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.served+n > m.limit {
		return false
	}
	m.served += n
	return true
}

// show takes the picture out of a result the conversation is not to see it
// of, and says what it can still see. The screen was saved in any case.
func (m *meter) show(r stagetools.Result) stagetools.Result {
	m.mu.Lock()
	defer m.mu.Unlock()
	const still = " 화면은 저장했고, 이 답의 글과 목록이 그 화면이다. 글과 목록은 look으로도 계속 볼 수 있다.)"
	size := pictureSize(r.Images)
	switch left := m.pictures - m.shown - len(r.Images); {
	case m.pictures == 0:
		r.Images = nil
		r.Text += "\n\n(이 대화에는 그림을 보여 주지 않는다." + still
	case left < 0:
		r.Images = nil
		r.Text += fmt.Sprintf("\n\n(이 대화에서 볼 수 있는 그림 %d개를 다 보았다.%s", m.pictures, still)
	case m.served+size > m.limit:
		r.Images = nil
		r.Text += "\n\n(이 대화가 받을 수 있는 양을 넘어 그림은 보여 주지 않는다." + still
	default:
		m.shown += len(r.Images)
		m.served += size
		if left == 0 {
			r.Text += "\n\n(이 대화에서 보는 마지막 그림이다. 다음 screenshot부터는 화면을 저장하고 글과 목록만 준다.)"
		} else {
			r.Text += fmt.Sprintf("\n\n(이 대화에서 그림을 %d개 더 볼 수 있다. 글과 목록으로 알 수 있는 것은 look으로 본다.)", left)
		}
	}
	return r
}

// seen is how many pictures the conversation was shown.
func (m *meter) seen() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.shown
}

func pictureSize(images []stagetools.Image) (n int64) {
	for _, i := range images {
		n += int64(len(i.Data))*4/3 + 4
	}
	return n
}

func (m *meter) used() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.served >= m.limit
}

// left is the time the conversation still has.
func (m *meter) left() time.Duration {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.deadline.Sub(m.now())
}

// note is the time left, said once at each of timeNotes.
func (m *meter) note() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	left := m.deadline.Sub(m.now())
	due := m.warned
	for due < len(timeNotes) && left <= timeNotes[due] {
		due++
	}
	if due == m.warned {
		return ""
	}
	m.warned = due
	return fmt.Sprintf("\n\n(남은 시간 %d분. 중요한 것부터 기록하고 시간 안에 finish로 끝낸다.)", max(int(left.Minutes()), 1))
}

// metered puts a set under a conversation's meter.
type metered struct {
	stagetools.Toolset
	meter  *meter
	review *reviewEvidence
	// recording tools are not stopped by the output limit.
	recording bool
}

// Definitions says how many pictures the browser shows.
func (s metered) Definitions() []stagetools.Definition {
	defs := s.Toolset.Definitions()
	for i := range defs {
		if defs[i].Name != stagetools.ToolBrowser {
			continue
		}
		if s.meter.pictures == 0 {
			defs[i].Description += " A screenshot is saved for the report; you get the page's text and controls, not the picture."
		} else {
			defs[i].Description += fmt.Sprintf(" You are shown the picture of the first %d screenshots of this conversation; later ones are saved for the report and you get the page's text and controls.", s.meter.pictures)
		}
	}
	return defs
}

func (s metered) Call(ctx context.Context, name string, args json.RawMessage) stagetools.Result {
	if !s.recording {
		switch {
		case s.meter.over():
			return refusedText(refuseFinished, "이미 단계를 끝냈다. 더 할 일이 없다.")
		case s.meter.used():
			return outputUsed()
		}
	}
	r := s.Toolset.Call(ctx, name, args)
	r.Text += s.meter.note()
	if s.recording {
		if !s.meter.reread(int64(len(r.Text))) {
			return outputUsed()
		}
		return r
	}
	if !s.meter.take(int64(len(r.Text))) {
		return outputUsed()
	}
	if s.review != nil {
		s.review.note(r)
	}
	if len(r.Images) > 0 {
		r = s.meter.show(r)
	}
	return r
}

func outputUsed() stagetools.Result {
	return refusedText(refuseOutput, "이 대화가 받을 수 있는 양을 다 썼다. 확인한 것을 기록하고 finish로 끝낸다.")
}

// refusedCalls counts the refused calls of each tool.
func refusedCalls(calls []stagetools.CallRecord, tool string) int {
	return len(slices.DeleteFunc(slices.Clone(calls), func(c stagetools.CallRecord) bool { return c.Tool != tool || c.Refusal == "" }))
}

package stages

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/guide"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/stages/stagedoc"
)

// Deliberately omit the first decision, proposed fixes, and recommendations.
// A direct call to a helper is not proof that an application uses it that way.
func usagePrompt(in promptInput, observations []stagedoc.Trial) (string, error) {
	parts := []string{in.pack.ReviewCommon, in.stage.Text, "사용할 도구 · " + strings.Join(in.tools, ", "),
		"codeye_record의 list는 verdicts다. entry에는 problem_id, verdict, reason, occurs(usual, sometimes, rare, none), locations(직접 읽은 파일:줄의 배열)를 적는다. confirmed_by_code에는 제시된 원인 줄과 사용 경로의 근거를 모두 남기고 broken_promise(문서에 적힌 약속)와 user_harm(사용자 영향) 두 문자열을 포함한다. 해당하지 않는 값은 빈 문자열이다. 심각도와 재현 여부는 판단하지 않는다.",
		"이 대화는 다음만 맡는다: " + strings.Join(shareIDs(in.share), ", ")}
	for _, p := range in.share[in.stage.Each[0]] {
		parts = append(parts, in.mask(jsonLine(guide.Entry{"id": p.Str("id"), "title": p.Str("title"),
			"condition": p.Str("condition"), "impact": p.Str("impact"), "locations": p.Strs("locations")})))
	}
	for _, t := range observations {
		parts = append(parts, "실행한 조건 · "+in.mask(jsonLine(t)))
	}
	parts = append(parts, fmt.Sprintf("지금 단계는 \"%s\"이다. 이 대화의 시간은 %d분이다. 기록한 다음 codeye_finish로 끝낸다.", in.stage.Title, in.minutes))
	limit := in.limit
	if limit <= 0 {
		limit = defaultPromptBytes
	}
	size := len(strings.Join(parts, "\n"))
	if size > limit {
		return "", fmt.Errorf("usage review exceeds prompt limit")
	}
	for _, list := range []string{"environment.entry_points", "environment.components"} {
		for _, entry := range in.before.List(list) {
			line := list + " · " + in.mask(jsonLine(entry))
			if size+len(line)+1 <= limit {
				parts = append(parts, line)
				size += len(line) + 1
			}
		}
	}
	return strings.Join(parts, "\n"), nil
}

// A possible execution and a supported use are different questions.
// The quote is checked against the same snapshot, and is never stored.
type usageSource struct {
	Basis     string `json:"basis"`
	Condition string `json:"condition"`
	Location  string `json:"location"`
	Quote     string `json:"quote"`
}

func (d *documentReader) supportsUse(v guide.Entry, s *usageSource) bool {
	if s == nil || !slices.Contains(v.Strs("locations"), s.Location) ||
		!slices.Contains([]string{"caller", "example", "contract", "entry"}, s.Basis) ||
		(s.Condition != "ordinary" && s.Condition != "exception") ||
		(s.Condition == "exception" && s.Basis == "entry") {
		return false
	}
	if normalized(v.Str("broken_promise")) == "" && normalized(v.Str("user_harm")) == "" {
		return false
	}
	_, ok := d.verifiedQuote(s.Location, s.Quote)
	return ok
}

func useDecision(v guide.Entry) bool {
	if v["evidence"] != nil || v["severity"] != nil {
		return false
	}
	for _, loc := range v.Strs("locations") {
		if at, ok := guide.ParsePlace(loc); ok && at.Start > 0 && !stagedoc.DocumentPath(at.Path) {
			return v.Str("verdict") == guide.VerdictByCode || v.Str("verdict") == guide.VerdictUnconfirmed
		}
	}
	return v.Str("verdict") == guide.VerdictUnconfirmed
}

// Check a common root once, after both matchers have independently
// established it. A verdict still pending at QA needs the check if it
// would be promoted, even if the test called the function directly.
func (a *attempt) useCases(out outcome) (map[string]string, []guide.Entry) {
	if len(a.before.List("environment.entry_points"))+len(a.before.List("environment.components"))+len(a.before.List("documents.promises")) == 0 {
		return nil, nil
	}
	reviewed := map[string]bool{}
	if a.initial != nil {
		for _, v := range a.initial.first.lists[listVerdicts] {
			reviewed[v.Str("problem_id")] = v.Str("verdict") == guide.VerdictByCode
		}
	}
	decisions := map[string]guide.Entry{}
	for _, v := range out.lists[listVerdicts] {
		decisions[v.Str("problem_id")] = v
	}
	heads := stagedoc.Representatives(out.talks, a.reviewedClaims(out.lists[listVerdicts]))
	pending := map[string]string{}
	var cases []guide.Entry
	for _, p := range a.guide.Problems(a.before) {
		id := p.Str("id")
		s := guide.Stand(p, decisions[id])
		if !s.Confirmed() || reviewed[id] || s.Item != "error" && s.Item != "doc_gap" || a.change.outside(p) {
			continue
		}
		head := heads[id]
		if head == "" {
			head = id
		}
		pending[id] = head
		if id == head {
			cases = append(cases, p)
		}
	}
	return pending, cases
}

func (a *attempt) checkUse(ctx context.Context, st *guide.Stage, runner executor.Runner, out *outcome) {
	if out.status != domain.TaskSucceeded {
		return
	}
	pending, cases := a.useCases(*out)
	if len(cases) == 0 {
		return
	}
	answers := map[string]guide.Entry{}
	if ctx.Err() == nil && a.halted == "" && time.Until(a.deadline) > a.limits.closing()+shortestMessage {
		jobs := judgingReaders(st, a.before, []guide.Share{{st.Each[0]: cases}}, planReview(a.before).judges, min(6, a.limits.Batch))
		for i := range jobs {
			jobs[i].role = "usage"
		}
		for _, reply := range a.readers(ctx, st, facts{}, runner, jobs) {
			a.appendReading(out, reply)
			// Preserve completed batches if a later assignment is interrupted.
			for _, c := range reply.talks {
				if c.Discarded || c.Finish == nil || c.Finish.Status != guide.StatusDone || c.Ended != "" {
					continue
				}
				for _, v := range reply.lists[listVerdicts] {
					if id := v.Str("problem_id"); slices.Contains(c.Share, id) && useDecision(v) {
						answers[id] = v
					}
				}
			}
		}
	}
	missed := 0
	for i, first := range out.lists[listVerdicts] {
		id := first.Str("problem_id")
		if head := pending[id]; head != "" {
			check := answers[head]
			if check == nil {
				missed++
			}
			v := settleChallenge(first, check)
			if check != nil && v.Str("verdict") == guide.VerdictUnconfirmed {
				unionFields(v, check, "locations")
			}
			if check == nil {
				v["reason"] = short(first.Str("reason"), 1200) + " / 사용자가 이 조건에 이를 수 있는지 대조를 마치지 못했다"
			}
			out.lists[listVerdicts][i] = v
		}
	}
	if missed > 0 {
		out.incompleteTrial(fmt.Sprintf("지원하는 사용 경로를 대조하지 못한 지적 %d건", missed))
	}
}

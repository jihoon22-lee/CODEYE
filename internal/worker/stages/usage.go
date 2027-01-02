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
	"github.com/jihoon22-lee/CODEYE/internal/worker/explore"
	"github.com/jihoon22-lee/CODEYE/internal/worker/stages/stagedoc"
)

// Only the location and the type of the extracted promise go to the
// reviewer. The original passage must be read independently, including
// any prerequisites missing from the first reviewer's paraphrase.
type usageDocument struct {
	kind, location, opening string
	requireScope            bool
}

func (d usageDocument) checkScope() bool { return d.requireScope && d.kind != "setup" }

// A local heading can still describe an earlier release. Point the reader
// to the opening of the original document without supplying an interpretation
// from another reader. Code comments do not have a document introduction.
func usageOpening(location string, source explore.Source, ends map[string]int) string {
	at, ok := guide.ParsePlace(location)
	if !ok || at.Start <= 1 || at.End < at.Start || !stagedoc.DocumentPath(at.Path) {
		return ""
	}
	if at.Start == 2 {
		return at.Path + ":1"
	}
	// An example or a table can put the first governing paragraph well
	// below the title. Bound the read, and reuse the range for this batch.
	const minimum, maximum = 12, 64
	end := min(maximum, at.Start-1)
	if end > minimum && source != nil {
		if _, cached := ends[at.Path]; !cached {
			ends[at.Path] = maximum
			if lines, refused, err := source.Lines(at.Path); err == nil && refused == "" {
				ends[at.Path] = max(minimum, introBoundary(lines[:min(maximum, len(lines))]))
			}
		}
		end = min(end, ends[at.Path])
	}
	return fmt.Sprintf("%s:1-%d", at.Path, end)
}

// A section heading is a reading hint only. Avoid shortening the
// introduction on a comment inside a fenced example.
func introBoundary(lines []string) int {
	var fence string
	for i, line := range lines {
		s := strings.TrimSpace(line)
		switch {
		case fence != "":
			if strings.HasPrefix(s, fence) && strings.Trim(s, fence[:1]) == "" {
				fence = ""
			}
		case strings.HasPrefix(s, "```") || strings.HasPrefix(s, "~~~"):
			fence = s[:len(s)-len(strings.TrimLeft(s, s[:1]))]
		case strings.HasPrefix(s, "## ") || strings.HasPrefix(s, "== "):
			return i
		}
	}
	return len(lines)
}

// A trial shows what happened. For an error tied to a promise, the
// original passage must also support the expectation for that input.
func observedPromise(p guide.Entry, trials []stagedoc.Trial) bool {
	return p.Str("promise_id") != "" && slices.ContainsFunc(trials, func(t stagedoc.Trial) bool {
		return t.ProblemID == p.Str("id") && t.Observed()
	})
}

func usageDocuments(before *guide.Result, share guide.Share, trials []stagedoc.Trial, source explore.Source) map[string]usageDocument {
	var documents, byID map[string]usageDocument
	ends := map[string]int{}
	for _, subjects := range share {
		for _, subject := range subjects {
			// A claim that cites a promise needs support for its input even
			// before QA. Setup promises have their own prerequisite check.
			linkedError := subject.Str("result_item") == "error" && subject.Str("promise_id") != ""
			requireScope := linkedError || observedPromise(subject, trials)
			if subject.Str("result_item") != "doc_gap" && !requireScope {
				continue
			}
			if documents == nil {
				documents = map[string]usageDocument{}
				byID = map[string]usageDocument{}
				for _, promise := range before.List("documents.promises") {
					byID[promise.Str("id")] = usageDocument{kind: promise.Str("kind"), location: promise.Str("location")}
				}
			}
			// Keep an unresolved document reference distinct from a code
			// claim, for which the contract can also come from its callers.
			doc := byID[subject.Str("promise_id")]
			doc.requireScope = requireScope
			doc.opening = usageOpening(doc.location, source, ends)
			documents[subject.Str("id")] = doc
		}
	}
	return documents
}

// Independently reconstruct the promised behavior. A trial's expected
// values are hypotheses from the QA author, never application requirements.
func usagePrompt(in promptInput, observations []stagedoc.Trial, documents map[string]usageDocument) (string, error) {
	common := in.pack.ReviewCommon
	// This reviewer cannot submit new problems. A worked example for a
	// different task can supply the very behavior they must verify.
	const finish = "\n## 단계 끝내기\n"
	if prior, body, ok := strings.Cut(common, "\n## 문제를 적는 법\n"); ok {
		if _, end, found := strings.Cut(body, finish); found {
			common = prior + finish + end
		}
	}
	role := in.stage.Text
	if len(documents) > 0 {
		role += "\n\n" + in.pack.Roles["document_rule"]
	}
	parts := []string{common, role, "사용할 도구 · " + strings.Join(in.tools, ", "),
		"codeye_record의 list는 verdicts다. entry에는 problem_id, verdict, reason, occurs(usual, sometimes, rare, none), locations(직접 읽은 파일:줄의 배열)를 적는다. confirmed_by_code에는 원인과 사용 경로, 지켜야 할 동작의 근거를 모두 남기고 broken_promise(명시된 약속)와 user_harm(사용자 영향) 두 문자열을 포함한다. 해당하지 않는 값은 빈 문자열이다. 심각도와 재현 여부는 판단하지 않는다.",
		"이 대화는 다음만 맡는다: " + strings.Join(shareIDs(in.share), ", ")}
	for _, p := range in.share[in.stage.Each[0]] {
		id := p.Str("id")
		question := guide.Entry{"id": id, "condition": p.Str("condition"), "locations": p.Strs("locations")}
		if doc, ok := documents[id]; ok {
			term := guide.Entry{"kind": doc.kind, "location": doc.location}
			if doc.opening != "" {
				term["opening"] = doc.opening
			}
			if doc.checkScope() {
				term["check_scope"] = true
			}
			question["document"] = term
		} else {
			question["title"] = p.Str("title")
		}
		parts = append(parts, in.mask(jsonLine(question)))
	}
	for _, t := range observations {
		parts = append(parts, "시험 사본에서 관측한 값 · "+in.mask(jsonLine(guide.Entry{
			"problem_id": t.ProblemID, "condition": t.Condition, "actual": t.Actual,
			"control": t.Control, "control_actual": t.ControlActual,
		})))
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

// Independently locate support for the input and for the expected outcome.
// Both passages are read from the snapshot. Neither quote is persisted.
type usageSource struct {
	Basis          string `json:"basis"`
	Condition      string `json:"condition"`
	Location       string `json:"location"`
	Quote          string `json:"quote"`
	RuleLocation   string `json:"rule_location"`
	RuleQuote      string `json:"rule_quote"`
	ReadLocation   string `json:"read_location,omitempty"`
	ReadQuote      string `json:"read_quote,omitempty"`
	ChangeLocation string `json:"change_location,omitempty"`
	ChangeQuote    string `json:"change_quote,omitempty"`
	Setup          string `json:"setup,omitempty"`
	ScopeLocation  string `json:"scope_location,omitempty"`
	ScopeQuote     string `json:"scope_quote,omitempty"`
}

func overlappingQuotes(a, b string) bool {
	return strings.Contains(a, b) || strings.Contains(b, a)
}

// Name the failing field without echoing unverified model input. A retry
// should correct a citation, not keep changing an already valid one.
func (d *documentReader) useGap(v guide.Entry, s *usageSource) string {
	if s == nil {
		return "entry와 같은 깊이에 use 객체가 빠졌다. list, entry, use를 나란히 두고 인용 필드는 use 안에 넣는다."
	}
	locations := v.Strs("locations")
	switch {
	case !slices.Contains(locations, s.Location):
		return "입력이 가능한 위치 use.location을 entry.locations에도 적는다."
	case !slices.Contains(locations, s.RuleLocation):
		return "보장한 동작의 위치 use.rule_location을 entry.locations에도 적는다."
	case !slices.Contains([]string{"caller", "example", "contract", "entry"}, s.Basis):
		return "use.basis는 caller, example, contract, entry 중 하나다."
	case !slices.Contains([]string{"ordinary", "exception", "prior_read"}, s.Condition):
		return "use.condition은 ordinary, exception, prior_read 중 하나다."
	case s.Condition != "ordinary" && s.Basis == "entry":
		return "예외 입력이나 이전 값 재사용은 진입점만으로 확인할 수 없다. use.basis에 실제 사용 근거가 필요하다."
	case normalized(v.Str("broken_promise")) == "" && normalized(v.Str("user_harm")) == "":
		return "entry.broken_promise와 entry.user_harm 중 적어도 하나에 확인한 내용을 적는다."
	}
	// A caller and its contract may be in a single file, even on the
	// same line. Repeating a quote, including just a subset, adds no proof.
	path, rule := comparableQuote(s.Quote), comparableQuote(s.RuleQuote)
	if path == "" || rule == "" || overlappingQuotes(path, rule) {
		return "use.quote와 use.rule_quote에는 입력 근거와 기대 동작을 보여 주는 서로 다른 원문이 필요하다. 빈 인용이나 부분 반복은 근거가 되지 않는다."
	}
	if s.Condition == "prior_read" {
		// Seeing a reader and a writer is insufficient. Require the earlier
		// read, the intervening change and the use of the retained value.
		read, change := comparableQuote(s.ReadQuote), comparableQuote(s.ChangeQuote)
		if !slices.Contains(locations, s.ReadLocation) || !slices.Contains(locations, s.ChangeLocation) {
			return "use.read_location과 use.change_location을 entry.locations에도 적는다."
		}
		if overlappingQuotes(path, read) || overlappingQuotes(path, change) || overlappingQuotes(read, change) {
			return "처음 읽은 곳(read_quote), 중간 변경(change_quote), 이전 값을 쓰는 곳(quote)은 서로 다른 세 원문으로 확인한다."
		}
		if _, ok := d.verifiedQuote(s.ReadLocation, s.ReadQuote); !ok {
			return "read_file로 use.read_location에서 읽은 원문과 use.read_quote를 대조한다."
		}
		if _, ok := d.verifiedQuote(s.ChangeLocation, s.ChangeQuote); !ok {
			return "read_file로 use.change_location에서 읽은 원문과 use.change_quote를 대조한다."
		}
	} else if s.ReadLocation != "" || s.ReadQuote != "" || s.ChangeLocation != "" || s.ChangeQuote != "" {
		return "use.read_location, read_quote, change_location, change_quote는 prior_read에서만 쓴다."
	}
	if _, ok := d.verifiedQuote(s.Location, s.Quote); !ok {
		return "read_file로 use.location에서 읽은 원문과 use.quote를 대조한다."
	}
	if _, ok := d.verifiedQuote(s.RuleLocation, s.RuleQuote); !ok {
		return "read_file로 use.rule_location에서 읽은 원문과 use.rule_quote를 대조한다."
	}
	return ""
}

// After useGap has verified the caller and the rule, check that the
// rule belongs to the linked passage and covers the tested condition.
func (d *documentReader) documentGap(v guide.Entry, s *usageSource, doc usageDocument) string {
	if normalized(v.Str("broken_promise")) == "" {
		return "entry.broken_promise에 해당 조건에서 지켜지지 않은 문서의 약속을 적는다."
	}
	term, ok := guide.ParsePlace(doc.location)
	if !ok || term.Start < 1 {
		return "이 항목에는 대조할 문서 원문 위치가 없다."
	}
	at, located := guide.ParsePlace(s.RuleLocation)
	if !located || at.Path != term.Path || at.Start < term.Start || at.End > term.End {
		return "use.rule_location은 document.location 범위 안에서 보장한 결과를 인용한 위치여야 한다."
	}
	if doc.opening != "" && !d.readLocation(doc.opening) {
		return "read_file로 document.opening 전체를 읽고 이 절의 적용 버전과 예외를 확인한다. 과거 설명만 근거로 현재 동작을 오류로 확정할 수 없다."
	}
	if doc.checkScope() {
		// The qualifying clause can be in another document or on the
		// same line as the promised effect. The implementation itself
		// cannot establish the documented scope of that effect.
		scope, ok := guide.ParsePlace(s.ScopeLocation)
		switch {
		case !ok || scope.Path != term.Path && !stagedoc.DocumentPath(scope.Path):
			return "use.scope_location에는 이 입력 조건까지 포함하는 문서의 위치를 적는다."
		case !slices.Contains(v.Strs("locations"), s.ScopeLocation):
			return "적용 조건을 확인한 use.scope_location도 entry.locations에 적는다."
		case comparableQuote(s.ScopeQuote) == "":
			return "use.scope_quote에는 이 입력 조건까지 포함하는 원문을 적는다."
		case overlappingQuotes(comparableQuote(s.RuleQuote), comparableQuote(s.ScopeQuote)):
			return "use.scope_quote에는 적용 조건을, use.rule_quote에는 보장한 결과를 인용한다. 한쪽에 다른 인용 전체가 들어가지 않도록 두 구절을 나눈다."
		}
		if _, ok := d.verifiedQuote(s.ScopeLocation, s.ScopeQuote); !ok {
			return "read_file로 use.scope_location에서 읽은 원문과 use.scope_quote를 대조한다."
		}
		return ""
	}
	if doc.kind != "setup" {
		return ""
	}
	// A reference to a dependency does not promise a fresh environment
	// already contains it.
	switch s.Setup {
	case "prepared":
		// A documented operation that fails even on the configured system
		// needs a separate implementation-side observation.
		operation, ok := guide.ParsePlace(s.Location)
		if !ok || stagedoc.DocumentPath(operation.Path) {
			return "준비 후에도 발생하는 문제는 use.location에 구현 위치를 적는다."
		}
	case "stated":
		scope, ok := guide.ParsePlace(s.ScopeLocation)
		if !ok || scope.Path != term.Path || !slices.Contains(v.Strs("locations"), s.ScopeLocation) {
			return "use.scope_location은 같은 문서에서 시작 조건을 명시한 위치다. entry.locations에도 적는다."
		}
		if _, ok := d.verifiedQuote(s.ScopeLocation, s.ScopeQuote); !ok {
			return "read_file로 use.scope_location에서 읽은 시작 조건과 use.scope_quote를 대조한다."
		}
	default:
		return "use.setup에 명시된 시작 조건(stated)과 준비 후에도 발생하는 문제(prepared)를 구분한다."
	}
	return ""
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

// A shared implementation does not make two documented promises or input
// conditions interchangeable. Only reuse identical document questions.
func canShareUseCheck(a, b guide.Entry) bool {
	if a.Str("promise_id") == "" && b.Str("promise_id") == "" {
		return true
	}
	return a.Str("promise_id") == b.Str("promise_id") && a.Str("result_item") == b.Str("result_item") &&
		a.Str("condition") == b.Str("condition") && slices.Equal(a.Strs("locations"), b.Strs("locations"))
}

// Check a common root once, after both matchers have independently
// established it. A verdict still pending at QA needs the check if it
// would be promoted, even if the test called the function directly.
func (a *attempt) useCases(out outcome) (map[string]string, []guide.Entry) {
	// Once project discovery has run, even an empty record is a reason
	// to check the source. A failed discovery grants no presumption of use.
	if a.before.Stages["environment"] == nil && a.before.Stages["documents"] == nil {
		return nil, nil
	}
	reviewed := map[string]bool{}
	// A verdict made in this attempt needs the same proof of use for
	// a reopened claim as for a new one. Keep settled and hidden claims
	// outside this review, just as in the first judgment.
	problems := a.guide.JudgmentCandidates(a.before)
	verifyRule := map[string]bool{}
	if a.initial != nil {
		for _, v := range a.initial.first.lists[listVerdicts] {
			reviewed[v.Str("problem_id")] = v.Str("verdict") == guide.VerdictByCode
		}
		for _, p := range problems {
			if observedPromise(p, a.initial.trials) {
				verifyRule[p.Str("id")] = true
			}
		}
	}
	decisions := map[string]guide.Entry{}
	for _, v := range out.lists[listVerdicts] {
		decisions[v.Str("problem_id")] = v
	}
	heads := stagedoc.Representatives(out.talks, a.reviewedClaims(out.lists[listVerdicts]))
	questions := map[string]guide.Entry{}
	for _, p := range problems {
		if id := p.Str("id"); heads[id] == id {
			questions[id] = p
		}
	}
	pending := map[string]string{}
	var cases []guide.Entry
	for _, p := range problems {
		id := p.Str("id")
		s := guide.Stand(p, decisions[id])
		if !s.Confirmed() || s.Item != "error" && s.Item != "doc_gap" || a.change.outside(p) {
			continue
		}
		if reviewed[id] && !(verifyRule[id] && s.Verdict == guide.VerdictReproduced) {
			continue
		}
		head := heads[id]
		// A shared implementation cannot establish another claim's
		// documented scope. A skipped head cannot provide an answer either.
		if head == "" || verifyRule[id] || verifyRule[head] || reviewed[head] || !canShareUseCheck(p, questions[head]) {
			head = id
		}
		pending[id] = head
		if id == head {
			cases = append(cases, p)
		}
	}
	return pending, cases
}

func settleUse(first, check guide.Entry) guide.Entry {
	out := reconcileOpinions(first, check)
	note := "사용자가 이 조건에 이를 수 있는지 대조를 마치지 못했다"
	if check != nil {
		note = "사용 경로 독립 검토 · " + short(check.Str("reason"), 1200)
	}
	// The previous text can already contain both the original opinion
	// and the referee's answer. Preserve it without interpreting its words.
	out["reason"] = short(first.Str("reason"), 1200) + " / " + note
	return out
}

func (a *attempt) checkUse(ctx context.Context, st *guide.Stage, runner executor.Runner, out *outcome) {
	pending, cases := a.useCases(*out)
	if len(cases) == 0 {
		return
	}
	answers := map[string]guide.Entry{}
	partial := false
	if out.status == domain.TaskSucceeded && ctx.Err() == nil && a.halted == "" && time.Until(a.judgmentDeadline()) > shortestMessage {
		jobs := judgingReaders(st, a.before, []guide.Share{{st.Each[0]: cases}}, a.planReview().judges, min(6, a.limits.Batch))
		for i := range jobs {
			jobs[i].role = "usage"
		}
		for _, reply := range a.readers(ctx, st, facts{}, runner, jobs) {
			a.appendReading(out, reply)
			finished := reply.finishedShares("usage")
			for _, v := range reply.lists[listVerdicts] {
				id := v.Str("problem_id")
				if !useDecision(v) {
					continue
				}
				switch finished[id] {
				case guide.StatusDone:
					answers[id] = v
				case guide.StatusPartial:
					// An incomplete check can explain a missing prerequisite,
					// never establish that a user can reach the defect.
					if v.Str("verdict") == guide.VerdictUnconfirmed {
						answers[id] = v
						partial = true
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
			out.lists[listVerdicts][i] = settleUse(first, check)
		}
	}
	if missed > 0 {
		out.incompleteTrial(fmt.Sprintf("지원하는 사용 경로를 대조하지 못한 지적 %d건", missed))
	} else if partial {
		out.incompleteTrial("실제 사용 경로를 일부만 대조했다")
	}
}

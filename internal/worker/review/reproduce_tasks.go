package review

import (
	"cmp"
	"path/filepath"
	"slices"
	"strings"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/pack"
	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
	"github.com/jihoon22-lee/CODEYE/internal/worker/testexec"
)

// The reproduction test tasks (docs/REVIEW.md#재현-테스트): with the
// setting on, the plan ends with review.reproduce.r01 to r04. They come
// after every other task, outside the concurrent region of the schedule,
// so each runs alone in the work copy. Task rNN takes the NN-th candidate
// of reproductionCandidates and checks, without a model call, whether its
// test can run: the model review and the repository-code grant, the
// candidate, its language (whether the node has the runner's tools is
// decided when the test runs). This build stops there
// (domain.ReasonReproductionNotConnected); the setting is refused on
// (record.ReproductionTestsUnavailable).

// reasonReproductionVerifyNotAccepted is a reproduction task without a
// candidate while a verify record of the attempt was not accepted (failed,
// invalid or missing): the review did not finish, so the task cannot say
// there was nothing to test.
const reasonReproductionVerifyNotAccepted = "reproduction_verify_not_accepted"

// reproductionOn reports the attempt's setting.
func (h Handler) reproductionOn(j analysis.Job) bool {
	c, ok := h.Caller.(OptionsCaller)
	return ok && c.ReviewOptions(j.Scratch).ReproductionTests
}

// reproductionPlanned reports whether the plan holds the reproduction
// tasks: the setting is on, or an earlier attempt of the run planned them
// (a retry completes only when every task of the run ends).
func (h Handler) reproductionPlanned(j analysis.Job) bool {
	return j.ReproductionPlanned || h.reproductionOn(j)
}

// reproductionTasks are the plan's reproduction tasks.
func reproductionTasks() []analysis.TaskSpec {
	out := make([]analysis.TaskSpec, record.MaxReproductionTasks)
	for i := range out {
		key := record.ReproduceTaskKey(i)
		out[i] = analysis.TaskSpec{Key: key, Title: "재현 테스트 " + strings.TrimPrefix(key, "review.reproduce."), Stage: domain.StageCodeReview}
	}
	return out
}

// reproductionCandidate is one candidate a reproduction task may test: a
// supported verdict of an accepted verify record and the code lines its
// test must reach.
type reproductionCandidate struct {
	// Verify is the verify record's name (verify, verify.sNNN, verify.tNNN)
	// and ID the candidate's ID in it.
	Verify, ID string
	Severity   string
	// Path, Start and End are the candidate's first narrowed citation of
	// shipped code: the lines the test must execute.
	Path       string
	Start, End int
	lines      map[string][]record.LineSpan
}

// reproductionCandidates are the candidates of the attempt's accepted
// verify records in one fixed order: verdict supported, a narrowed citation
// of shipped code, severity high to info, then the verify record's plan
// order (whole run, slices, triage slots) and the candidate's place in it.
// A candidate whose narrowed lines overlap a chosen one's (A108,
// record.NarrowedOverlap) is left out. At most MaxReproductionTasks.
// complete is false when a verify record was not accepted.
func (s *roleStage) reproductionCandidates() (chosen []reproductionCandidate, complete bool) {
	var all []reproductionCandidate
	complete = true
	for _, name := range verifyRecordNames(s.j) {
		r, u := s.prior(name)
		if u.State != record.UpstreamAccepted {
			complete = complete && u.State == record.UpstreamSkipped
			continue
		}
		catalog := make(map[string]record.Excerpt, len(r.Evidence))
		for _, e := range r.Evidence {
			catalog[e.ID] = e
		}
		verdicts := map[string]record.Verification{}
		for _, v := range r.Verifications {
			verdicts[v.CandidateID] = v
		}
		for _, c := range r.Candidates {
			v, ok := verdicts[c.ID]
			if !ok || v.Verdict != record.VerdictSupported {
				continue
			}
			x, ok := s.reproductionTarget(c.Evidence, catalog)
			if !ok {
				continue
			}
			all = append(all, reproductionCandidate{Verify: name, ID: c.ID, Severity: v.Severity, Path: x.Path, Start: x.Start, End: x.End,
				lines: record.NarrowedLines(c.Evidence, catalog)})
		}
	}
	return chooseReproduction(all), complete
}

// chooseReproduction orders the candidates by severity, keeping their plan
// order otherwise, and keeps at most MaxReproductionTasks of them, none
// overlapping an earlier one.
func chooseReproduction(all []reproductionCandidate) []reproductionCandidate {
	all = slices.Clone(all)
	slices.SortStableFunc(all, func(a, b reproductionCandidate) int {
		return cmp.Compare(severityOrder(a.Severity), severityOrder(b.Severity))
	})
	var out []reproductionCandidate
	for _, c := range all {
		if slices.ContainsFunc(out, func(o reproductionCandidate) bool { return record.NarrowedOverlap(c.lines, o.lines) }) {
			continue
		}
		out = append(out, c)
		if len(out) == record.MaxReproductionTasks {
			break
		}
	}
	return out
}

// reproductionTarget is the first of evidence that is a narrowed citation
// (a cited code range, or a one-line window) of at most 80 lines of shipped
// code: not a test, generated or third-party file (record.PathClass) and
// not on a secondary path such as examples or fixtures.
func (s *roleStage) reproductionTarget(evidence []string, catalog map[string]record.Excerpt) (record.Excerpt, bool) {
	for _, id := range evidence {
		e, ok := catalog[id]
		if !ok || e.Kind != "code" || (e.Origin != record.OriginCited && e.End != e.Start) || e.Start < 1 || e.End < e.Start ||
			e.End-e.Start >= 80 || record.PathClass(e.Path) != "" || s.h.secondary().Match(e.Path) != "" {
			continue
		}
		return e, true
	}
	return record.Excerpt{}, false
}

// severityOrder ranks a verdict's severity, high first; an unknown one last.
func severityOrder(s string) int {
	if i := slices.Index([]string{"high", "medium", "low", "info"}, s); i >= 0 {
		return i
	}
	return 4
}

// verifyRecordNames are the verify records of the attempt in plan order:
// the whole-run verification, then the slices' and the triage slots'.
func verifyRecordNames(j analysis.Job) []string {
	names := []string{record.StageVerify}
	matches, _ := filepath.Glob(filepath.Join(j.Scratch, "review."+record.StageVerify+".*.json"))
	var slots, triage []string
	for _, m := range matches {
		name := strings.TrimSuffix(strings.TrimPrefix(filepath.Base(m), "review."), ".json")
		_, key, _ := strings.Cut(name, ".")
		switch {
		case len(key) == 4 && key[0] == 's':
			slots = append(slots, name)
		case len(key) == 4 && key[0] == 't':
			triage = append(triage, name)
		}
	}
	slices.Sort(slots)
	slices.Sort(triage)
	return append(append(names, slots...), triage...)
}

// reproduceTask is review.reproduce.rNN (n is 0-based): the gates in order,
// none of them a model call.
func (s *roleStage) reproduceTask(n int) analysis.TaskResult {
	if !s.h.reproductionOn(s.j) {
		return result(domain.TaskSkippedPolicy, domain.ReasonReproductionTestsOff)
	}
	if s.j.PullRequest != nil && s.j.PullRequest.HeadFork {
		return result(domain.TaskUnsupported, pack.ReasonRepositoryCodeFromFork)
	}
	if !s.j.AllowRepositoryCode {
		return result(domain.TaskUnsupported, pack.RepositoryCodeReason(s.j))
	}
	candidates, complete := s.reproductionCandidates()
	if n >= len(candidates) && !complete {
		return result(domain.TaskSkippedPolicy, reasonReproductionVerifyNotAccepted)
	}
	if n >= len(candidates) {
		return result(domain.TaskSkippedPolicy, domain.ReasonNoReproductionCandidate)
	}
	if !testexec.ReproducibleLanguage(candidates[n].Path) {
		return result(domain.TaskSkippedPolicy, domain.ReasonReproductionLanguage)
	}
	if s.ctx.Err() != nil {
		return result(domain.TaskCancelled, "cancelled")
	}
	return result(domain.TaskSkippedPolicy, domain.ReasonReproductionNotConnected)
}

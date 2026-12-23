package report

import (
	"cmp"
	"encoding/json"
	"slices"

	"github.com/jihoon22-lee/CODEYE/internal/checklist"
	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/guide"
)

// EarlierAnalysis is what a stored report leaves for the next analysis of its
// project (docs/EXECUTION.md#지난-분석에서-이어받는-것), nil when that is
// nothing: the report of a part of the project, of a pull request or of a run
// without an analysis. It takes only the fields it needs, which every builder
// since AnalysisSince stores alike. hidden reports a finding a person put
// aside, whose identity matches findings of the report have.
func EarlierAnalysis(body []byte, hidden func(f Finding, matches int) bool) (*checklist.Earlier, error) {
	var r struct {
		RunID     string `json:"run_id"`
		CreatedAt string `json:"created_at"`
		Project   struct {
			FinishedAt string `json:"finished_at"`
		} `json:"project"`
		Coverage struct {
			ScopeMode string `json:"scope_mode"`
		} `json:"coverage"`
		PullRequest *struct{} `json:"pull_request"`
		Analysis    *Analysis `json:"analysis"`
		Findings    []Finding `json:"findings"`
	}
	if err := json.Unmarshal(body, &r); err != nil {
		return nil, err
	}
	if r.Analysis == nil || r.PullRequest != nil || r.Coverage.ScopeMode != "full" {
		return nil, nil
	}
	out := &checklist.Earlier{RunID: r.RunID, FinishedAt: cmp.Or(r.Project.FinishedAt, r.CreatedAt), Blockers: []checklist.Blocker{}, NotTried: []checklist.NotTried{}}
	out.Problems, out.MoreProblems = standingProblems(r.Findings, out.RunID, out.FinishedAt, hidden)
	for _, st := range r.Analysis.Stages {
		switch domain.Stage(st.ID) {
		case domain.StageBuild:
			for _, b := range st.Records["blockers"] {
				e := entry(b)
				out.Blockers = append(out.Blockers, checklist.Blocker{ID: e.str("id"), Title: e.str("title"), Reason: e.reason(), Unblock: e.str("unblock")})
			}
		case domain.StageDocuments:
			out.Documents = r.Analysis.documents(st)
		default:
			out.NotTried = append(out.NotTried, r.Analysis.notTried(st)...)
		}
	}
	return out, nil
}

// standingProblems are the problems of an analysis nobody has found wrong or
// fixed, the most severe first: behind them what can be improved, and last the
// ones a person put aside. More than one analysis goes on with are counted.
func standingProblems(findings []Finding, run, finished string, hidden func(Finding, int) bool) ([]checklist.Problem, int) {
	type standing struct {
		checklist.Problem
		improvement bool
		severity    int
	}
	var all []standing
	matches := FingerprintOccurrences(findings)
	for _, f := range findings {
		p := f.Problem
		if p == nil || p.Verdict == VerdictWrong || p.Verdict == VerdictFixed || f.FingerprintBasis == nil {
			continue
		}
		x := standing{problemOf(f, run, finished), p.ResultItem == ItemImprovement, severityRank[f.Severity]}
		x.Hidden = hidden(f, matches[f.Fingerprint])
		all = append(all, x)
	}
	last := func(is bool) int {
		if is {
			return 1
		}
		return 0
	}
	slices.SortStableFunc(all, func(a, b standing) int {
		return cmp.Or(last(a.Hidden)-last(b.Hidden), last(a.improvement)-last(b.improvement), a.severity-b.severity)
	})
	out := []checklist.Problem{}
	for _, x := range all[:min(len(all), checklist.MaxProblems)] {
		out = append(out, x.Problem)
	}
	return out, len(all) - len(out)
}

// problemOf is the problem of a finding as the stage that found it and the
// last verdict on it recorded it, which the finding's own fields hold together.
func problemOf(f Finding, run, finished string) checklist.Problem {
	p := f.Problem
	e := map[string]any{"id": p.ID, "result_item": cmp.Or(p.RecordedItem, p.ResultItem), "severity": cmp.Or(p.RecordedSeverity, f.Severity),
		"title": f.Title, "impact": f.Impact, "fix": f.Recommendation.Summary}
	var again []string
	if len(f.Conditions) > 0 {
		e["condition"], again = f.Conditions[0].Statement, f.Conditions[0].EvidenceIDs
	}
	set := func(m map[string]any, field string, places []Location) {
		var refs []any
		for _, l := range places {
			refs = append(refs, AnalysisPlace{l.Path, l.StartLine, l.EndLine}.Ref())
		}
		if refs != nil {
			m[field] = refs
		}
	}
	set(e, "locations", f.Locations)
	if p.Earlier != nil && len(p.Earlier.Gone) > 0 {
		// The next source may have those files again, and says so if it has not.
		places, _ := e["locations"].([]any)
		for _, at := range p.Earlier.Gone {
			places = append(places, at)
		}
		e["locations"] = places
	}
	for field, id := range map[string]string{"checklist_id": p.ChecklistID, "promise_id": p.PromiseID} {
		if id != "" {
			e[field] = id
		}
	}
	if p.Occurs != "" {
		// The report keeps one value: the recheck's, or that of the stage that
		// found the problem where the recheck says none.
		e["occurs"] = p.Occurs
	}
	basis, _ := json.Marshal(f.FingerprintBasis)
	out := checklist.Problem{Stage: p.Stage, Entry: e, Commands: append([]string{}, p.Commands...), EvidenceRunID: run, FoundRunID: run, FoundAt: finished, Fingerprint: f.Fingerprint, FingerprintBasis: basis}
	if p.VerdictReason != "" {
		v := map[string]any{"verdict": p.Verdict, "reason": p.VerdictReason, "broken_promise": p.BrokenPromise, "user_harm": p.UserHarm}
		if p.RecordedSeverity != "" {
			v["severity"] = f.Severity
		}
		if p.Occurs != "" {
			v["occurs"] = p.Occurs
		}
		// The verdict names places of its own where it does not stand on what
		// the stage that found the problem named.
		if len(f.Claims) == 0 || !slices.Equal(again, f.Claims[0].EvidenceIDs) {
			var places []Location
			for _, x := range f.Evidence {
				if x.Location != nil && slices.Contains(again, x.ID) {
					places = append(places, *x.Location)
				}
			}
			set(v, "locations", places)
		}
		out.Verdict = v
	}
	if x := p.Earlier; x != nil {
		out.FoundRunID, out.FoundAt, out.Changed = x.FoundRunID, x.FoundAt, x.Changed
		if x.State == EarlierKept || x.State == EarlierNotChecked {
			out.EvidenceRunID, out.Commands = x.EvidenceRunID, append([]string{}, x.Commands...)
		}
	}
	return out
}

func (a *Analysis) documents(st AnalysisStage) *checklist.Documents {
	out := &checklist.Documents{Status: st.Status, Files: []checklist.Document{}, Promises: []checklist.Promise{}}
	for _, f := range st.Records["files"] {
		e := entry(f)
		out.Files = append(out.Files, checklist.Document{Path: e.str("path"), Result: e.str("result"), Note: e.note()})
	}
	for _, p := range a.Promises {
		out.Promises = append(out.Promises, checklist.Promise{ID: p.ID, Kind: p.Kind, Text: p.Text, Location: p.Location.Ref()})
	}
	if len(out.Files)+len(out.Promises) == 0 {
		return nil
	}
	return out
}

// notTried are the checks a stage could not make, those with one reason
// together, and the stage itself when it came to none of its checks. A check
// nobody recorded has the reason of its stage.
func (a *Analysis) notTried(st AnalysisStage) []checklist.NotTried {
	var out []checklist.NotTried
	add := func(id, name, reason string) {
		reason = cmp.Or(reason, st.Reason)
		i := slices.IndexFunc(out, func(x checklist.NotTried) bool { return x.Reason == reason })
		if i < 0 {
			i, out = len(out), append(out, checklist.NotTried{Stage: st.ID, Reason: reason, Checks: []checklist.Untried{}})
		}
		if c := (checklist.Untried{ID: id, Name: name}); !slices.Contains(out[i].Checks, c) {
			out[i].Checks = append(out[i].Checks, c)
		}
	}
	if st.Status == StageNotApplicable {
		return nil
	}
	switch domain.Stage(st.ID) {
	case domain.StageTest:
		for _, c := range a.Checklist {
			if c.Test.Result == ResultNotTried || c.Test.Result == "no_test" {
				add(c.ID, c.Name, c.Test.Note)
			}
		}
		var suites []guide.Entry
		for _, e := range st.Records["suites"] {
			suites = append(suites, e)
		}
		for _, e := range guide.NotRun(suites) {
			add("", e.Str("name"), e.Str("note"))
		}
	case domain.StageCodeReview:
		for _, c := range a.Checklist {
			for _, x := range []AnalysisReviewCheck{c.CodeReview.Errors, c.CodeReview.Security} {
				if x.Result == ResultNotTried {
					add(c.ID, c.Name, x.Note)
				}
			}
		}
	case domain.StageConformance:
		for _, p := range a.Promises {
			if p.Result == ResultNotTried {
				add(p.ID, p.Text, p.Note)
			}
		}
	case domain.StageApp:
		for _, c := range a.Checklist {
			// Risky code is not something to use.
			if len(c.App.Checks) == 0 && c.Kind != "risky_code" {
				add(c.ID, c.Name, "")
			}
			for _, x := range c.App.Checks {
				if x.Result == ResultNotTried {
					add(c.ID, cmp.Or(x.Action, c.Name), x.Note)
				}
			}
		}
	case domain.StageLoad:
		for _, list := range []string{"concurrent_checks", "restart_checks"} {
			for _, c := range st.Records[list] {
				if e := entry(c); e.str("result") == ResultNotTried {
					add(e.str("checklist_id"), cmp.Or(e.str("action"), e.str("stored"), e.str("id")), e.note())
				}
			}
		}
	default:
		return nil
	}
	if len(out) == 0 && st.Status != StageDone {
		return []checklist.NotTried{{Stage: st.ID, Reason: st.Reason, Checks: []checklist.Untried{}}}
	}
	return out
}

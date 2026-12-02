package report

import (
	"regexp"
	"slices"

	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
)

// Read-only exploration (docs/REPORT.md#모델-직접-읽기): an exploring model
// call reads and searches the snapshot through the platform's tools. The
// call records keep every tool call; the report counts, per role and for the
// run, the exploring calls, their tool calls, the reads requested, served
// and refused, the searches and the distinct lines and files served on
// request, and the refusals by code. Every count comes from the records,
// none from model text. The lines read on request are not the planned
// excerpts the ledger counts as sent.

// ExplorationSince is the first builder that writes code_review.exploration
// and the tool call fields of coverage.review_calls.
const ExplorationSince = 27

// Exploration counts the run's read-only exploration; present when a review
// call explored.
type Exploration struct {
	Run ExplorationCounts `json:"run"`
	// Roles are the exploring roles (investigate, then verify) with at least
	// one exploring call; Run sums them, except that its lines and files are
	// the union over the run.
	Roles []ExplorationCounts `json:"roles"`
	// Refusals count the tool calls that served nothing by refusal code
	// (record.ToolRefusals).
	Refusals map[string]int `json:"refusals"`
}

// ExplorationCounts are the exploration counts of a role or of the run.
type ExplorationCounts struct {
	Role string `json:"role,omitempty"`
	// Calls are the exploring model calls and ToolCalls their tool calls.
	Calls     int `json:"calls"`
	ToolCalls int `json:"tool_calls"`
	// ReadsRequested are the read calls; ReadsServed those that served a
	// range and ReadsRefused those refused.
	ReadsRequested int `json:"reads_requested"`
	ReadsServed    int `json:"reads_served"`
	ReadsRefused   int `json:"reads_refused"`
	Searches       int `json:"searches"`
	// LinesRead and FilesRead are the distinct lines and files the served
	// reads sent (their ranges, which the records keep as evidence).
	LinesRead int `json:"lines_read"`
	FilesRead int `json:"files_read"`
}

// explorationTally accumulates the counts of one role or of the run.
type explorationTally struct {
	ExplorationCounts
	lines map[string]map[int]bool
}

func (t *explorationTally) add(rec *record.Record, refusals map[string]int) {
	for _, c := range rec.Calls {
		if c.Turns == 0 {
			continue
		}
		t.Calls++
		t.ToolCalls += len(c.ToolCalls)
		for _, x := range c.ToolCalls {
			switch x.Tool {
			case record.ToolRead:
				t.ReadsRequested++
				if x.Refusal != "" {
					t.ReadsRefused++
				} else if x.EvidenceID != "" {
					t.ReadsServed++
				}
			case record.ToolSearch:
				t.Searches++
			}
			if x.Refusal != "" && refusals != nil {
				refusals[x.Refusal]++
			}
			if x.Tool == record.ToolRead && x.Refusal == "" && x.EvidenceID != "" {
				if t.lines == nil {
					t.lines = map[string]map[int]bool{}
				}
				if t.lines[x.Path] == nil {
					t.lines[x.Path] = map[int]bool{}
				}
				for n := x.StartLine; n <= x.EndLine; n++ {
					t.lines[x.Path][n] = true
				}
			}
		}
	}
	t.LinesRead, t.FilesRead = record.LineCount(t.lines), len(t.lines)
}

// exploration counts the exploration of the review records whose calls the
// report lists (composeReviews); nil when no call explored.
func exploration(recs []*record.Record) *Exploration {
	run := &explorationTally{}
	roles := map[string]*explorationTally{}
	out := &Exploration{Refusals: map[string]int{}}
	for _, rec := range recs {
		if !record.ExploringStage(rec.Stage) {
			continue
		}
		run.add(rec, out.Refusals)
		if roles[rec.Stage] == nil {
			roles[rec.Stage] = &explorationTally{ExplorationCounts: ExplorationCounts{Role: rec.Stage}}
		}
		roles[rec.Stage].add(rec, nil)
	}
	if run.Calls == 0 {
		return nil
	}
	out.Run = run.ExplorationCounts
	out.Roles = []ExplorationCounts{}
	for _, role := range explorationRoles {
		if t := roles[role]; t != nil && t.Calls > 0 {
			out.Roles = append(out.Roles, t.ExplorationCounts)
		}
	}
	return out
}

// explorationRoles are the roles that may explore, in plan order.
var explorationRoles = []string{record.StageInvestigate, record.StageVerify}

// searchedPaths are the files a record's search calls sent matching lines
// of, which count in the exposure next to the record's evidence; a reduced
// record names the files of the searches it could not store in its
// SearchShown.
func searchedPaths(rec *record.Record) []string {
	var out []string
	for _, s := range rec.SearchShown {
		out = append(out, s.Path)
	}
	for _, c := range rec.Calls {
		for _, x := range c.ToolCalls {
			if x.Refusal == "" {
				out = append(out, x.HitPaths...)
			}
		}
	}
	return out
}

var toolDigest = regexp.MustCompile(`^[0-9a-f]{64}$`)

// validateExploration checks the tool call fields of coverage.review_calls
// and code_review.exploration: only in a builder-27 report, on calls of the
// exploring roles; the object is present exactly when a call explored, its
// roles and run agree with those calls, and its counts add up.
func validateExploration(r Report) error {
	since := builderAtLeast(r.Builder.Version, ExplorationSince)
	type tally struct{ calls, tools int }
	byRole, run := map[string]*tally{}, tally{}
	for _, c := range r.Coverage.ReviewCalls {
		if c.Turns == 0 && c.ToolCalls == 0 && c.ToolDigest == "" {
			continue
		}
		switch {
		case !since:
			return invalidf("review call with exploration fields in a builder %s revision", r.Builder.Version)
		case !slices.Contains(explorationRoles, c.Role) || c.Turns < 1 || c.ToolCalls < 0 || c.ToolCalls > record.MaxToolCalls ||
			(c.ToolCalls == 0) != (c.ToolDigest == "") || (c.ToolDigest != "" && !toolDigest.MatchString(c.ToolDigest)):
			return invalidf("review call %s has invalid exploration fields", c.TaskKey)
		}
		if byRole[c.Role] == nil {
			byRole[c.Role] = &tally{}
		}
		byRole[c.Role].calls++
		byRole[c.Role].tools += c.ToolCalls
		run.calls++
		run.tools += c.ToolCalls
	}
	var x *Exploration
	if r.CodeReview != nil {
		x = r.CodeReview.Exploration
	}
	switch {
	case x == nil && run.calls == 0:
		return nil
	case x == nil && r.CodeReview == nil:
		return nil
	case x == nil:
		return invalidf("exploring review calls but no code_review.exploration")
	case !since || run.calls == 0:
		return invalidf("code_review.exploration without exploring calls or in a builder %s revision", r.Builder.Version)
	}
	counted := func(c ExplorationCounts) bool {
		return c.Calls > 0 && c.ToolCalls >= c.ReadsRequested+c.Searches && c.ReadsRequested >= c.ReadsServed+c.ReadsRefused &&
			c.ReadsServed >= 0 && c.ReadsRefused >= 0 && c.Searches >= 0 && c.FilesRead >= 0 && c.FilesRead <= c.LinesRead &&
			(c.ReadsServed == 0) == (c.LinesRead == 0)
	}
	if x.Run.Role != "" || !counted(x.Run) || x.Run.Calls != run.calls || x.Run.ToolCalls != run.tools {
		return invalidf("code_review.exploration.run does not match the exploring review calls")
	}
	sum, prev := ExplorationCounts{}, -1
	maxLines, maxFiles := 0, 0
	for _, c := range x.Roles {
		i := slices.Index(explorationRoles, c.Role)
		t := byRole[c.Role]
		if i <= prev || t == nil || !counted(c) || c.Calls != t.calls || c.ToolCalls != t.tools {
			return invalidf("code_review.exploration.roles does not match the exploring review calls")
		}
		prev = i
		sum.Calls += c.Calls
		sum.ToolCalls += c.ToolCalls
		sum.ReadsRequested += c.ReadsRequested
		sum.ReadsServed += c.ReadsServed
		sum.ReadsRefused += c.ReadsRefused
		sum.Searches += c.Searches
		sum.LinesRead += c.LinesRead
		sum.FilesRead += c.FilesRead
		maxLines, maxFiles = max(maxLines, c.LinesRead), max(maxFiles, c.FilesRead)
	}
	if len(x.Roles) != len(byRole) || sum.Calls != x.Run.Calls || sum.ToolCalls != x.Run.ToolCalls || sum.ReadsRequested != x.Run.ReadsRequested ||
		sum.ReadsServed != x.Run.ReadsServed || sum.ReadsRefused != x.Run.ReadsRefused || sum.Searches != x.Run.Searches ||
		x.Run.LinesRead > sum.LinesRead || x.Run.LinesRead < maxLines || x.Run.FilesRead > sum.FilesRead || x.Run.FilesRead < maxFiles {
		return invalidf("code_review.exploration counts do not add up")
	}
	refused := 0
	for code, n := range x.Refusals {
		if !slices.Contains(record.ToolRefusals, code) || n <= 0 {
			return invalidf("code_review.exploration.refusals has %q", code)
		}
		refused += n
	}
	if refused < x.Run.ReadsRefused || refused > x.Run.ToolCalls-x.Run.ReadsServed {
		return invalidf("code_review.exploration.refusals do not match the refused calls")
	}
	return nil
}

package guide

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"
)

// standingCases is the table prompts/guide/check_result.py is held to as well
// (scripts/bundle_checks/guide.py).
type standingCases struct {
	// Folded are the combinations of an item, a severity and how often it
	// happens that are folded; every other one is not.
	Folded   map[string]map[string][]string `json:"folded"`
	Standing []struct {
		Name    string
		Problem Entry
		Verdict Entry
		Want    Standing
	} `json:"standing"`
	Candidates []choice `json:"candidates"`
}

type choice struct {
	Name string
	// Earlier are the problems an earlier analysis left, with the last verdict
	// on them.
	Earlier []struct{ Entry, Verdict Entry }
	// Problems are the ones of this analysis, and Verdicts are on both.
	Problems, Verdicts []Entry
	Want               []string
}

func loadStanding(t *testing.T) standingCases {
	t.Helper()
	b, err := os.ReadFile("testdata/standing.json")
	if err != nil {
		t.Fatal(err)
	}
	var out standingCases
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// TC-1905: a problem that is rare or does not happen now is folded, a weakness
// only when it does not happen, a severe one never, and one that says nothing
// of how often it happens (an older record) never.
func TestWhichProblemsAreFolded(t *testing.T) {
	cases := loadStanding(t)
	items := []string{itemError, itemVulnerability, itemDocGap, ItemImprovement}
	if got := sortedKeys(cases.Folded); !slices.Equal(got, slices.Sorted(slices.Values(items))) {
		t.Fatalf("the table has the items %v", got)
	}
	for _, item := range items {
		for _, severity := range severities {
			for _, occurs := range []string{OccursUsual, OccursSometimes, OccursRare, OccursNone, ""} {
				want := slices.Contains(cases.Folded[item][severity], occurs)
				if got := (Standing{Item: item, Severity: severity, Occurs: occurs}).Folded(); got != want {
					t.Errorf("%s %s %q: folded %v, want %v", item, severity, occurs, got, want)
				}
			}
		}
	}
}

// TC-1905: the recheck's word on a problem comes before the one it was found
// with.
func TestWhereAProblemStands(t *testing.T) {
	for _, c := range loadStanding(t).Standing {
		if got := Stand(c.Problem, c.Verdict); got != c.Want {
			t.Errorf("%s: %+v, want %+v", c.Name, got, c.Want)
		}
	}
}

// resultOf is a result with nothing but problems and their verdicts.
func resultOf(problems, verdicts []Entry) *Result {
	return &Result{Stages: map[string]*StageResult{
		"code_review": {Lists: map[string][]Entry{listProblems: problems}},
		"recheck":     {Lists: map[string][]Entry{"verdicts": verdicts}},
	}}
}

func (c choice) result() *Result {
	r := resultOf(c.Problems, c.Verdicts)
	for _, e := range c.Earlier {
		r.Earlier.Problems = append(r.Earlier.Problems, Carried{Entry: e.Entry, Verdict: e.Verdict})
	}
	return r
}

// TC-1906: the problems to see first are chosen from the confirmed ones that
// are not folded, in the order to see them; where there are none, from what
// is left. A problem that was wrong or lies outside the change is never one.
// TC-1923: those an earlier analysis left are chosen from alike, but not one
// that is fixed now or that a person put aside.
func TestCandidatesToSeeFirst(t *testing.T) {
	p := pack(t)
	candidates := func(r *Result, outside func(Entry) bool) []string {
		var out []string
		for _, c := range p.Candidates(r, outside) {
			out = append(out, c.Problem.Str("id"))
		}
		return out
	}
	for _, c := range loadStanding(t).Candidates {
		r := c.result()
		if got := candidates(r, nil); !slices.Equal(got, c.Want) {
			t.Errorf("%s: %v, want %v", c.Name, got, c.Want)
		}
		if len(c.Want) < 2 {
			continue
		}
		away := func(e Entry) bool { return e.Str("id") == c.Want[0] }
		if got := candidates(r, away); !slices.Equal(got, c.Want[1:]) {
			t.Errorf("%s: %v without %s", c.Name, got, c.Want[0])
		}
		if old := r.carried(c.Want[0]); old != nil {
			old.Hidden = true
			if got := candidates(r, nil); !slices.Equal(got, c.Want[1:]) {
				t.Errorf("%s: %v where a person put %s aside", c.Name, got, c.Want[0])
			}
		}
	}
}

// TC-1906: a problem that is no candidate is sent back with the ones that are.
func TestPriorityIsACandidate(t *testing.T) {
	p := pack(t)
	entry := func(id string) json.RawMessage {
		return raw(t, Entry{"order": 1.0, "problem_id": id, "reason": "먼저 고친다"})
	}
	record := func(c int, id string, world World) string {
		h := p.NewBook(p.Stage("summary"), loadStanding(t).Candidates[c].result(), world).Hand(nil)
		_, faults, err := h.Record("priorities", entry(id))
		if err != nil {
			t.Fatal(err)
		}
		return texts(faults)
	}
	for id, want := range map[string]string{
		"high-rare": "", "weak-rare": "", "improves-often": "",
		"medium-rare": candidateFault("critical-none", "high-rare", "medium-promise", "improves-often", "medium-usual-a", "medium-usual-b", "medium-sometimes"),
	} {
		if got := record(0, id, World{}); got != want {
			t.Errorf("%s: %q, want %q", id, got, want)
		}
	}
	for _, id := range []string{"high-unconfirmed", "critical-wrong"} {
		if record(0, id, World{}) == "" {
			t.Errorf("%s was taken", id)
		}
	}
	if got := record(1, "medium-open", World{}); got != "" {
		t.Errorf("an unconfirmed one without a confirmed one: %s", got)
	}
	if got, want := record(1, "medium-rare", World{}), candidateFault("medium-open", "low-open"); got != want {
		t.Errorf("%q, want %q", got, want)
	}
	if got := record(2, "low-none", World{}); got != "" {
		t.Errorf("a rare one with nothing else: %s", got)
	}
	if got, want := record(3, "low-wrong", World{}), "problem_id: 먼저 볼 문제로 고를 것이 없다. 비워 둔다"; got != want {
		t.Errorf("%q, want %q", got, want)
	}
	if got := record(4, "old-raised", World{}); got != "" {
		t.Errorf("one of an earlier analysis: %s", got)
	}
	if got, want := record(4, "old-open", World{}), candidateFault("old-raised", "old-confirmed-now", "new-usual", "old-harmless", "old-silent", "old-lowered-now"); got != want {
		t.Errorf("%q, want %q", got, want)
	}
	outside := World{Outside: func(e Entry) bool { return e.Str("id") == "critical-none" }}
	if got := record(0, "critical-none", outside); got == "" {
		t.Error("a problem outside the change was taken")
	}
}

func candidateFault(ids ...string) string {
	return "problem_id: 먼저 볼 문제의 후보가 아니다. 후보에서 고른다: " + strings.Join(ids, ", ")
}

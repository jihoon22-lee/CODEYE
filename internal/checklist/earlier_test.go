package checklist

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
)

// TC-1890: the example of what a run starts from (examples/project-checklist.json,
// checked against the API schema) is what is sent, field for field.
func TestSavedExample(t *testing.T) {
	raw, err := os.ReadFile("../../examples/project-checklist.json")
	if err != nil {
		t.Fatal(err)
	}
	var example struct {
		Saved json.RawMessage `json:"saved"`
	}
	var saved Saved
	if err := json.Unmarshal(raw, &example); err != nil {
		t.Fatal(err)
	}
	if err := domain.DecodeStrict(example.Saved, &saved); err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(saved)
	if err != nil {
		t.Fatal(err)
	}
	got, err1 := domain.CanonicalJSON(b)
	want, err2 := domain.CanonicalJSON(example.Saved)
	if err1 != nil || err2 != nil || string(got) != string(want) {
		t.Errorf("sent\n%s\nwant\n%s", got, want)
	}
}

// TC-1891, TC-1917: what the last analysis left travels with the list as far
// as the message has room. What goes first is what matters least, and every
// entry that went is counted, the problems apart from the others.
func TestCarryLeavesOutTheLeastImportant(t *testing.T) {
	size := func(v any) int { b, _ := json.Marshal(v); return len(b) }
	earlier := func(text int) Earlier {
		long := strings.Repeat("가", text)
		e := Earlier{RunID: "run", FinishedAt: "2026-12-22T03:00:00Z", Documents: &Documents{Status: "done"}, MoreProblems: 7}
		for i := range 60 {
			id := fmt.Sprintf("item-%d", i)
			if i < 5 {
				e.Blockers = append(e.Blockers, Blocker{ID: id, Title: id, Reason: long, Unblock: long})
				e.Documents.Files = append(e.Documents.Files, Document{Path: id + ".md", Result: "read", Note: long})
			}
			if i < 40 {
				e.Problems = append(e.Problems, Problem{Stage: "test", Entry: map[string]any{"id": id, "title": long}, Verdict: map[string]any{"reason": long}, FingerprintBasis: json.RawMessage("{}")})
			}
			e.Documents.Promises = append(e.Documents.Promises, Promise{ID: id, Kind: "feature", Text: long, Location: "README.md:1"})
			e.NotTried = append(e.NotTried, NotTried{Stage: "app", Reason: long, Checks: []Untried{{ID: id, Name: id}, {ID: id, Name: "again"}}})
		}
		return e
	}
	const list = MaxBytes + 96<<10
	for _, c := range []struct {
		name                                  string
		text                                  int
		list                                  int // bytes the list itself takes
		notTried, problems, blockers, leftOut int
		documents                             bool
	}{
		{"all of it fits", 200, 0, 60, 40, 5, 0, true},
		{"beside the largest list and the most changed files", 200, list, 60, 40, 5, 0, true},
		{"long texts", 600, list, 35, 40, 5, 50, true},
		{"none of the checks fits", 743, list, 0, 40, 5, 120, true},
		{"the documents do not either", 1000, list, 0, 40, 5, 185, false},
		{"room for some of the problems", 1800, list, 0, 27, 5, 185, false},
		{"room for some of the blockers", 2600, MaxBytes + 400<<10, 0, 0, 3, 187, false},
	} {
		s := Saved{Revision: 1, Content: Content{Items: []Item{{ID: "a", HowToCheck: strings.Repeat("x", c.list)}}}, Changes: []FileChange{}}
		s.Carry(earlier(c.text))
		if n := size(s); n > MaxSavedBytes {
			t.Errorf("%s: %d bytes", c.name, n)
		}
		e := s.Earlier
		if len(e.NotTried) != c.notTried || (e.Documents != nil) != c.documents || len(e.Problems) != c.problems || e.MoreProblems != 7+40-c.problems || len(e.Blockers) != c.blockers || e.LeftOut != c.leftOut {
			t.Errorf("%s: %d not tried, documents %v, %d problems and %d more, %d blockers, %d left out", c.name, len(e.NotTried), e.Documents != nil, len(e.Problems), e.MoreProblems, len(e.Blockers), e.LeftOut)
		}
		for i, p := range e.Problems {
			if p.Entry["id"] != fmt.Sprintf("item-%d", i) {
				t.Errorf("%s: %v is at %d", c.name, p.Entry["id"], i)
			}
		}
		if e.RunID != "run" || e.FinishedAt == "" {
			t.Errorf("%s: %+v", c.name, e)
		}
	}
}

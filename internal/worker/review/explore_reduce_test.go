package review

import (
	"slices"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
)

// shownPaths are the files a record says searches showed the model: the hit
// paths of its stored tool calls and of the searches it could not store.
func shownPaths(r record.Record) []string {
	var out []string
	for _, c := range r.Calls {
		for _, t := range c.ToolCalls {
			out = append(out, t.HitPaths...)
		}
	}
	for _, s := range r.SearchShown {
		out = append(out, s.Path)
	}
	return out
}

func exploredRanges(r record.Record) []string {
	var out []string
	for _, e := range r.Evidence {
		if e.Origin == record.OriginExplored {
			out = append(out, e.ID)
		}
	}
	return out
}

// A record reduced because of its tool calls keeps what the model was
// shown: every served range stays in the evidence, and every file a search
// showed stays named, either in a stored tool call stripped of its
// free-form arguments or, when no call can be stored, in the record's list
// of search hits. Each reduction step gives a record that passes its checks.
func TestReductionKeepsSearchExposure(t *testing.T) {
	j := exploreJob(t)
	runRole(t, j, vetStub{}, &exploringCaller{script: validScript(t)}, "1.30.0")
	inv := readRecord(t, j, record.StageInvestigate)
	if !inv.Accepted() || len(inv.Calls) == 0 || len(inv.Calls[0].ToolCalls) == 0 {
		t.Fatalf("investigate %s %v", inv.Outcome, inv.Calls)
	}
	// A search the record cannot hold as it is (its query has a line
	// break) that showed two files.
	bad := record.ToolCall{Tool: record.ToolSearch, Query: "a\nb", Path: "svc", Hits: 3, HitPaths: []string{"svc/a/creds.go", "svc/b/charge.go"},
		HitLines: [][]int{{1}, {2, 4}}, Bytes: 90, Truncated: true}
	c := &inv.Calls[0]
	c.ToolCalls = append(c.ToolCalls, bad)
	c.ToolDigest = record.ToolDigest(c.ToolCalls)
	e := expectRecord(j, record.StageInvestigate)
	if _, err := record.Marshal(inv, e); err == nil {
		t.Fatal("the hostile search passed the record's checks")
	}
	ranges := exploredRanges(inv)
	for _, all := range []bool{false, true} {
		r := reduceExploration(inv, all)
		if _, err := record.Marshal(r, e); err != nil {
			t.Fatalf("all %v: %v", all, err)
		}
		if !slices.Equal(exploredRanges(r), ranges) || !slices.Contains(r.Limitations, record.LimExplorationReduced) {
			t.Fatalf("all %v: ranges %v limitations %v", all, exploredRanges(r), r.Limitations)
		}
		for _, p := range bad.HitPaths {
			if !slices.Contains(shownPaths(r), p) {
				t.Fatalf("all %v: %s no longer shown: %+v %+v", all, p, r.Calls[0].ToolCalls, r.SearchShown)
			}
		}
	}
	// The first step strips the search's free-form arguments and keeps it.
	r := reduceExploration(inv, false)
	last := r.Calls[0].ToolCalls[len(r.Calls[0].ToolCalls)-1]
	if last.Query != "" || last.Path != "" || last.Hits != 3 || !slices.Equal(last.HitPaths, bad.HitPaths) || !last.Truncated || r.SearchShown != nil {
		t.Fatalf("stripped %+v shown %+v", last, r.SearchShown)
	}
	// The last resort keeps no call and names the files with their lines.
	r = reduceExploration(inv, true)
	want := []record.ShownLines{{Path: "svc/a/creds.go", Lines: []int{1}}, {Path: "svc/b/charge.go", Lines: []int{2, 4}}}
	if len(r.Calls[0].ToolCalls) != 0 || !slices.EqualFunc(r.SearchShown, want, func(a, b record.ShownLines) bool { return a.Path == b.Path && slices.Equal(a.Lines, b.Lines) }) {
		t.Fatalf("last resort %+v %+v", r.Calls[0].ToolCalls, r.SearchShown)
	}
	// persistRecord stores the first step that passes.
	art, reduced, err := persistRecord(j, inv)
	if err != nil || !reduced {
		t.Fatal(err, reduced)
	}
	stored := readRecord(t, j, record.StageInvestigate)
	if art.Path == "" || !slices.Contains(shownPaths(stored), "svc/b/charge.go") {
		t.Fatalf("stored %+v", stored.Calls)
	}
}

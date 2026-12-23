package run

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/checklist"
	"github.com/jihoon22-lee/CODEYE/internal/worker/source"
	"github.com/jihoon22-lee/CODEYE/internal/worker/sourceexcerpt"
	"github.com/jihoon22-lee/CODEYE/internal/worker/stages/stagedoc"
)

// TC-1718: the places of the problems a stage recorded are citations of report
// findings, so their lines are kept with the run; a place outside the
// project's files asks for nothing.
func TestSourceExcerptsOfStageProblems(t *testing.T) {
	part, err := stagedoc.ReadPart(json.RawMessage(`{"status":"done","checks":[{"checklist_id":"loans","locations":["app/cli.py:3"]}],
		"problems":[{"id":"late","locations":["app/loans.py:88-90","README.md:20"]},{"id":"limit","locations":["app/loans.py:88","gone.py:1","app/loans.py"]}],
		"verdicts":[{"problem_id":"late","locations":["app/db.py:30"]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]source.Entry{}
	for _, p := range []string{"app/loans.py", "app/cli.py", "app/db.py", "README.md"} {
		files[p] = source.Entry{Path: p, SHA256: "sha-" + p, Kind: "file"}
	}
	g := excerptGroups{ends: map[excerptRequest]int{}}
	g.addStage(part, nil, func(p string) (string, bool) { e, ok := files[p]; return e.SHA256, ok })
	doc := g.collect("run", "attempt", "digest", files, map[string]bool{}, fakeSnapshot{}, func() bool { return false }, true, true)
	var got []string
	for _, x := range doc.Items {
		got = append(got, x.Path)
		if x.Path == "app/loans.py" && (x.Anchor != 88 || x.Excerpt.EndLine != 90) {
			t.Errorf("the longest citation of a line is kept: %+v", x)
		}
	}
	slices.Sort(got)
	if !slices.Equal(got, []string{"README.md", "app/db.py", "app/loans.py"}) || len(doc.Omitted) != 0 {
		t.Fatalf("excerpts of %v, omitted %+v", got, doc.Omitted)
	}
	// A model reads a file with a secret on a known line without that line; the
	// report still has no text of the file.
	doc = g.collect("run", "attempt", "digest", files, map[string]bool{"app/loans.py": true}, fakeSnapshot{}, func() bool { return false }, true, true)
	if len(doc.Items) != 2 || slices.ContainsFunc(doc.Items, func(x sourceexcerpt.Item) bool { return x.Path == "app/loans.py" }) || len(doc.Omitted) != 0 {
		t.Errorf("a file with a secret: %+v, omitted %+v", doc.Items, doc.Omitted)
	}
	// A document no excerpt is made of, for its size, is not one the bundle had
	// no room for, and a line as far down as only such a document has does not
	// make the others' reasons unreadable (TC-1872).
	big, sha := int64(6<<20), strings.Repeat("b", 64)
	files["docs/manual.md"] = source.Entry{Path: "docs/manual.md", SHA256: sha, Kind: "file", Size: &big}
	large, err := stagedoc.ReadPart(json.RawMessage(`{"status":"done","problems":[{"id":"manual","locations":["docs/manual.md:600000"]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	g.addStage(large, nil, func(p string) (string, bool) { return sha, true })
	for _, stopped := range []bool{false, true} {
		doc = g.collect("run", "attempt", "digest", files, map[string]bool{}, fakeSnapshot{}, func() bool { return stopped }, true, true)
		body, err := sourceexcerpt.Encode(doc)
		if err != nil {
			t.Fatal(err)
		}
		if _, why := sourceexcerpt.Check(body, "run", "attempt", "digest", func(p string) (string, bool) { e, ok := files[p]; return e.SHA256, ok }); why != "" ||
			slices.ContainsFunc(doc.Omitted, func(o sourceexcerpt.Omission) bool { return o.Path == "docs/manual.md" }) || stopped != (len(doc.Omitted) > 0) {
			t.Errorf("stopped %v: refused for %q, omitted %+v", stopped, why, doc.Omitted)
		}
	}
	g = excerptGroups{ends: map[excerptRequest]int{}}
	if g.addStage(stagedoc.Part{}, nil, func(string) (string, bool) { return "", false }); !g.empty() {
		t.Error("a stage without a problem asks for nothing")
	}
}

// TC-1929: the problems the last analysis left are findings of this report too,
// so the lines they and their verdicts name in this source are kept with the
// run.
func TestSourceExcerptsOfCarriedProblems(t *testing.T) {
	left := &stagedoc.Earlier{Problems: []stagedoc.Problem{
		{Problem: checklist.Problem{Entry: map[string]any{"id": "any-member", "locations": []any{"app/books.py:57-60"}}, Verdict: map[string]any{"locations": []any{"app/books.py:57", "app/auth.py:12"}}}},
		{Problem: checklist.Problem{Entry: map[string]any{"id": "narrow-window"}}, Gone: []string{"app/list.py:4"}},
	}}
	files := map[string]source.Entry{}
	for _, p := range []string{"app/books.py", "app/auth.py"} {
		files[p] = source.Entry{Path: p, SHA256: "sha-" + p, Kind: "file"}
	}
	g := excerptGroups{ends: map[excerptRequest]int{}}
	g.addStage(stagedoc.Part{}, left, func(p string) (string, bool) { e, ok := files[p]; return e.SHA256, ok })
	doc := g.collect("run", "attempt", "digest", files, map[string]bool{}, fakeSnapshot{}, func() bool { return false }, true, true)
	got := map[string]int{}
	for _, x := range doc.Items {
		got[x.Path] = x.Excerpt.EndLine
	}
	if !maps.Equal(got, map[string]int{"app/books.py": 60, "app/auth.py": 12}) || len(doc.Omitted) != 0 {
		t.Errorf("excerpts of %v, omitted %+v", got, doc.Omitted)
	}
}

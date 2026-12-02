package review

import (
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/explore"
	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
	"github.com/jihoon22-lee/CODEYE/internal/worker/source"
)

// withEntries adds manifest file entries (no content: the path gates run
// before any read).
func withEntries(j *analysis.Job, paths ...string) {
	size := int64(10)
	for _, p := range paths {
		j.Snapshot.Manifest.Entries = append(j.Snapshot.Manifest.Entries, source.Entry{Path: p, Kind: "file", Size: &size, SHA256: strings.Repeat("a", 64)})
	}
}

// The path gates that keep out what is not the project's source are the
// review's own: build output and installed dependencies are refused
// (not_project_source, the generatedDirs and node_modules of
// reviewDataPath); vendored code, test data, hidden and underscore
// directories are open on purpose (wider than the review's selection of
// code to send, docs/REVIEW.md#읽기-전용-탐색).
func TestExploreNotProjectSource(t *testing.T) {
	j := exploreJob(t)
	withEntries(&j, "dist/app.js", "svc/build/gen.py", "target/classes/A.java", "web/node_modules/x/i.js", "py/venv/lib/site.py",
		"py/__pycache__/m.py", "cov/htmlcov/index.html", "BUILD/x.c",
		"vendor/x/y.go", "third_party/z/z.c", "svc/testdata/in.txt", ".github/workflows/ci.yml", "_tools/t.go")
	x := exploreStage(t, j).newExploreSource()
	for p, want := range map[string]string{
		"dist/app.js": explore.RefuseNotProject, "svc/build/gen.py": explore.RefuseNotProject, "target/classes/A.java": explore.RefuseNotProject,
		"web/node_modules/x/i.js": explore.RefuseNotProject, "py/venv/lib/site.py": explore.RefuseNotProject,
		"py/__pycache__/m.py": explore.RefuseNotProject, "cov/htmlcov/index.html": explore.RefuseNotProject, "BUILD/x.c": explore.RefuseNotProject,
		"vendor/x/y.go": "", "third_party/z/z.c": "", "svc/testdata/in.txt": "", ".github/workflows/ci.yml": "", "_tools/t.go": "",
	} {
		if got := x.pathRefusal(x.entries[p]); got != want {
			t.Errorf("%s: %q, want %q", p, got, want)
		}
	}
	for _, f := range x.Files() {
		if notProjectSource(f.Path) {
			t.Fatalf("listed %s", f.Path)
		}
	}
}

// In a pull request a file the pull request does not change is refused,
// unless the request already sent it: the boundary of the lead follow-up
// (outsideChange), which reads again what the investigation sent.
func TestExplorePullRequestBoundaryIsTheLeadBoundary(t *testing.T) {
	j := exploreJob(t)
	j.PullRequest = &domain.PullRequestJob{Changed: []string{"svc/b/charge.go"}}
	s := exploreStage(t, j)
	s.explorer = s.newExploreSource()
	s.rec.Evidence = []record.Excerpt{{ID: "x", Path: "gateway.go", Kind: "code", Start: 1, End: 1}}
	x := s.exploreRequest().(*exploreSource)
	for p, want := range map[string]string{"svc/b/charge.go": "", "gateway.go": "", "AGENTS.md": explore.RefuseOutsideChange} {
		if _, code, err := x.Lines(p); err != nil || code != want {
			t.Errorf("%s: %q %v, want %q", p, code, err, want)
		}
	}
	changed := changedSet(j)
	for _, p := range []string{"svc/b/charge.go", "gateway.go", "AGENTS.md"} {
		if outsideChange(changed, p) != (p != "svc/b/charge.go") {
			t.Errorf("outsideChange %s", p)
		}
	}
}

// The tool list names only files a read may serve: a file found
// unreadable by reading it (here a generated file) is no longer listed,
// and no size is shown.
func TestExploreListOnlyReadable(t *testing.T) {
	x := exploreStage(t, exploreJob(t)).newExploreSource()
	listed := func(p string) bool {
		for _, f := range x.Files() {
			if f.Path == p {
				return true
			}
		}
		return false
	}
	if !listed("svc/a/gen.go") {
		t.Fatal("gen.go not listed before it was read")
	}
	if _, code, _ := x.Lines("svc/a/gen.go"); code != explore.RefuseGenerated || listed("svc/a/gen.go") {
		t.Fatalf("generated file %q still listed", code)
	}
	srv, err := explore.Start(x, explore.Budget{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	text, _ := callExploreTool(t, srv, "codeye_list_files", map[string]any{})
	if strings.Contains(text, "bytes") || strings.Contains(text, "svc/a/gen.go") || !strings.Contains(text, "gateway.go\n") {
		t.Fatalf("list %q", text)
	}
}

// An explored excerpt has the kind and path class a platform excerpt of
// the same path has: a candidate citing only an explored test or vendored
// excerpt is not about shipped code, as one citing a sent excerpt of that
// path is not.
func TestExploredExcerptsKeepThePathClass(t *testing.T) {
	x := exploreStage(t, exploreJob(t)).newExploreSource()
	for p, notShipped := range map[string]bool{"svc/b/charge_test.go": true, "vendor/x/y.go": true, "svc/b/charge.go": false} {
		ex := x.excerpts([]explore.Served{{Path: p, Start: 1, End: 2, EvidenceID: x.EvidenceID(p, 1, 2), Text: "a\nb"}})
		if len(ex) != 1 {
			t.Fatalf("%s: %+v", p, ex)
		}
		sent := record.Excerpt{ID: "sent", Path: p, Kind: record.SourceKind(p), Start: 1, End: 2}
		if ex[0].Kind != sent.Kind || record.PathClass(ex[0].Path) != record.PathClass(p) {
			t.Fatalf("%s: kind %q, sent %q", p, ex[0].Kind, sent.Kind)
		}
		for _, catalog := range []map[string]record.Excerpt{{ex[0].ID: ex[0]}, {"sent": sent}} {
			var id string
			for k := range catalog {
				id = k
			}
			c := record.Candidate{Origin: record.StageInvestigate, Evidence: []string{id}}
			if c.OnlyNotShipped(catalog) != notShipped {
				t.Errorf("%s (%s): not shipped %v", p, id, !notShipped)
			}
		}
	}
}

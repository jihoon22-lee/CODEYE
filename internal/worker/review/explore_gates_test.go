package review

import (
	"os"
	"path/filepath"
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

// The path gate that keeps out what is not the project's source is the
// review's own (excludedSource): a non-Go source file below a build-output
// or installed-dependency directory is refused (not_project_source); Go
// files there, which the review sends, and files of no source ecosystem
// are not; vendored code, test data, hidden and underscore directories are
// open on purpose (wider than the review's selection of code to send,
// docs/REVIEW.md#모델-직접-읽기).
func TestExploreNotProjectSource(t *testing.T) {
	j := exploreJob(t)
	withEntries(&j, "dist/app.js", "svc/build/gen.py", "target/classes/A.java", "web/node_modules/x/i.js", "py/venv/lib/site.py",
		"py/__pycache__/m.py", "cov/htmlcov/app.js", "BUILD/x.c", "internal/build/x.go", "cmd/dist/main.go", "dist/notes.txt",
		"vendor/x/y.go", "third_party/z/z.c", "svc/testdata/in.txt", ".github/workflows/ci.yml", "_tools/t.go")
	x := exploreStage(t, j).newExploreSource()
	for p, want := range map[string]string{
		"dist/app.js": explore.RefuseNotProject, "svc/build/gen.py": explore.RefuseNotProject, "target/classes/A.java": explore.RefuseNotProject,
		"web/node_modules/x/i.js": explore.RefuseNotProject, "py/venv/lib/site.py": explore.RefuseNotProject,
		"py/__pycache__/m.py": explore.RefuseNotProject, "cov/htmlcov/app.js": explore.RefuseNotProject, "BUILD/x.c": explore.RefuseNotProject,
		"internal/build/x.go": "", "cmd/dist/main.go": "", "dist/notes.txt": "",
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
	for p := range map[string]bool{"internal/build/x.go": true, "cmd/dist/main.go": true, "dist/app.js": true, "BUILD/x.c": true} {
		if notProjectSource(p) && !excludedSource(p) {
			t.Fatalf("%s refused by exploration but sent by the review", p)
		}
	}
}

// In a pull request a file the pull request does not change is refused,
// unless the request already sent its code or tests: the boundary of the
// lead follow-up (outsideChange), which reads again the code and test
// excerpts the investigation sent. A sent document opens nothing.
func TestExplorePullRequestBoundaryIsTheLeadBoundary(t *testing.T) {
	j := exploreJob(t)
	j.PullRequest = &domain.PullRequestJob{Changed: []string{"svc/b/charge.go"}}
	s := exploreStage(t, j)
	s.explorer = s.newExploreSource()
	s.rec.Evidence = []record.Excerpt{{ID: "x", Path: "gateway.go", Kind: "code", Start: 1, End: 1}, {ID: "d", Path: "AGENTS.md", Kind: "document", Start: 1, End: 1}}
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

// The tool list names only files a read may serve: a file whose content a
// gate refuses (a generated header, a credential in the text) is never
// listed, also before any read asked for it, and no size is shown.
func TestExploreListOnlyReadable(t *testing.T) {
	x := exploreStage(t, exploreJob(t)).newExploreSource()
	srv, err := explore.Start(x, explore.Budget{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	text, _ := callExploreTool(t, srv, "codeye_list_files", map[string]any{})
	if strings.Contains(text, "bytes") || strings.Contains(text, "svc/a/gen.go") || strings.Contains(text, "svc/a/creds.go") || !strings.Contains(text, "gateway.go\n") {
		t.Fatalf("list %q", text)
	}
	if _, code, _ := x.Lines("svc/a/gen.go"); code != explore.RefuseGenerated {
		t.Fatalf("generated file %q", code)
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

// Through the real tool server: a manifest symlink is refused, and a file or
// directory replaced by a link out of the snapshot after the manifest is
// never followed: the read fails as the platform's own read does (the call
// ends, explore.ErrSourceFailed) and nothing of the target is served.
func TestExploreLinksDoNotEscape(t *testing.T) {
	outside := filepath.Join(t.TempDir(), "outside.go")
	if err := os.WriteFile(outside, []byte("package outside\nconst Escaped = 1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, replaced := range []string{"svc/b/charge.go", "svc/b"} {
		j := exploreJob(t)
		target := outside
		if replaced == "svc/b" {
			target = filepath.Dir(outside)
		}
		x := exploreStage(t, j).newExploreSource()
		var cause error
		srv, err := explore.Start(x, explore.Budget{}, func(c error) { cause = c })
		if err != nil {
			t.Fatal(err)
		}
		if text, isErr := callExploreTool(t, srv, "codeye_read_source", map[string]any{"path": "link.go", "start_line": 1, "end_line": 1}); !isErr || text != "refused: "+explore.RefuseSymlink {
			t.Fatalf("manifest link: %q", text)
		}
		p := filepath.Join(j.Snapshot.SnapshotDir, replaced)
		if err := os.Chmod(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(p, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.RemoveAll(p); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, p); err != nil {
			t.Fatal(err)
		}
		if replaced == "svc/b" {
			if err := os.WriteFile(filepath.Join(filepath.Dir(outside), "charge.go"), []byte("package outside\nconst Escaped = 2\n"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		text, _ := callExploreTool(t, srv, "codeye_read_source", map[string]any{"path": "svc/b/charge.go", "start_line": 1, "end_line": 2})
		search, _ := callExploreTool(t, srv, "codeye_search_source", map[string]any{"text": "Escaped"})
		log := srv.Close()
		if strings.Contains(text+search, "Escaped") || !log.SourceFailed || cause != explore.ErrSourceFailed || len(log.Served) != 0 {
			t.Fatalf("%s replaced: read %q search %q, log %+v", replaced, text, search, log)
		}
	}
}

// A file the secrets scanner withheld is refused by path before any read,
// is not listed and shows no line in a search.
func TestExploreSecretsScannerWithheld(t *testing.T) {
	j := exploreJob(t)
	s := exploreStage(t, j)
	s.screen.withheld["gateway.go"] = true
	x := s.newExploreSource()
	srv, err := explore.Start(x, explore.Budget{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	read, _ := callExploreTool(t, srv, "codeye_read_source", map[string]any{"path": "gateway.go", "start_line": 1, "end_line": 3})
	list, _ := callExploreTool(t, srv, "codeye_list_files", map[string]any{})
	search, _ := callExploreTool(t, srv, "codeye_search_source", map[string]any{"text": "package"})
	if read != "refused: "+explore.RefuseWithheld || strings.Contains(list, "gateway.go") || strings.Contains(search, "gateway.go") || !strings.Contains(search, "path: ") {
		t.Fatalf("read %q\nlist %q\nsearch %q", read, list, search)
	}
}

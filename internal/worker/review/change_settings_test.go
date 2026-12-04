package review

import (
	"slices"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/reposettings"
	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
	"github.com/jihoon22-lee/CODEYE/internal/worker/source"
)

// TC-781: the repository settings and the merge-base secrets scan (A114,
// A116). The settings exclude the changed file whose removed lines the
// pull request would send: the scan's candidates and counts still hold it
// (they come from the change context alone), no request carries its
// removed lines, and where the removed-line check sees the file its
// reason is repository_settings, not not_in_snapshot.
func TestRemovedLinesOfAFileTheSettingsExclude(t *testing.T) {
	j := changedModules(t, guard, "")
	if !slices.Contains(source.BaseCandidates(j.Snapshot.Change), "gateway.go") {
		t.Fatal("the fixture's removed lines are not a scan candidate")
	}
	s := &roleStage{j: j}
	if blocks, why := s.removedOf(j.Snapshot.Change, j.Snapshot.Change.Files[1]); why != "" || len(blocks) != 1 {
		t.Fatalf("without settings the lines are withheld (%q)", why)
	}
	j.RepositorySettings = reposettings.Build(reposettings.Settings{Exclude: []string{"gateway.go"}}, j.Scope)
	view := j.ReviewView()
	s = &roleStage{j: view, full: &j}
	if blocks, why := s.removedOf(j.Snapshot.Change, j.Snapshot.Change.Files[1]); why != record.RemovedWithheldRepositorySettings || len(blocks) != 0 {
		t.Fatalf("excluded file: %d blocks, reason %q", len(blocks), why)
	}
	// The scan is the change context's, whatever the settings say.
	if v, _ := j.Snapshot.BaseScan.Verdict("gateway.go"); v != source.BaseClean {
		t.Fatalf("verdict %q", v)
	}
	f := &scriptedCaller{script: validScript(t)}
	runRole(t, j, vetStub{obs: gatewayObservation}, f, "1.27.4")
	if len(f.requests) == 0 {
		t.Fatal("no request")
	}
	for _, q := range f.requests {
		if strings.Contains(string(q.Input), `"kind":"removed"`) || strings.Contains(string(q.Input), "errNoSend") {
			t.Fatalf("%s request carries removed lines of an excluded file", q.Role)
		}
	}
	// The review view leaves the file out of every focus, so the run never
	// offers its removed lines and records no reason for them.
	inv := readRecord(t, j, "investigate")
	c := inv.ChangeContext
	if c == nil || len(c.RemovedBlocks) != 0 || len(c.RemovedWithheld) != 0 || c.BaseScan == nil || c.BaseScan.Files != 1 {
		t.Fatalf("record %+v", c)
	}
}

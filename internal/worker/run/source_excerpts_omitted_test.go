package run

import (
	"fmt"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
	"github.com/jihoon22-lee/CODEYE/internal/worker/source"
	"github.com/jihoon22-lee/CODEYE/internal/worker/sourceexcerpt"
)

// screenedSnapshot is fakeSnapshot whose citation at line 21 is in a file the
// credential screen withholds.
type screenedSnapshot struct{ fakeSnapshot }

func (s screenedSnapshot) Range(e source.Entry, start, end int) (sourceexcerpt.Excerpt, string) {
	if start == 21 {
		return sourceexcerpt.Excerpt{}, sourceexcerpt.OmitCredentialScreen
	}
	return s.fakeSnapshot.Range(e, start, end)
}

func screenedFixture() (map[string]source.Entry, excerptGroups) {
	files := map[string]source.Entry{"a.go": {Path: "a.go", SHA256: "sha-a.go", Kind: "file"}}
	g := excerptGroups{ends: map[excerptRequest]int{}}
	g.addRecord(syntheticReview("a.go", 4, 0), false) // cites lines 1, 11, 21, 31
	return files, g
}

// TC-591: a finding citation in a file the credential screen withholds
// is listed with that reason when the controller reads the omissions
// edition, so the report can say why instead of excerpt_not_stored.
func TestSourceExcerptsListScreenedFindingCitations(t *testing.T) {
	files, g := screenedFixture()
	doc := g.collect("run", "attempt", "snapshot", files, map[string]bool{}, screenedSnapshot{}, func() bool { return false }, true, true)
	if len(doc.Items) != 3 || doc.SchemaVersion != sourceexcerpt.OmittedVersion {
		t.Fatalf("%d windows as %s, want 3 as %s", len(doc.Items), doc.SchemaVersion, sourceexcerpt.OmittedVersion)
	}
	want := sourceexcerpt.Omission{Path: "a.go", SHA256: "sha-a.go", Anchor: 21, Reason: sourceexcerpt.OmitCredentialScreen}
	if len(doc.Omitted) != 1 || doc.Omitted[0] != want {
		t.Fatalf("omitted %+v, want %+v", doc.Omitted, want)
	}
	body, err := sourceexcerpt.Encode(doc)
	if err != nil {
		t.Fatal(err)
	}
	if _, reason := sourceexcerpt.Check(body, "run", "attempt", "snapshot", func(p string) (string, bool) { return files[p].SHA256, true }); reason != "" {
		t.Fatalf("the bundle is refused: %s", reason)
	}
}

// TC-592: a controller that does not announce the omissions edition gets
// the edition it already reads, with no omissions (old controller, new
// worker); a bundle without omissions keeps the earlier edition too.
func TestSourceExcerptsListNoOmissionsForAnOlderController(t *testing.T) {
	files, g := screenedFixture()
	doc := g.collect("run", "attempt", "snapshot", files, map[string]bool{}, screenedSnapshot{}, func() bool { return false }, true, false)
	if len(doc.Items) != 3 || doc.Omitted != nil || doc.SchemaVersion != sourceexcerpt.Version {
		t.Fatalf("%d windows and %d omissions as %s", len(doc.Items), len(doc.Omitted), doc.SchemaVersion)
	}
	doc = g.collect("run", "attempt", "snapshot", files, map[string]bool{}, fakeSnapshot{}, func() bool { return false }, true, true)
	if len(doc.Items) != 4 || doc.Omitted != nil || doc.SchemaVersion != sourceexcerpt.Version {
		t.Fatalf("%d windows and %d omissions as %s, want the earlier edition", len(doc.Items), len(doc.Omitted), doc.SchemaVersion)
	}
}

// TC-591: a finding citation the bundle's byte cap left out is listed as
// such; the omissions fit in the room held back for them.
func TestSourceExcerptsListFindingCitationsTheCapsLeftOut(t *testing.T) {
	files := map[string]source.Entry{}
	g := excerptGroups{ends: map[excerptRequest]int{}}
	var rec record.Record
	var cited []string
	for i := range 250 {
		file := fmt.Sprintf("f%03d.go", i)
		files[file] = source.Entry{Path: file, SHA256: "sha-" + file, Kind: "file"}
		id := "ev_find_" + file
		rec.Evidence = append(rec.Evidence, record.Excerpt{ID: id, Path: file, SHA256: "sha-" + file, Start: 1, End: 20, Kind: "code", Origin: record.OriginCited})
		cited = append(cited, id)
	}
	rec.Candidates = []record.Candidate{{CandidateText: record.CandidateText{ID: "investigate_1", Evidence: cited}}}
	g.addRecord(rec, false)
	doc := g.collect("run", "attempt", "snapshot", files, map[string]bool{}, bulkySnapshot{}, func() bool { return false }, true, true)
	body, err := sourceexcerpt.Encode(doc)
	if err != nil || len(body) > sourceexcerpt.MaxBytes {
		t.Fatalf("bundle of %d bytes, %v", len(body), err)
	}
	if len(doc.Items)+len(doc.Omitted) != 250 || len(doc.Omitted) == 0 {
		t.Fatalf("%d windows and %d omissions of 250 citations", len(doc.Items), len(doc.Omitted))
	}
	for _, o := range doc.Omitted {
		if o.Reason != sourceexcerpt.OmitBundleLimit {
			t.Fatalf("omission %+v, want the caps as reason", o)
		}
	}
	if _, reason := sourceexcerpt.Check(body, "run", "attempt", "snapshot", func(p string) (string, bool) { return files[p].SHA256, true }); reason != "" {
		t.Fatalf("the bundle is refused: %s", reason)
	}
	t.Logf("%d windows, %d omissions, %d bytes", len(doc.Items), len(doc.Omitted), len(body))
}

package run

import (
	"fmt"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
	"github.com/jihoon22-lee/CODEYE/internal/worker/source"
	"github.com/jihoon22-lee/CODEYE/internal/worker/sourceexcerpt"
)

// fakeSnapshot serves every requested range of a known file as numbered lines.
type fakeSnapshot struct{}

func (fakeSnapshot) lines(start, end int) sourceexcerpt.Excerpt {
	var lines []string
	for n := start; n <= end; n++ {
		lines = append(lines, fmt.Sprintf("line %d", n))
	}
	return sourceexcerpt.Excerpt{StartLine: start, EndLine: end, Text: strings.Join(lines, "\n")}
}

func (s fakeSnapshot) Range(_ source.Entry, start, end int) (sourceexcerpt.Excerpt, string) {
	return s.lines(start, min(end, start+5)), ""
}

func (s fakeSnapshot) DocumentRange(_ source.Entry, start, end int) (sourceexcerpt.Excerpt, bool) {
	return s.lines(start, end), true
}

func (s fakeSnapshot) Diagnostic(_ source.Entry, anchor int) (sourceexcerpt.Excerpt, bool) {
	return s.lines(max(anchor-3, 1), anchor+5), true
}

// syntheticReview is one accepted record whose candidates and verifications
// cite n ranges of one file, and whose strengths cite m more.
func syntheticReview(file string, n, m int) record.Record {
	var r record.Record
	var cited, strengths []string
	for i := range n + m {
		id := fmt.Sprintf("ev_%s_%d", file, i)
		r.Evidence = append(r.Evidence, record.Excerpt{ID: id, Path: file, SHA256: "sha-" + file, Start: 10*i + 1, End: 10*i + 4, Kind: "code", Origin: record.OriginCited})
		if i < n {
			cited = append(cited, id)
		} else {
			strengths = append(strengths, id)
		}
	}
	half := len(cited) / 2
	r.Candidates = []record.Candidate{{CandidateText: record.CandidateText{ID: "investigate_1", Evidence: cited[:half]}}}
	r.Verifications = []record.Verification{{CandidateID: "investigate_1", SupportingEvidence: cited[half:]}}
	if len(strengths) > 0 {
		r.Strengths = []record.Strength{{EvidenceIDs: strengths}}
	}
	return r
}

// TC-452: the citations of report findings get room before tool diagnostics,
// however many of each an attempt has, and a bundle that needs more than the
// narrow edition's 128 windows is written as the wide edition.
func TestSourceExcerptsKeepEveryFindingCitationBeforeDiagnostics(t *testing.T) {
	files := map[string]source.Entry{}
	g := excerptGroups{ends: map[excerptRequest]int{}}
	// Two large records (a whole investigation and its verification) and a
	// small one, as in a run whose verify cites dozens of ranges.
	for _, spec := range []struct {
		file   string
		n, ext int
	}{{"verify.go", 50, 4}, {"investigate.go", 50, 4}, {"slice.go", 12, 0}} {
		files[spec.file] = source.Entry{Path: spec.file, SHA256: "sha-" + spec.file, Kind: "file"}
		g.addRecord(syntheticReview(spec.file, spec.n, spec.ext), spec.file == "investigate.go")
	}
	// Ninety tool diagnostics in three observation documents.
	for d := range 3 {
		file := fmt.Sprintf("lint%d.go", d)
		files[file] = source.Entry{Path: file, SHA256: "sha-" + file, Kind: "file"}
		var group []excerptRequest
		for i := range 30 {
			group = append(group, excerptRequest{Key: sourceexcerpt.Key{Path: file, SHA256: "sha-" + file, Line: 20*i + 5}})
		}
		g.diagnostics = append(g.diagnostics, group)
	}
	doc := g.collect("run", "attempt", "snapshot", files, map[string]bool{}, fakeSnapshot{}, func() bool { return false }, true, false)

	stored := map[sourceexcerpt.Key]bool{}
	for _, item := range doc.Items {
		stored[item.Key()] = true
	}
	for _, file := range []string{"verify.go", "investigate.go", "slice.go"} {
		n := map[string]int{"verify.go": 50, "investigate.go": 50, "slice.go": 12}[file]
		for i := range n {
			if key := (sourceexcerpt.Key{Path: file, SHA256: "sha-" + file, Line: 10*i + 1}); !stored[key] {
				t.Errorf("finding citation %v has no stored window", key)
			}
		}
	}
	diagnostics := 0
	for key := range stored {
		if strings.HasPrefix(key.Path, "lint") {
			diagnostics++
		}
	}
	if diagnostics != 90 {
		t.Errorf("stored %d of 90 diagnostic windows; the wide edition has room for all", diagnostics)
	}
	if len(doc.Items) <= sourceexcerpt.NarrowMaxItems || doc.SchemaVersion != sourceexcerpt.WideVersion {
		t.Fatalf("%d windows written as %s, want the wide edition above %d", len(doc.Items), doc.SchemaVersion, sourceexcerpt.NarrowMaxItems)
	}
	body, err := sourceexcerpt.Encode(doc)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := sourceexcerpt.Decode(body, "run", "attempt", "snapshot", func(p string) (string, bool) { return files[p].SHA256, true }); !ok {
		t.Fatal("the wide bundle does not decode")
	}
	// The same document under a narrow edition exceeds its item cap.
	doc.SchemaVersion = sourceexcerpt.DocumentVersion
	body, _ = sourceexcerpt.Encode(doc)
	if _, ok := sourceexcerpt.Decode(body, "run", "attempt", "snapshot", func(p string) (string, bool) { return files[p].SHA256, true }); ok {
		t.Fatal("a narrow edition accepted more than 128 windows")
	}
}

// A bundle within the narrow cap keeps the earlier edition, so a controller
// that knows only those editions still reads it.
func TestSourceExcerptsStayNarrowWhenTheyFit(t *testing.T) {
	files := map[string]source.Entry{"a.go": {Path: "a.go", SHA256: "sha-a.go", Kind: "file"}}
	g := excerptGroups{ends: map[excerptRequest]int{}}
	g.addRecord(syntheticReview("a.go", 6, 2), false)
	doc := g.collect("run", "attempt", "snapshot", files, map[string]bool{}, fakeSnapshot{}, func() bool { return false }, true, false)
	if len(doc.Items) != 8 || doc.SchemaVersion != sourceexcerpt.Version {
		t.Fatalf("%d windows as %s, want 8 as %s", len(doc.Items), doc.SchemaVersion, sourceexcerpt.Version)
	}
	// Finding citations come first, then the other model citations.
	for i, item := range doc.Items[:6] {
		if item.Anchor != 10*i+1 {
			t.Fatalf("window %d anchors line %d, want the finding citations first", i, item.Anchor)
		}
	}
}

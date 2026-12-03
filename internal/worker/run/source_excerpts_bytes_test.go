package run

import (
	"fmt"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
	"github.com/jihoon22-lee/CODEYE/internal/worker/source"
	"github.com/jihoon22-lee/CODEYE/internal/worker/sourceexcerpt"
)

// bulkySnapshot serves model ranges of nearly the 1,800-byte window cap.
type bulkySnapshot struct{ fakeSnapshot }

func (bulkySnapshot) Range(_ source.Entry, start, _ int) (sourceexcerpt.Excerpt, string) {
	var lines []string
	for range 20 {
		lines = append(lines, strings.Repeat("z", 84))
	}
	return sourceexcerpt.Excerpt{StartLine: start, EndLine: start + 19, Text: strings.Join(lines, "\n")}, ""
}

// TC-452: 250 near-cap finding citations would fill the 384 KiB byte cap on
// their own; the byte floors still leave text for the read-change-test
// triple, the other model citations and the tool diagnostics. Every window
// left out is a citation the report then marks excerpt_not_stored (TC-453).
func TestSourceExcerptsByteFloorsKeepEveryClass(t *testing.T) {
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
	files["flow.go"] = source.Entry{Path: "flow.go", SHA256: "sha-flow.go", Kind: "file"}
	var strengths []string
	for i, line := range []int{100, 200, 300, 400, 500} {
		id := fmt.Sprintf("ev_other_%d", i)
		rec.Evidence = append(rec.Evidence, record.Excerpt{ID: id, Path: "flow.go", SHA256: "sha-flow.go", Start: line, End: line + 19, Kind: "code", Origin: record.OriginCited})
		strengths = append(strengths, id)
	}
	rec.Strengths = []record.Strength{{EvidenceIDs: strengths}}
	g.addRecord(rec, false)
	// The workflow triple (three ranges of one file) and 60 diagnostics.
	var triple []excerptRequest
	for _, line := range []int{10, 30, 50} {
		r := excerptRequest{Key: sourceexcerpt.Key{Path: "flow.go", SHA256: "sha-flow.go", Line: line}, model: true}
		g.ends[r] = line + 19
		triple = append(triple, r)
	}
	g.workflow = [][]excerptRequest{triple}
	files["lint.go"] = source.Entry{Path: "lint.go", SHA256: "sha-lint.go", Kind: "file"}
	var diags []excerptRequest
	for i := range 60 {
		diags = append(diags, excerptRequest{Key: sourceexcerpt.Key{Path: "lint.go", SHA256: "sha-lint.go", Line: 20*i + 5}})
	}
	g.diagnostics = [][]excerptRequest{diags}

	doc := g.collect("run", "attempt", "snapshot", files, map[string]bool{}, bulkySnapshot{}, func() bool { return false }, true, false)
	body, err := sourceexcerpt.Encode(doc)
	if err != nil || len(body) > sourceexcerpt.MaxBytes {
		t.Fatalf("bundle of %d bytes, %v", len(body), err)
	}
	count := map[string]int{}
	for _, item := range doc.Items {
		switch {
		case item.Path == "lint.go":
			count["diagnostics"]++
		case item.Path == "flow.go" && item.Anchor < 100:
			count["triple"]++
		case item.Path == "flow.go":
			count["other"]++
		default:
			count["findings"]++
		}
	}
	if count["triple"] != 3 || count["other"] != 5 || count["diagnostics"] != 60 || count["findings"] < 150 {
		t.Fatalf("windows per class %v: a class was starved", count)
	}
	if count["findings"] == 250 {
		t.Fatal("fixture does not reach the byte cap")
	}
	t.Logf("windows per class %v, %d bytes", count, len(body))
}

// A window the budget refused in an early pass is taken by a later pass once
// the classes after it left room: the diagnostics floor goes unused here.
func TestSourceExcerptsRetryWindowsTheBudgetRefused(t *testing.T) {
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
	first := excerptGroups{findings: g.findings, ends: g.ends}
	doc := first.collect("run", "attempt", "snapshot", files, map[string]bool{}, bulkySnapshot{}, func() bool { return false }, true, false)
	body, _ := sourceexcerpt.Encode(doc)
	// With no other class, the findings use the floors too: the bundle ends
	// within one window of the byte cap.
	if len(body) < sourceexcerpt.MaxBytes-4<<10 {
		t.Fatalf("refused finding windows were not retried: %d windows, %d bytes", len(doc.Items), len(body))
	}
}

// Without the controller announcing the wide edition, a bundle never holds
// more than the narrow edition's windows and keeps an edition it reads.
func TestSourceExcerptsStayNarrowForAnOlderController(t *testing.T) {
	files := map[string]source.Entry{}
	g := excerptGroups{ends: map[excerptRequest]int{}}
	for _, spec := range []string{"a.go", "b.go", "c.go"} {
		files[spec] = source.Entry{Path: spec, SHA256: "sha-" + spec, Kind: "file"}
		g.addRecord(syntheticReview(spec, 60, 0), false)
	}
	doc := g.collect("run", "attempt", "snapshot", files, map[string]bool{}, fakeSnapshot{}, func() bool { return false }, false, false)
	if len(doc.Items) != sourceexcerpt.NarrowMaxItems || doc.SchemaVersion != sourceexcerpt.Version {
		t.Fatalf("%d windows as %s, want %d as %s", len(doc.Items), doc.SchemaVersion, sourceexcerpt.NarrowMaxItems, sourceexcerpt.Version)
	}
}

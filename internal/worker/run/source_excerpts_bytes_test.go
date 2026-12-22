package run

import (
	"fmt"
	"strings"
	"testing"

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

// citeBulk makes g ask for the first 20 lines of n files, each a problem's
// place in a window near the size cap.
func (g *excerptGroups) citeBulk(files map[string]source.Entry, n int) {
	var keys []excerptRequest
	for i := range n {
		file := fmt.Sprintf("f%03d.go", i)
		files[file] = source.Entry{Path: file, SHA256: "sha-" + file, Kind: "file"}
		r := excerptRequest{Key: sourceexcerpt.Key{Path: file, SHA256: "sha-" + file, Line: 1}, model: true}
		g.ends[r] = 20
		keys = append(keys, r)
	}
	g.findings = append(g.findings, keys)
}

// TC-452: 250 near-cap finding citations would fill the 384 KiB byte cap on
// their own; the byte floor still leaves text for the tool diagnostics. Every
// window left out is a citation the report then marks excerpt_not_stored
// (TC-453).
func TestSourceExcerptsByteFloorKeepsTheDiagnostics(t *testing.T) {
	files := map[string]source.Entry{}
	g := excerptGroups{ends: map[excerptRequest]int{}}
	g.citeBulk(files, 250)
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
		if item.Path == "lint.go" {
			count["diagnostics"]++
		} else {
			count["findings"]++
		}
	}
	if count["diagnostics"] != 60 || count["findings"] < 150 {
		t.Fatalf("windows per class %v: a class was starved", count)
	}
	if count["findings"] == 250 {
		t.Fatal("fixture does not reach the byte cap")
	}
	t.Logf("windows per class %v, %d bytes", count, len(body))
}

// A window the budget refused in an early pass is taken by a later pass once
// the diagnostics left room: the diagnostics floor goes unused here.
func TestSourceExcerptsRetryWindowsTheBudgetRefused(t *testing.T) {
	files := map[string]source.Entry{}
	g := excerptGroups{ends: map[excerptRequest]int{}}
	g.citeBulk(files, 250)
	doc := g.collect("run", "attempt", "snapshot", files, map[string]bool{}, bulkySnapshot{}, func() bool { return false }, true, false)
	body, _ := sourceexcerpt.Encode(doc)
	// With no diagnostics, the findings use the floor too: the bundle ends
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
		g.cite(spec, 60)
	}
	doc := g.collect("run", "attempt", "snapshot", files, map[string]bool{}, fakeSnapshot{}, func() bool { return false }, false, false)
	if len(doc.Items) != sourceexcerpt.NarrowMaxItems || doc.SchemaVersion != sourceexcerpt.Version {
		t.Fatalf("%d windows as %s, want %d as %s", len(doc.Items), doc.SchemaVersion, sourceexcerpt.NarrowMaxItems, sourceexcerpt.Version)
	}
}

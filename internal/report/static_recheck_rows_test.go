package report

import (
	"encoding/json"
	"slices"
	"sort"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/govet"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/obsdoc"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/opengrep"
	"github.com/jihoon22-lee/CODEYE/internal/worker/source"
)

// TC-1567: the rows the worker rechecks are the rows the report shows first:
// the same staticcheck and go vet documents through the decoders and the
// grade, and through StaticRowsShownFirst and GoVetRowsShownFirst, give the
// same first observations of the static analysis area's default list.
func TestStaticRowsAgreeWithTheReport(t *testing.T) {
	sc, vet := staticcheckTask(t), goVet(t)
	f := analyzerFixture(t, nil, vet, sc)
	r := build(t, f.in, DefaultRegistry())
	obsByID := map[string]Observation{}
	for _, o := range r.Observations {
		obsByID[o.ID] = o
	}
	var want []string
	reference := 0
	for _, x := range r.Findings {
		if len(x.ObservationIDs) == 0 || findingArea(x, obsByID) != AreaStatic {
			continue
		}
		if x.Reference != "" {
			reference++
			continue
		}
		want = append(want, x.ObservationIDs[0])
	}
	if len(want) == 0 || reference == 0 {
		t.Fatalf("the fixture needs rows on both lists: %d shown, %d reference", len(want), reference)
	}
	var m source.Manifest
	if err := json.Unmarshal(f.in.SourceManifest, &m); err != nil {
		t.Fatal(err)
	}
	lookup := func(p string) (string, bool) {
		for _, e := range m.Entries {
			if e.Path == p {
				return e.SHA256, true
			}
		}
		return "", false
	}
	var got []string
	for _, a := range f.in.Artifacts {
		body, ok := f.in.Bodies[a.ID]
		if !ok || a.Role != "observations" {
			continue
		}
		var head struct {
			TaskKey string `json:"task_key"`
		}
		_ = json.Unmarshal(body, &head)
		in := StaticRecheckInput{TaskKey: head.TaskKey, Lookup: lookup, Succeeded: true}
		var rows []StaticRecheckRow
		if head.TaskKey == "go-vet" {
			var d govet.Document
			if err := domain.DecodeStrict(body, &d); err != nil {
				t.Fatal(err)
			}
			rows = GoVetRowsShownFirst(d, in)
		} else {
			d, err := obsdoc.Decode(body, obsdoc.Expect{TaskKey: head.TaskKey, Snapshot: f.in.Snapshot.ManifestDigest, Lookup: lookup})
			if err != nil {
				t.Fatal(err)
			}
			rows = StaticRowsShownFirst(d, in)
		}
		for _, row := range rows {
			if row.Severity == "" || row.Path == "" || row.StartLine < 1 || row.Tool == "" {
				t.Fatalf("row %+v", row)
			}
			got = append(got, row.ObservationID)
		}
	}
	sort.Strings(want)
	sort.Strings(got)
	if !slices.Equal(want, got) {
		t.Fatalf("report %v\nworker %v", want, got)
	}
}

// TC-1567: a secrets document has no static rows, and an observation the
// repository settings leave out or the tool reported suppressed is none.
func TestStaticRowsLeaveOutSecretsAndSuppressed(t *testing.T) {
	sc := staticcheckTask(t)
	f := analyzerFixture(t, nil, sc)
	var body []byte
	for _, a := range f.in.Artifacts {
		if a.Role == "observations" {
			body = f.in.Bodies[a.ID]
		}
	}
	var m source.Manifest
	_ = json.Unmarshal(f.in.SourceManifest, &m)
	lookup := func(p string) (string, bool) {
		for _, e := range m.Entries {
			if e.Path == p {
				return e.SHA256, true
			}
		}
		return "", false
	}
	d, err := obsdoc.Decode(body, obsdoc.Expect{TaskKey: "staticcheck", Snapshot: f.in.Snapshot.ManifestDigest, Lookup: lookup})
	if err != nil {
		t.Fatal(err)
	}
	all := StaticRowsShownFirst(d, StaticRecheckInput{TaskKey: "staticcheck", Lookup: lookup, Succeeded: true})
	if len(all) == 0 {
		t.Fatal("no rows")
	}
	if rows := StaticRowsShownFirst(d, StaticRecheckInput{TaskKey: "gitleaks", Lookup: lookup, Succeeded: true}); len(rows) != 0 {
		t.Fatalf("secrets rows %+v", rows)
	}
	for i := range d.Observations {
		d.Observations[i].Suppressed = true
	}
	if rows := StaticRowsShownFirst(d, StaticRecheckInput{TaskKey: "staticcheck", Lookup: lookup, Succeeded: true}); len(rows) != 0 {
		t.Fatalf("suppressed rows %+v", rows)
	}
	// A file whose bytes differ from the manifest is not a row.
	if rows := StaticRowsShownFirst(d, StaticRecheckInput{TaskKey: "staticcheck", Succeeded: true}); len(rows) != 0 {
		t.Fatalf("unverified rows %+v", rows)
	}
}

// TC-1594: an Opengrep row is not shown first, so it is not a row the worker
// rechecks: the shared function leaves it out, while the same document read
// as another analyzer's still has its rows.
func TestStaticRowsLeaveOutOpengrep(t *testing.T) {
	sc := staticcheckTask(t)
	f := analyzerFixture(t, nil, sc)
	var body []byte
	for _, a := range f.in.Artifacts {
		if a.Role == "observations" {
			body = f.in.Bodies[a.ID]
		}
	}
	var m source.Manifest
	_ = json.Unmarshal(f.in.SourceManifest, &m)
	lookup := func(p string) (string, bool) {
		for _, e := range m.Entries {
			if e.Path == p {
				return e.SHA256, true
			}
		}
		return "", false
	}
	d, err := obsdoc.Decode(body, obsdoc.Expect{TaskKey: "staticcheck", Snapshot: f.in.Snapshot.ManifestDigest, Lookup: lookup})
	if err != nil {
		t.Fatal(err)
	}
	in := StaticRecheckInput{TaskKey: "staticcheck", Lookup: lookup, Succeeded: true}
	if len(StaticRowsShownFirst(d, in)) == 0 {
		t.Fatal("no rows to compare")
	}
	d.Analyzer.ID = opengrep.AnalyzerID
	if rows := StaticRowsShownFirst(d, in); len(rows) != 0 {
		t.Fatalf("opengrep rows %+v", rows)
	}
	// TC-1708: asked for by their reference reason they are all there, and
	// asking for a reason they do not have gives none.
	in.Reference = RefNoisyRule
	if rows := StaticRowsShownFirst(d, in); len(rows) == 0 || rows[0].Tool != opengrep.AnalyzerID {
		t.Fatalf("rows of a noisy rule %+v", rows)
	}
	in.Reference = RefNotAProblem
	if rows := StaticRowsShownFirst(d, in); len(rows) != 0 {
		t.Fatalf("rows of another reason %+v", rows)
	}
}

package report

import (
	"fmt"
	"io"
	"maps"
	"reflect"
	"slices"
	"testing"
)

// Section references may be in tool order. The export lists the findings in
// report order, with the titles of this projection and without editing r.
func TestSectionFindingsPreserveRepeatedReferences(t *testing.T) {
	v := view{
		R:            Report{Findings: []Finding{{ID: "b", Title: "original b"}, {ID: "a", Title: "original a"}}},
		FindingTitle: map[string]string{"a": "label a", "b": "label b"},
	}
	before := slices.Clone(v.R.Findings)
	got := v.sectionFindings([]string{"a", "unknown", "b", "b"})
	want := []Finding{{ID: "b", Title: "label b"}, {ID: "b", Title: "label b"}, {ID: "a", Title: "label a"}}
	if !reflect.DeepEqual(got, want) || !reflect.DeepEqual(before, v.R.Findings) {
		t.Fatalf("section %v, original %v", got, v.R.Findings)
	}
	if len(v.sectionFindings(nil)) != 0 {
		t.Fatal("an empty section listed findings")
	}
}

// A rule may have multiple diagnostics per finding. The unchanged tool
// findings sharing a row count for the prefix, but AI candidates never do.
func TestStaticRecheckOwnersInReportOrder(t *testing.T) {
	r := Report{
		Findings: []Finding{
			{ID: "one", ObservationIDs: []string{"a", "b"}},
			{ID: "model", ObservationIDs: []string{"b", "c"}},
			{ID: "two", ObservationIDs: []string{"c", "d"}},
			{ID: "three", ObservationIDs: []string{"e", "a"}},
		},
		CodeReview: &CodeReviewSection{FindingIDs: []string{"model"}},
	}
	if indexRecheckOwners(r) != nil {
		t.Fatal("indexed tool owners when there are no rechecks to display")
	}
	r.Findings[0].Recheck = &FindingRecheck{Outcome: RecheckOutcomeSupported}
	r.Findings[1].Recheck = &FindingRecheck{Outcome: RecheckOutcomeInconclusive}
	r.Findings[3].Recheck = &FindingRecheck{Outcome: RecheckOutcomeRefuted}
	owners := indexRecheckOwners(r)
	for _, tc := range []struct {
		ids  []string
		want []int
	}{
		{[]string{"e", "b", "d", "a", "a", "missing"}, []int{0, 2, 3}},
		{[]string{"c", "d"}, []int{2}},
		{[]string{"b", "a"}, []int{0, 3}},
		{nil, nil},
	} {
		got := owners.of(tc.ids)
		if !slices.Equal(got, tc.want) {
			t.Fatalf("owners of %v: %v, want %v", tc.ids, got, tc.want)
		}
		if len(got) > 0 {
			got[0] = -1
		}
		if !slices.Equal(owners.of(tc.ids), tc.want) {
			t.Fatalf("row changed the index for %v", tc.ids)
		}
	}
}

func TestFindingIndexKeepsSeverityTiesAndProjectionTitles(t *testing.T) {
	r := Report{Overview: &Overview{}, Findings: []Finding{
		{ID: "first", Title: "one", Severity: "low"},
		{ID: "second", Title: "two", Severity: "high"},
		{ID: "third", Title: "three", Severity: "high"},
	}}
	before := slices.Clone(r.Findings)
	v := secView{view: newView(r, "0", Korean)}
	v.FindingTitle["second"] = "translated"
	for range 2 {
		index := v.FindingIndex()
		var got []string
		for _, row := range index.Rows {
			got = append(got, row.Title)
		}
		if !slices.Equal(got, []string{"translated", "three", "one"}) || !reflect.DeepEqual(r.Findings, before) {
			t.Fatalf("index %q, source %v", got, r.Findings)
		}
	}
}

// The records below multiply a captured document to measure the layouts,
// not the analyzer. Give each observation a distinct location and message
// so grouping by rule cannot hide a quadratic scan for a finding title.
func BenchmarkDistinctFindings(b *testing.B) {
	for _, n := range []int{100, 1000, 5000} {
		b.Run(fmt.Sprintf("%d", n), func(b *testing.B) {
			task := goVet(b)
			sample := task.doc["observations"].([]any)[0].(map[string]any)
			rows := make([]any, n)
			for i := range rows {
				o := maps.Clone(sample)
				o["id"] = fmt.Sprintf("obs_%020x", i+1)
				loc := maps.Clone(sample["location"].(map[string]any))
				loc["start_line"], loc["end_line"] = i+1, i+1
				o["location"] = loc
				o["raw_message"] = fmt.Sprintf("Copy passes lock by value: example.test/probe/bad.T%d contains sync.Mutex", i)
				rows[i] = o
			}
			task.doc["observations"] = rows
			task.doc["parse"].(map[string]any)["observations"] = n
			r := build(b, newFixture(b, task).in, DefaultRegistry())
			if len(r.Findings) != n {
				b.Fatalf("got %d findings, want %d", len(r.Findings), n)
			}
			body, err := MarshalStored(r)
			if err != nil {
				b.Fatal(err)
			}
			digest := Digest(body)
			for _, detail := range []string{DetailSummary, DetailFull} {
				b.Run(detail, func(b *testing.B) {
					b.ReportAllocs()
					for b.Loop() {
						layout := PrepareText(r, digest, Korean, detail)
						if err := layout.WriteMarkdown(io.Discard); err != nil {
							b.Fatal(err)
						}
						if err := layout.WriteHTML(io.Discard); err != nil {
							b.Fatal(err)
						}
					}
				})
			}
		})
	}
}

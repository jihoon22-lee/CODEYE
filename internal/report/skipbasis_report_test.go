package report

import (
	"encoding/json"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/skipbasis"
)

// A report the builder writes for an analysis whose every task succeeded but
// that had no model review (the common default without a configured model)
// is partial; its limitations repeat for the same inputs, so it is a basis
// a scheduled run with the same inputs may skip on. The same run with a
// required tool record that never arrived is not.
func TestBuiltPartialReportIsASkipBasis(t *testing.T) {
	asked := func(r Report) (bool, string) {
		t.Helper()
		body, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		return skipbasis.Report(r.Status, body)
	}

	f := newFixture(t, goVet(t))
	got := build(t, f.in, DefaultRegistry())
	if got.Status != StatusPartial {
		t.Fatalf("status %s, want partial without model review", got.Status)
	}
	if ok, why := asked(got); !ok {
		t.Fatalf("partial report without model review is no basis: %s; limitations %v", why, got.Limitations)
	}

	f = newFixture(t, goVet(t))
	delete(f.in.Bodies, f.docArt)
	got = build(t, f.in, DefaultRegistry())
	if ok, why := asked(got); ok || why != "limitation:"+LimArtifactMissing {
		t.Fatalf("missing required record: %v %q; limitations %v", ok, why, got.Limitations)
	}
}

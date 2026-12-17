package report

import (
	"bytes"
	"encoding/json"
	"os/exec"
	"slices"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/govet"
)

// cgoVetDoc is the fixture go vet document turned into a second run with
// the cgo pass (A179): the compile probe, the go list and compile probe
// with cgo on, then go.vet.split. With cgo false the limitation stays
// cgo_disabled.
func cgoVetDoc(t *testing.T, cgo bool) taskSpec {
	t.Helper()
	vet := goVet(t)
	d := vet.doc
	execs := d["executions"].([]any)
	clone := func(i int, name string) map[string]any {
		m := map[string]any{}
		for k, v := range execs[i].(map[string]any) {
			m[k] = v
		}
		m["name"] = name
		return m
	}
	d["executions"] = append(execs, clone(2, "go.list.compiled"), clone(2, govet.ExecListCgo), clone(2, govet.ExecCompiledCgo), clone(3, "go.vet.split"))
	for _, o := range d["observations"].([]any) {
		o.(map[string]any)["raw_ref"].(map[string]any)["execution"] = "go.vet.split"
	}
	var lims []any
	for _, l := range d["limitations"].([]any) {
		if l != govet.LimCgoDisabled || !cgo {
			lims = append(lims, l)
		}
	}
	if cgo {
		lims = append(lims, govet.LimCgoEnabled)
	}
	slices.SortFunc(lims, func(a, b any) int { return strings.Compare(a.(string), b.(string)) })
	d["limitations"] = lims
	return vet
}

func rejected(r Report) bool {
	return slices.ContainsFunc(r.Limitations, func(l string) bool { return strings.HasPrefix(l, LimArtifactRejected) })
}

// TC-1503: the report takes a go vet document of a second run with cgo on
// (its go list and compile probe with cgo between the probe and the second
// run, limitation cgo_enabled) and refuses the same executions without the
// limitation. The published schema takes it.
func TestGoVetCgoPassDocument(t *testing.T) {
	r := build(t, analyzerFixture(t, nil, cgoVetDoc(t, true)).in, DefaultRegistry())
	if err := ValidateBuilt(r); err != nil {
		t.Fatal(err)
	}
	if rejected(r) || toolRow(r, "go-vet") == nil {
		t.Fatalf("cgo document rejected: %v", r.Limitations)
	}
	r = build(t, analyzerFixture(t, nil, cgoVetDoc(t, false)).in, DefaultRegistry())
	if !rejected(r) {
		t.Fatal("cgo executions without cgo_enabled were taken")
	}

	if err := exec.Command("python3", "-c", "import jsonschema, referencing, yaml").Run(); err != nil {
		t.Skip("python3 with jsonschema is required for schema validation")
	}
	d := cgoVetDoc(t, true).doc
	d["stderr_failures"] = []any{map[string]any{"execution": govet.ExecListCgo, "kind": "other", "package": "", "path": nil, "line": 0, "column": 0, "message": "x", "byte_offset": 0}}
	body, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("python3", "-c", `import json,sys
sys.path.insert(0,"../../scripts")
from bundle_checks.common import make_validators
make_validators()["go-vet-observations.schema.json"].validate(json.load(sys.stdin))`)
	cmd.Stdin = bytes.NewReader(body)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
}

// TC-1503: a Go task that left packages out without trying cgo shows one
// static-analysis gap line per missing thing, naming its tasks; the label
// says what was missing.
func TestCgoNotTriedGaps(t *testing.T) {
	vet, sc := goVet(t), staticcheckTask(t)
	for _, ts := range []taskSpec{vet, sc} {
		lims := append(ts.doc["limitations"].([]any), govet.LimCgoNotAllowed)
		slices.SortFunc(lims, func(a, b any) int { return strings.Compare(a.(string), b.(string)) })
		ts.doc["limitations"] = lims
	}
	r := build(t, analyzerFixture(t, nil, vet, sc).in, DefaultRegistry())
	if err := ValidateBuilt(r); err != nil {
		t.Fatal(err)
	}
	var lines []string
	for _, g := range r.Gaps {
		if strings.HasPrefix(g.Code, "cgo_") {
			lines = append(lines, g.Section+"|"+g.Code+"|"+deref(g.Subject))
		}
	}
	if !slices.Equal(lines, []string{SectionStaticAnalysis + "|" + GapCgoNotAllowed + "|go-vet, staticcheck"}) {
		t.Fatalf("gaps %v", lines)
	}
	if md := string(RenderMarkdown(r, "", Korean)); !strings.Contains(md, Korean.Labels["gap."+GapCgoNotAllowed]) {
		t.Fatal("markdown lacks the cgo gap label")
	}
}

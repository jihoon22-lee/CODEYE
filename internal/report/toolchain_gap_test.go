package report

import (
	"strings"
	"testing"
)

// A Go task that ended toolchain_unavailable and recorded both versions says
// which Go the module asks for and which the node runs, on the screen model,
// the exported Markdown and HTML, and the grouped summary (TC-1413).
func TestToolchainGapNamesBothVersions(t *testing.T) {
	r := storedExample(t, "../../examples/report.json")
	r.Builder.Version = BuilderVersion
	n := 0
	for i, g := range r.Gaps {
		if g.Code == "task_failed" && deref(g.Detail) == "toolchain_unavailable" && deref(g.Subject) == "go-vet.m02" {
			r.Gaps[i].Toolchain = &GapToolchain{Required: "1.27.5", Node: "1.27.4"}
			n++
		}
	}
	if n != 1 {
		t.Fatalf("the example has %d go-vet.m02 toolchain gaps", n)
	}
	const sentence = "모듈이 요구하는 Go는 1.27.5, 노드의 Go는 1.27.4입니다"
	for _, detail := range []string{DetailSummary, DetailFull} {
		md, html := renderBoth(t, r, detail)
		for name, out := range map[string]string{"markdown": md, "html": html} {
			if !strings.Contains(strings.ReplaceAll(out, `\`, ""), sentence) {
				t.Errorf("%s (%s) lacks %q", name, detail, sentence)
			}
		}
	}
	// The other toolchain gap has no versions and keeps the generic sentence.
	md, _ := renderBoth(t, r, DetailFull)
	if !strings.Contains(md, mdText(reasonText(Korean, "toolchain_unavailable"))) {
		t.Error("the gap without versions lost its generic sentence")
	}
}

// (TC-1414) A revision before the builder that stores the versions may not carry them,
// and a pair that is no Go version is refused.
func TestToolchainGapValidation(t *testing.T) {
	for _, tc := range []struct {
		name, version string
		pair          GapToolchain
		ok            bool
	}{
		{"current", BuilderVersion, GapToolchain{"1.27.5", "1.27.4"}, true},
		{"earlier builder", "37", GapToolchain{"1.27.5", "1.27.4"}, false},
		{"not a version", BuilderVersion, GapToolchain{"latest", "1.27.4"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := storedExample(t, "../../examples/report.json")
			r.Builder.Version = tc.version
			for i, g := range r.Gaps {
				if deref(g.Subject) == "go-vet.m02" && deref(g.Detail) == "toolchain_unavailable" {
					p := tc.pair
					r.Gaps[i].Toolchain = &p
				}
			}
			err := validateGapToolchains(r)
			if (err == nil) != tc.ok {
				t.Fatalf("err %v", err)
			}
		})
	}
}

func TestToolchainVersionsFromRecordedText(t *testing.T) {
	got := toolchainVersions([]string{"go: cannot find main module", "go: go.mod requires go >= 1.27.5 (running go 1.27.4; GOTOOLCHAIN=local)"})
	if got == nil || got[0] != "1.27.5" || got[1] != "1.27.4" {
		t.Fatalf("got %v", got)
	}
	if toolchainVersions([]string{"toolchain not available"}) != nil {
		t.Fatal("a text without both versions names none")
	}
}

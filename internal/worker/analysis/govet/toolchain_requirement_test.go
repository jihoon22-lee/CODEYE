package govet

import "testing"

// The go command names both versions when GOTOOLCHAIN=local stops it; the
// report words them on the gap line (TC-1414).
func TestParseToolchainRequirement(t *testing.T) {
	for _, tc := range []struct {
		name, text, required, running string
		ok                            bool
	}{
		{"module", "go: go.mod requires go >= 1.27.5 (running go 1.27.4; GOTOOLCHAIN=local)", "1.27.5", "1.27.4", true},
		{"dependency", "go: example.com/x@v1.2.0 requires go >= 1.30 (running go 1.27.4; GOTOOLCHAIN=local)", "1.30", "1.27.4", true},
		{"no switch note", "go.mod requires go >= 1.28rc1 (running go 1.27.4)", "1.28rc1", "1.27.4", true},
		{"download refused", "go: download go1.99.0 for linux/amd64: toolchain not available", "", "", false},
		{"other text", "go: cannot find main module", "", "", false},
		{"not a version", "requires go >= latest (running go dev; GOTOOLCHAIN=local)", "", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req, run, ok := ParseToolchainRequirement(tc.text)
			if ok != tc.ok || req != tc.required || run != tc.running {
				t.Fatalf("got %q %q %v", req, run, ok)
			}
		})
	}
}

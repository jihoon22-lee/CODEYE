package report

import (
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"strings"
	"testing"
)

// testdata/builder29 holds the stored examples as builder 29 published them,
// before the builder listed the calls of a review record it set aside for
// its lineage. builder29Outputs are the SHA-256 digests of what the
// renderers of that builder produced for them (Markdown and HTML at both
// detail levels, the JSON export with and without code).
var builder29Outputs = map[string]map[string]string{
	"report.json": {
		"markdown-summary": "66a04bab129a8afdfea604d4518b7f7b6261c23f6a52385a5bbc58093049363c",
		"html-summary":     "c443664197a67e0fefa94633428391af748966edc005e928dd359261ae8e4bc7",
		"markdown-full":    "1fc8b1b3a34b6b082901cdf4163591649be186dd3dd636901a096346db9f28d5",
		"html-full":        "5ad1d7f2cd9bb7606a507cf4589b9d7dfa6200ffbe70ffdb95656155e3a4517f",
		"json-code":        "226a2a358b042bd14e5a6a1503309dc67e9cb630212f415ae9fe759eb782459e",
		"json-code-free":   "c0e306d4eaf8949c3e29e9a91e171b920ca03d45892d74abef345a9a666e6651",
	},
	"report-slices.json": {
		"markdown-summary": "18078227fe2c8ff73e419b038832bdcf8d5c4bf538bf36911518c3bde8941ee2",
		"html-summary":     "0cbbbd8872684dcb3f1714c266c8e120eb2f2b86e8c6458fe4c647027ab99b5a",
		"markdown-full":    "754402897bb42902ae5701d3cd72eefa6ffdc06178a2407abe88d7782a029131",
		"html-full":        "d48296e69021a97d66888965bdafcce2ffdd6e5dd7bc5dcdaf07691f9cac1afd",
		"json-code":        "2ce83014a6e347a2c653148b4a7bbc592509a5d13865d5b7c0e0beb9d8421d46",
		"json-code-free":   "f106bca7b9602154fd4d5268c43cff31a77a5668f5b692db3d08727f09f71845",
	},
	"report-pull-request.json": {
		"markdown-summary": "878fd9305fef6c9525de4bb92cd0a05e8524333b9da6a3da08bf80bbf5314f99",
		"html-summary":     "fa3b4b1c53574f4cefccebb019a8b91e53f42d9d04807eb80e1f6458ab15a868",
		"markdown-full":    "7e90066bcb3969e85aadce0973e727a611beb506373d43b53e8201b7b8d505de",
		"html-full":        "ba602476e5b075044c30f85d97ab68b64409bff6309d7362f8f700027a67dee2",
		"json-code":        "d8d19daac30d2fd6f736993e414ee3337a31a0318f3a4be4b434306bc205ec8f",
		"json-code-free":   "98221797423eba70575590769239af0d24dc08a038301932b35d6a2b0e6f1868",
	},
}

func builder29Example(t *testing.T, name string) Report {
	t.Helper()
	f, err := os.Open("testdata/builder29/" + name + ".gz")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	z, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := io.ReadAll(z)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	m["demo"] = false
	if raw, err = json.Marshal(m); err != nil {
		t.Fatal(err)
	}
	var r Report
	if err := json.Unmarshal(raw, &r); err != nil {
		t.Fatal(err)
	}
	return r
}

// A builder-29 revision still validates and opens byte for byte as that
// builder rendered it: the later builder changed only what a new report of
// the same inputs lists (A102), not how a stored revision is read.
func TestBuilder29RevisionsRenderAsBefore(t *testing.T) {
	sum := func(b []byte) string { s := sha256.Sum256(b); return hex.EncodeToString(s[:]) }
	for name, want := range builder29Outputs {
		r := builder29Example(t, name)
		if r.Builder.Version != "29" {
			t.Fatalf("%s is not a builder-29 revision", name)
		}
		if err := ValidateStored(r); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		digest := strings.Repeat("0", 64)
		got := map[string]string{}
		for _, detail := range []string{DetailSummary, DetailFull} {
			got["markdown-"+detail] = sum(RenderMarkdownAt(r, digest, Korean, detail))
			h, err := RenderHTMLAt(r, digest, Korean, detail)
			if err != nil {
				t.Fatal(err)
			}
			got["html-"+detail] = sum(h)
		}
		for include, key := range map[bool]string{true: "json-code", false: "json-code-free"} {
			b, err := MarshalStored(Project(r, include))
			if err != nil {
				t.Fatal(err)
			}
			got[key] = sum(b)
		}
		if len(want) != len(got) {
			t.Errorf("%s: %v", name, got)
		}
		for key, digest := range want {
			if got[key] != digest {
				t.Errorf("%s %s: the output changed (sha256 %s, was %s)", name, key, got[key], digest)
			}
		}
	}
}

package report

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"strings"
	"testing"
)

// testdata/builder28 holds the stored examples as builder 28 published them,
// before the builder stored the overview opening. earlierBuilderOutputs are
// the SHA-256 digests of what the renderers of that builder produced for
// them (Markdown and HTML at both detail levels, the JSON export with and
// without code). Opening such a revision must still produce those bytes.
var earlierBuilderOutputs = map[string]map[string]string{
	"report.json": {
		"markdown-summary": "66a04bab129a8afdfea604d4518b7f7b6261c23f6a52385a5bbc58093049363c",
		"html-summary":     "c443664197a67e0fefa94633428391af748966edc005e928dd359261ae8e4bc7",
		"markdown-full":    "d036417addbcfca3124278a48dd5c41d3fb4326dc80d08647bff66d1cdd00803",
		"html-full":        "dd787a0c06c41ea55c37cad07e063e0ce8d7bb5bf9d24a8fdf0957adeb18955d",
		"json-code":        "a4870f61288f3ea7fbb1eca085f5b6d7ecb86530d38d5fd06452d426474b81e0",
		"json-code-free":   "91a1b491e35ab14a5efa5b3fa16eaeee7f7d7db19f79e45d160383c55ffd4ba5",
	},
	"report-slices.json": {
		"markdown-summary": "18078227fe2c8ff73e419b038832bdcf8d5c4bf538bf36911518c3bde8941ee2",
		"html-summary":     "0cbbbd8872684dcb3f1714c266c8e120eb2f2b86e8c6458fe4c647027ab99b5a",
		"markdown-full":    "754402897bb42902ae5701d3cd72eefa6ffdc06178a2407abe88d7782a029131",
		"html-full":        "d48296e69021a97d66888965bdafcce2ffdd6e5dd7bc5dcdaf07691f9cac1afd",
		"json-code":        "0b964bd3d3e9e34af23e4c584b179ed4b2c1bc14c47b8c24bbb909559c8b7095",
		"json-code-free":   "65f2c788d31a9e9da31d8a80adcaba14e3774763d10d1756fa9b1876dd6a7d16",
	},
	"report-pull-request.json": {
		"markdown-summary": "05d0eaec50e564dd3b15e94404894b03cb4ed304f464aa3a0ffc875afa6ff62c",
		"html-summary":     "fd9f43689330c869d18958a9e86377186850f1d6001d3db46b58bc56986f4129",
		"markdown-full":    "0e4b84d67bfaf04d28c035ffc01dabe19a7b0f507020eed0c745bd790cea3206",
		"html-full":        "15853d5d7d934f722ffb885122bd9cf973181305b8aba9f10b1f4533ba064838",
		"json-code":        "03db809b104f4cbcd436c31de9052bf0ba1df9de1ad9f0fca002150b6cba3051",
		"json-code-free":   "e0e5cad2317ebe0d381d3a326a7b37da5bc79d5f59c44bf9eae3d2f80ffcb58e",
	},
}

// earlierBuilderExample reads a gzipped builder-28 example as a product
// report (demo: false), the way the stored-example tests read the current
// ones.
func earlierBuilderExample(t *testing.T, name string) Report {
	t.Helper()
	f, err := os.Open("testdata/builder28/" + name + ".gz")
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

// A revision an earlier builder published opens byte for byte as it did:
// the renderers decide its opening at render time, and nothing makes it look
// as if it had the stored model.
func TestEarlierBuilderRevisionsRenderAsBefore(t *testing.T) {
	sum := func(b []byte) string { s := sha256.Sum256(b); return hex.EncodeToString(s[:]) }
	for name, want := range earlierBuilderOutputs {
		r := earlierBuilderExample(t, name)
		if r.Builder.Version != "28" || r.Overview == nil || r.Overview.Opening != nil {
			t.Fatalf("%s is not a builder-28 revision without an opening", name)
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
			p := Project(r, include)
			b, err := MarshalStored(p)
			if err != nil {
				t.Fatal(err)
			}
			if bytes.Contains(b, []byte(`"opening"`)) {
				t.Fatalf("%s %s: the export claims an opening", name, key)
			}
			got[key] = sum(b)
		}
		for key, digest := range want {
			if got[key] != digest {
				t.Errorf("%s %s: the output changed (sha256 %s, was %s)", name, key, got[key], digest)
			}
		}
	}
}

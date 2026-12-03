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

// testdata/builder30 holds the stored examples as builder 30 published them,
// before the builder named the credential screen and the excerpt bundle's
// caps as the reason a cited range has no text and the renderers marked a
// supported finding without any visible cited text. builder30Outputs are the
// SHA-256 digests of what the renderers of that builder produced for them
// (Markdown and HTML at both detail levels, the JSON export with and without
// code).
var builder30Outputs = map[string]map[string]string{
	"report.json": {
		"markdown-summary": "66a04bab129a8afdfea604d4518b7f7b6261c23f6a52385a5bbc58093049363c",
		"html-summary":     "c443664197a67e0fefa94633428391af748966edc005e928dd359261ae8e4bc7",
		"markdown-full":    "1fc8b1b3a34b6b082901cdf4163591649be186dd3dd636901a096346db9f28d5",
		"html-full":        "5ad1d7f2cd9bb7606a507cf4589b9d7dfa6200ffbe70ffdb95656155e3a4517f",
		"json-code":        "b1573eee7adc13fea3c30ead71a05bff272d829b699a7aaeb545b50636129186",
		"json-code-free":   "edd04793781bc741fe99aad4b01a157a09fdbbe3651a7950c3419baf68f16590",
	},
	"report-slices.json": {
		"markdown-summary": "18078227fe2c8ff73e419b038832bdcf8d5c4bf538bf36911518c3bde8941ee2",
		"html-summary":     "0cbbbd8872684dcb3f1714c266c8e120eb2f2b86e8c6458fe4c647027ab99b5a",
		"markdown-full":    "754402897bb42902ae5701d3cd72eefa6ffdc06178a2407abe88d7782a029131",
		"html-full":        "d48296e69021a97d66888965bdafcce2ffdd6e5dd7bc5dcdaf07691f9cac1afd",
		"json-code":        "98a61ced6da1f2a6e2d00242ec037fd1eaabda58829b309ee9389c84c4ac97de",
		"json-code-free":   "bdf186f1cee7ef54c2574a9566a0b273d35d8731f103e2acaaa571ae69787548",
	},
	"report-pull-request.json": {
		"markdown-summary": "cf2d7d63a105df7c2c3bb93553f7aa63e4227e4e562d129ec1c95c98adec0836",
		"html-summary":     "41133fb3f5d62a293a35fe222ab1781e0b4e084850a63c7e5a9ab55f71fd2936",
		"markdown-full":    "282c71bf043a1cbf4ebfd64986261c11d03678a69205d794bacc3eed1db158a0",
		"html-full":        "0259f46a8407658146356f9a0ccb9ebf19408cff45785e55e6e9994ac24c526c",
		"json-code":        "5c69659f2399145bd582d05dc669327e9c2ab2dd94dcd29977e951b5849755eb",
		"json-code-free":   "d95d66b9afe56ef62b647f8e9003dd5c5df167d786539c8cda53a7aae5e285dd",
	},
}

func builder30Example(t *testing.T, name string) Report {
	t.Helper()
	f, err := os.Open("testdata/builder30/" + name + ".gz")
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

// TC-594: a builder-30 revision still validates and opens byte for byte as
// that builder rendered it: the later builder changed the reasons a new
// report of the same inputs states and a note its renderers add only to
// revisions of that builder (A106), not how a stored revision is read.
func TestBuilder30RevisionsRenderAsBefore(t *testing.T) {
	sum := func(b []byte) string { s := sha256.Sum256(b); return hex.EncodeToString(s[:]) }
	for name, want := range builder30Outputs {
		r := builder30Example(t, name)
		if r.Builder.Version != "30" {
			t.Fatalf("%s is not a builder-30 revision", name)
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

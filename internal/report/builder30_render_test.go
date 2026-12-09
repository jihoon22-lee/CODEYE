package report

import (
	"compress/gzip"
	"encoding/json"
	"io"
	"os"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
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
		"markdown-summary":           "fad1411b80eee3c618ac2816e415ffcbd45800ea2b3cd100e65839d16e9da32a",
		"html-summary":               "9201cb21b122639e0b16e2a0d6ae668d1e24f357eea34b51ec743b2bffd82331",
		"markdown-full":              "5e63beae0ed8cb89103f7b0510e0f0c01da3026e8fd50b1d18b83fbaa463d4a6",
		"html-full":                  "01f4fb7785bfcbf2268f9e6fddf0336d9f5cbb8f277b5b2f37bf8bb02a50c271",
		"json-code":                  "b1573eee7adc13fea3c30ead71a05bff272d829b699a7aaeb545b50636129186",
		"json-code-free":             "edd04793781bc741fe99aad4b01a157a09fdbbe3651a7950c3419baf68f16590",
		"markdown-summary-code-free": "96209f2ae25d39ff97b90258c66ea0b972783a8412d6e85c83aa06eb6683eb1e",
		"html-summary-code-free":     "534d2a3436cc898474917540347c39834333bbf622e330a145e0420b672f2b3b",
		"markdown-full-code-free":    "4b5efb8e40aaba0970f4008de119e341960eeb74b0149731064862fa8b280cea",
		"html-full-code-free":        "cdfa2516e33543a99aeea7bb8945c7a9228dfb3e403189968c9cb97d0cefd708",
	},
	"report-slices.json": {
		"markdown-summary":           "d2ec326dba498ce6c023afea209aa88385d3a315ba7ed2fc461c834bcfef52c8",
		"html-summary":               "8a8e603c5b2d2922bf2bac7007b40db7655d291f3f2661d6866ed3790d78ed82",
		"markdown-full":              "cc74537b556adb4f767bede35e9d5e32abfece3cef295afe90531b8988809161",
		"html-full":                  "7172aa3e9e5d18bbdd95eaf4d38e4f408198c9a76cb15a126ff840caa7ce5c88",
		"json-code":                  "98a61ced6da1f2a6e2d00242ec037fd1eaabda58829b309ee9389c84c4ac97de",
		"json-code-free":             "bdf186f1cee7ef54c2574a9566a0b273d35d8731f103e2acaaa571ae69787548",
		"markdown-summary-code-free": "8fce686e79da0fdd1e8020055ff9a8229273b67c23782a84272bac74969cbc41",
		"html-summary-code-free":     "f1fe098a641429a8413c62cc1f41707bb9cf77a514a067be1772ab3bae56ada7",
		"markdown-full-code-free":    "ce394daaf1e243d30bf38c19e786595694b08c4ea4a52ea850da1487f88e76c7",
		"html-full-code-free":        "8c7c37c271680ead8e383fbba623ffdbce8467b0f85af367d63779fb8293081e",
	},
	"report-pull-request.json": {
		"markdown-summary":           "cf2d7d63a105df7c2c3bb93553f7aa63e4227e4e562d129ec1c95c98adec0836",
		"html-summary":               "5a40bd62e9a5584108cd8e6ea0c9d819c5a047eced38be030463c0a54436d300",
		"markdown-full":              "4d23b95b079aa611efd8f0eb07f43fc0bafe23beaec0b5f8cab206a1305676cd",
		"html-full":                  "aab3e1996f84d0103a998cfee2c4a0a04a2acc641a68c9fc5782210b993016df",
		"json-code":                  "5c69659f2399145bd582d05dc669327e9c2ab2dd94dcd29977e951b5849755eb",
		"json-code-free":             "d95d66b9afe56ef62b647f8e9003dd5c5df167d786539c8cda53a7aae5e285dd",
		"markdown-summary-code-free": "a4d41d710391b9ef8b5299a8c675460e429a804ff2050be9cfa2eeb081f699a2",
		"html-summary-code-free":     "92564bb2927673d7748a133c9f0e20b5a05c03a16d25fb2461227f31bc9559ae",
		"markdown-full-code-free":    "fa30958feb23bb9409ca8fa347183004930c1cd97ec2055fb187bcf77f33f6dc",
		"html-full-code-free":        "ab49c992c586536f4f6ecee31d58d7af496303c53c117304d6c4ee9e2e490c0a",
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
	for name, want := range builder30Outputs {
		r := builder30Example(t, name)
		if r.Builder.Version != "30" {
			t.Fatalf("%s is not a builder-30 revision", name)
		}
		if err := ValidateStored(r); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		got, err := renderOutputs(r, record.Sensitive)
		if err != nil {
			t.Fatal(err)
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

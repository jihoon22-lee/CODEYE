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
		"html-summary":               "7f22b8bb04d4ddfa07fc850e865e21d70688feb395f44a0bf125e033c62cd968",
		"markdown-full":              "5e63beae0ed8cb89103f7b0510e0f0c01da3026e8fd50b1d18b83fbaa463d4a6",
		"html-full":                  "df2cbfcf58c22487a230a806bdf451b626f8d66034fa5d23ba6faee148404222",
		"json-code":                  "b1573eee7adc13fea3c30ead71a05bff272d829b699a7aaeb545b50636129186",
		"json-code-free":             "edd04793781bc741fe99aad4b01a157a09fdbbe3651a7950c3419baf68f16590",
		"markdown-summary-code-free": "96209f2ae25d39ff97b90258c66ea0b972783a8412d6e85c83aa06eb6683eb1e",
		"html-summary-code-free":     "b0fc20ba1e5af2c33d260494708d95e57c8806479d9b81ce5cf8b652e006cbe4",
		"markdown-full-code-free":    "4b5efb8e40aaba0970f4008de119e341960eeb74b0149731064862fa8b280cea",
		"html-full-code-free":        "80c34d8a2eccfb2850d3a8fd7c21ce1c6c4117807dc713787e756343e6e666fa",
	},
	"report-slices.json": {
		"markdown-summary":           "d2ec326dba498ce6c023afea209aa88385d3a315ba7ed2fc461c834bcfef52c8",
		"html-summary":               "fd085ba80f49ff0617f749773b30f304a5bd979697c9a5da421e3f534e164769",
		"markdown-full":              "cc74537b556adb4f767bede35e9d5e32abfece3cef295afe90531b8988809161",
		"html-full":                  "bc0336e8972078a4e68e7b9e2860dc63a0850007c5db5b6e474bd801446e60e1",
		"json-code":                  "98a61ced6da1f2a6e2d00242ec037fd1eaabda58829b309ee9389c84c4ac97de",
		"json-code-free":             "bdf186f1cee7ef54c2574a9566a0b273d35d8731f103e2acaaa571ae69787548",
		"markdown-summary-code-free": "8fce686e79da0fdd1e8020055ff9a8229273b67c23782a84272bac74969cbc41",
		"html-summary-code-free":     "08dd4e576e94b1da17d82d6de53b6e700942f3b31fbaecec08ab4dd643804cf1",
		"markdown-full-code-free":    "ce394daaf1e243d30bf38c19e786595694b08c4ea4a52ea850da1487f88e76c7",
		"html-full-code-free":        "6d339445b82b5e4b6e734a194f66494da5e91353cb23f5da6d792762749ce174",
	},
	"report-pull-request.json": {
		"markdown-summary":           "cf2d7d63a105df7c2c3bb93553f7aa63e4227e4e562d129ec1c95c98adec0836",
		"html-summary":               "41133fb3f5d62a293a35fe222ab1781e0b4e084850a63c7e5a9ab55f71fd2936",
		"markdown-full":              "4d23b95b079aa611efd8f0eb07f43fc0bafe23beaec0b5f8cab206a1305676cd",
		"html-full":                  "15157d266b98abdd0dd59bfc0fd2cc802da3a7cf3d0caaa81cf069fcebe8e2e6",
		"json-code":                  "5c69659f2399145bd582d05dc669327e9c2ab2dd94dcd29977e951b5849755eb",
		"json-code-free":             "d95d66b9afe56ef62b647f8e9003dd5c5df167d786539c8cda53a7aae5e285dd",
		"markdown-summary-code-free": "a4d41d710391b9ef8b5299a8c675460e429a804ff2050be9cfa2eeb081f699a2",
		"html-summary-code-free":     "97741430ed61e1af436f92bcf04fa9a11d18f07cc49f0c9a27779ea84ac3a31c",
		"markdown-full-code-free":    "fa30958feb23bb9409ca8fa347183004930c1cd97ec2055fb187bcf77f33f6dc",
		"html-full-code-free":        "f6a004e59d20beedecb7a138990e0a63b49ad578ee89a626c50b174b86da9f01",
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

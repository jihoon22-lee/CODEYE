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
		"html-summary":               "5f317a3a8cad00f76a59f3ed95480976a9fad0ace84739a9003130d13286c858",
		"markdown-full":              "5e63beae0ed8cb89103f7b0510e0f0c01da3026e8fd50b1d18b83fbaa463d4a6",
		"html-full":                  "5ecff3f1637551633f7bcdad22ec2c39ab3fc3f9c2f3b38843a3c7c08f6fa754",
		"json-code":                  "b1573eee7adc13fea3c30ead71a05bff272d829b699a7aaeb545b50636129186",
		"json-code-free":             "edd04793781bc741fe99aad4b01a157a09fdbbe3651a7950c3419baf68f16590",
		"markdown-summary-code-free": "96209f2ae25d39ff97b90258c66ea0b972783a8412d6e85c83aa06eb6683eb1e",
		"html-summary-code-free":     "28114edfed6d46f320b44ef82e6260db7acc735f74ce68c97c85e23adc3e696a",
		"markdown-full-code-free":    "4b5efb8e40aaba0970f4008de119e341960eeb74b0149731064862fa8b280cea",
		"html-full-code-free":        "7eb7806f290a82ae8fb6efee5807da2281d598e9e4e9b77f2ffd808acf54bd26",
	},
	"report-slices.json": {
		"markdown-summary":           "d2ec326dba498ce6c023afea209aa88385d3a315ba7ed2fc461c834bcfef52c8",
		"html-summary":               "489cfc127cf972f1e0f7d3e137e613faf65da3f258af2815554bfd2dee0825fd",
		"markdown-full":              "cc74537b556adb4f767bede35e9d5e32abfece3cef295afe90531b8988809161",
		"html-full":                  "50b1f35f30e18ecd50ee12cf3b7197e996ae082123a268776068e50cc33dde66",
		"json-code":                  "98a61ced6da1f2a6e2d00242ec037fd1eaabda58829b309ee9389c84c4ac97de",
		"json-code-free":             "bdf186f1cee7ef54c2574a9566a0b273d35d8731f103e2acaaa571ae69787548",
		"markdown-summary-code-free": "8fce686e79da0fdd1e8020055ff9a8229273b67c23782a84272bac74969cbc41",
		"html-summary-code-free":     "afb70c68841c49e01e1b806ebf8b0d82b98ad021d300eb90e5c3aa9622e6c4e2",
		"markdown-full-code-free":    "ce394daaf1e243d30bf38c19e786595694b08c4ea4a52ea850da1487f88e76c7",
		"html-full-code-free":        "bf493a92b85debf66482bcf42402260b9237af98159bce507f516f88fae00373",
	},
	"report-pull-request.json": {
		"markdown-summary":           "cf2d7d63a105df7c2c3bb93553f7aa63e4227e4e562d129ec1c95c98adec0836",
		"html-summary":               "5747c75f81eb80bf4e0d69a7815c3812e15ce2a0af7d1d6f8dce0f1cb3c16946",
		"markdown-full":              "4d23b95b079aa611efd8f0eb07f43fc0bafe23beaec0b5f8cab206a1305676cd",
		"html-full":                  "ed9dd276a1681d66bce217d76626cbf6c69725dc7ed9cf7b691b242b1ce77b1c",
		"json-code":                  "5c69659f2399145bd582d05dc669327e9c2ab2dd94dcd29977e951b5849755eb",
		"json-code-free":             "d95d66b9afe56ef62b647f8e9003dd5c5df167d786539c8cda53a7aae5e285dd",
		"markdown-summary-code-free": "a4d41d710391b9ef8b5299a8c675460e429a804ff2050be9cfa2eeb081f699a2",
		"html-summary-code-free":     "4499b4e7ce928cc95ddd67e7bf5723ebde66ba85090d19a1ab11293d5cedf16e",
		"markdown-full-code-free":    "fa30958feb23bb9409ca8fa347183004930c1cd97ec2055fb187bcf77f33f6dc",
		"html-full-code-free":        "124d31adc8152cc858af54e0881aeefb7f4b54730a24c73babce7e4015fd1cef",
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

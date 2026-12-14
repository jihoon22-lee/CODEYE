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
		"markdown-summary":           "b75f4c31ada8e05c0e517a2600c3a99bc26036957c3eafe1c754ec57ccd9518b",
		"html-summary":               "78d1820ef862318cbebe41fc8fb611dc114fd5ea83db4608de779ba41bfb4a4a",
		"markdown-full":              "3c93d7c92f2cad82b9e9bd7a36dce103760a19251b6926c82cab41d4e2665cc8",
		"html-full":                  "311ff8ef313ef6738531b79f31fb673088310cf792f94f6fe6533e221a463a5b",
		"json-code":                  "b1573eee7adc13fea3c30ead71a05bff272d829b699a7aaeb545b50636129186",
		"json-code-free":             "edd04793781bc741fe99aad4b01a157a09fdbbe3651a7950c3419baf68f16590",
		"markdown-summary-code-free": "6d43e57f6540aba76b9c0aba2f70f80574d827bb4be2160976b5dacd0f0fd1cd",
		"html-summary-code-free":     "09f464a6a0b20c2c20cb9e9b7b09856d5e7dc58d1e4d8aa5cbf6a76f7f42a500",
		"markdown-full-code-free":    "a993835d1a62a3d40d15892c85e14eed05119ed203295d81395130a181d78a17",
		"html-full-code-free":        "de734259119214ad58a981119a869dee13663f373d6169b813488bf2e99cab50",
	},
	"report-slices.json": {
		"markdown-summary":           "5de15eb313dac8bf81a4ae4b96f2e6cd14fe7eb3895373ceffa0abded51a7af9",
		"html-summary":               "0a50327e9637de2ba1e70e2b26b3217328848703b4152209c7c4583a84268cf2",
		"markdown-full":              "06aad2ce971e19fb41d4d900e7a459f849875dc8f4722d76114e54afdf415af4",
		"html-full":                  "9a7d11e055a7227ababa35f5f881736e13f79df376b502856287b9ae1d0d102e",
		"json-code":                  "98a61ced6da1f2a6e2d00242ec037fd1eaabda58829b309ee9389c84c4ac97de",
		"json-code-free":             "bdf186f1cee7ef54c2574a9566a0b273d35d8731f103e2acaaa571ae69787548",
		"markdown-summary-code-free": "9e158b2523e7f781450f2c99b2243419dbb0eb49f9e77e0882a60b2d2bc6eabf",
		"html-summary-code-free":     "1306caeb86bf5839e3d33ac675c6878d34a6646a4af4db3f260abd00e051d180",
		"markdown-full-code-free":    "e68b99e3f2a561ca8c0844694cb62fa04623fb864e7ea8306c3a88fd0450b3c2",
		"html-full-code-free":        "fe317d180007de1385f228e8e1ac66bc6a4c5d44bf52382a307dc8278ea61993",
	},
	"report-pull-request.json": {
		"markdown-summary":           "fb5bf4c28a9f1e90a176ad4a74c69ad13d65b74843650b70cae42c469bec6b7a",
		"html-summary":               "83098d7d3056e6ed3fe0748141e06f919314441fa88e43ecdb1046895be20d12",
		"markdown-full":              "eb54e1466281d963411fa93504a0219710147cf4b08310d88c555d827121ee98",
		"html-full":                  "30cc8d6e18c2c419809765ba2cc3736a6d20ec31e8e1a69bcde12a207a855baa",
		"json-code":                  "5c69659f2399145bd582d05dc669327e9c2ab2dd94dcd29977e951b5849755eb",
		"json-code-free":             "d95d66b9afe56ef62b647f8e9003dd5c5df167d786539c8cda53a7aae5e285dd",
		"markdown-summary-code-free": "84748ab2a908834140e14a8a1d1f5202ff45d3e8dee08922d73ac3769f39dc5f",
		"html-summary-code-free":     "3a2c4dc079f21ffe665299dc2251ab1ec6397bb92264daf01b3343327e9663e2",
		"markdown-full-code-free":    "fe156a504eeb3d076dd63ee308cf154925e6a1d6730d41317699e51f1b74b1c7",
		"html-full-code-free":        "b886af8bdae532b05581902d29878fa6111ba652bdf36dbe8c800c24d59601b1",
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

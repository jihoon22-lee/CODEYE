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
		"html-summary":               "ef88cdec135aaaef25803cccbaa4b8aa3e9399995a6c343363d8d9376f4f6536",
		"markdown-full":              "3c93d7c92f2cad82b9e9bd7a36dce103760a19251b6926c82cab41d4e2665cc8",
		"html-full":                  "4b6cb5a43760b9fc065754018c39c98e372efce54d231637ddeb89f5a8918ec7",
		"json-code":                  "b1573eee7adc13fea3c30ead71a05bff272d829b699a7aaeb545b50636129186",
		"json-code-free":             "edd04793781bc741fe99aad4b01a157a09fdbbe3651a7950c3419baf68f16590",
		"markdown-summary-code-free": "6d43e57f6540aba76b9c0aba2f70f80574d827bb4be2160976b5dacd0f0fd1cd",
		"html-summary-code-free":     "a5c8451cf0bf01912386d51c2617338eb37e7f7f65d460a930c720f0b2745d16",
		"markdown-full-code-free":    "a993835d1a62a3d40d15892c85e14eed05119ed203295d81395130a181d78a17",
		"html-full-code-free":        "c01780b12bd0187749ef4e08944fef331b203b3f119ef27059ee2a940f8ca658",
	},
	"report-slices.json": {
		"markdown-summary":           "5de15eb313dac8bf81a4ae4b96f2e6cd14fe7eb3895373ceffa0abded51a7af9",
		"html-summary":               "e7db4aaf3845acf2ef9e29d4d939f42d66a25f8bddc84ed8d7c6d6136238db13",
		"markdown-full":              "06aad2ce971e19fb41d4d900e7a459f849875dc8f4722d76114e54afdf415af4",
		"html-full":                  "d43eb28021e3763c7c8e15647ea854b0c70d2a6a506119ef0469f2d6efcafb91",
		"json-code":                  "98a61ced6da1f2a6e2d00242ec037fd1eaabda58829b309ee9389c84c4ac97de",
		"json-code-free":             "bdf186f1cee7ef54c2574a9566a0b273d35d8731f103e2acaaa571ae69787548",
		"markdown-summary-code-free": "9e158b2523e7f781450f2c99b2243419dbb0eb49f9e77e0882a60b2d2bc6eabf",
		"html-summary-code-free":     "dea507d71f570993b3dd30fb8bbec1fef85315b4164a4ea6f18d5ae430a1e522",
		"markdown-full-code-free":    "e68b99e3f2a561ca8c0844694cb62fa04623fb864e7ea8306c3a88fd0450b3c2",
		"html-full-code-free":        "1e2d9719c487e0ef7807f69ab749d66ca3c15d3ce96766031232b77e0f5476c1",
	},
	"report-pull-request.json": {
		"markdown-summary":           "fb5bf4c28a9f1e90a176ad4a74c69ad13d65b74843650b70cae42c469bec6b7a",
		"html-summary":               "eb5cd5d817ec948413eff271e118a630fde067fb21cd78453b9105238d3edc7f",
		"markdown-full":              "eb54e1466281d963411fa93504a0219710147cf4b08310d88c555d827121ee98",
		"html-full":                  "cdcc85158a94b93e0fdc9a167eb9acb88dd5ec44c25e15a5f5f4c5246cfce30c",
		"json-code":                  "5c69659f2399145bd582d05dc669327e9c2ab2dd94dcd29977e951b5849755eb",
		"json-code-free":             "d95d66b9afe56ef62b647f8e9003dd5c5df167d786539c8cda53a7aae5e285dd",
		"markdown-summary-code-free": "84748ab2a908834140e14a8a1d1f5202ff45d3e8dee08922d73ac3769f39dc5f",
		"html-summary-code-free":     "2678efc87833b5dafd1e5f2c22c5ed02e237ad37b6d6d6756fb72e516547ef9a",
		"markdown-full-code-free":    "fe156a504eeb3d076dd63ee308cf154925e6a1d6730d41317699e51f1b74b1c7",
		"html-full-code-free":        "c364af84bcd80dbfce201d89eb64f2ba5af1dd594666df23b732367e3767a871",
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

package report

import (
	"compress/gzip"
	"encoding/json"
	"io"
	"os"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
)

// testdata/builder29 holds the stored examples as builder 29 published them,
// before the builder listed the calls of a review record it set aside for
// its lineage. builder29Outputs are the SHA-256 digests of what the
// renderers of that builder produced for them (Markdown and HTML at both
// detail levels, the JSON export with and without code).
var builder29Outputs = map[string]map[string]string{
	"report.json": {
		"markdown-summary":           "b75f4c31ada8e05c0e517a2600c3a99bc26036957c3eafe1c754ec57ccd9518b",
		"html-summary":               "ef88cdec135aaaef25803cccbaa4b8aa3e9399995a6c343363d8d9376f4f6536",
		"markdown-full":              "3c93d7c92f2cad82b9e9bd7a36dce103760a19251b6926c82cab41d4e2665cc8",
		"html-full":                  "4b6cb5a43760b9fc065754018c39c98e372efce54d231637ddeb89f5a8918ec7",
		"json-code":                  "226a2a358b042bd14e5a6a1503309dc67e9cb630212f415ae9fe759eb782459e",
		"json-code-free":             "c0e306d4eaf8949c3e29e9a91e171b920ca03d45892d74abef345a9a666e6651",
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
		"json-code":                  "2ce83014a6e347a2c653148b4a7bbc592509a5d13865d5b7c0e0beb9d8421d46",
		"json-code-free":             "f106bca7b9602154fd4d5268c43cff31a77a5668f5b692db3d08727f09f71845",
		"markdown-summary-code-free": "9e158b2523e7f781450f2c99b2243419dbb0eb49f9e77e0882a60b2d2bc6eabf",
		"html-summary-code-free":     "dea507d71f570993b3dd30fb8bbec1fef85315b4164a4ea6f18d5ae430a1e522",
		"markdown-full-code-free":    "e68b99e3f2a561ca8c0844694cb62fa04623fb864e7ea8306c3a88fd0450b3c2",
		"html-full-code-free":        "1e2d9719c487e0ef7807f69ab749d66ca3c15d3ce96766031232b77e0f5476c1",
	},
	"report-pull-request.json": {
		"markdown-summary":           "e871a07102ffd6f039b1219de14d795ea6740724a5d7a3334b38485a99ed57b3",
		"html-summary":               "3ec7ee5e9a56107001cc8c6828eeed7c994919a46905d1e889a67a3bf4d1ba2b",
		"markdown-full":              "4d17d9d7a0e930774a394415f2293efa5e4662fde4d11702da5d9695fe189bdd",
		"html-full":                  "b5f8bb5d7f2e89d8f4ecfe00bbaa69ba571caa53a945e828dd7d0778ec73b925",
		"json-code":                  "d8d19daac30d2fd6f736993e414ee3337a31a0318f3a4be4b434306bc205ec8f",
		"json-code-free":             "98221797423eba70575590769239af0d24dc08a038301932b35d6a2b0e6f1868",
		"markdown-summary-code-free": "0e70a4778b98cbc561791b500aef410212ad1aafd45c41feeb8777c16bbe2230",
		"html-summary-code-free":     "71d67754d65f0a1ed640a7556588c8a9337aba2722a79c0358b4a46c1938e614",
		"markdown-full-code-free":    "d932cd89c5e2616d3bee4315cc6eb46b9d6903ec10b3ff5cef204493324a32c9",
		"html-full-code-free":        "79238628bd480d48e7489f49b2ab0e1329fd0c97e5a98078842db1f60efe8a30",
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
	for name, want := range builder29Outputs {
		r := builder29Example(t, name)
		if r.Builder.Version != "29" {
			t.Fatalf("%s is not a builder-29 revision", name)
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

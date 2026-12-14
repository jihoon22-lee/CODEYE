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
		"html-summary":               "78d1820ef862318cbebe41fc8fb611dc114fd5ea83db4608de779ba41bfb4a4a",
		"markdown-full":              "3c93d7c92f2cad82b9e9bd7a36dce103760a19251b6926c82cab41d4e2665cc8",
		"html-full":                  "311ff8ef313ef6738531b79f31fb673088310cf792f94f6fe6533e221a463a5b",
		"json-code":                  "226a2a358b042bd14e5a6a1503309dc67e9cb630212f415ae9fe759eb782459e",
		"json-code-free":             "c0e306d4eaf8949c3e29e9a91e171b920ca03d45892d74abef345a9a666e6651",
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
		"json-code":                  "2ce83014a6e347a2c653148b4a7bbc592509a5d13865d5b7c0e0beb9d8421d46",
		"json-code-free":             "f106bca7b9602154fd4d5268c43cff31a77a5668f5b692db3d08727f09f71845",
		"markdown-summary-code-free": "9e158b2523e7f781450f2c99b2243419dbb0eb49f9e77e0882a60b2d2bc6eabf",
		"html-summary-code-free":     "1306caeb86bf5839e3d33ac675c6878d34a6646a4af4db3f260abd00e051d180",
		"markdown-full-code-free":    "e68b99e3f2a561ca8c0844694cb62fa04623fb864e7ea8306c3a88fd0450b3c2",
		"html-full-code-free":        "fe317d180007de1385f228e8e1ac66bc6a4c5d44bf52382a307dc8278ea61993",
	},
	"report-pull-request.json": {
		"markdown-summary":           "e871a07102ffd6f039b1219de14d795ea6740724a5d7a3334b38485a99ed57b3",
		"html-summary":               "e717a8d46679ef7044a9a5d7b24e912658eef1413ef76581bfde92d94b5bcae3",
		"markdown-full":              "4d17d9d7a0e930774a394415f2293efa5e4662fde4d11702da5d9695fe189bdd",
		"html-full":                  "e4afbaa31c3eb0b46ee6d4511e3d46c518dcc07f9c94e34cbbf56430dcb5c816",
		"json-code":                  "d8d19daac30d2fd6f736993e414ee3337a31a0318f3a4be4b434306bc205ec8f",
		"json-code-free":             "98221797423eba70575590769239af0d24dc08a038301932b35d6a2b0e6f1868",
		"markdown-summary-code-free": "0e70a4778b98cbc561791b500aef410212ad1aafd45c41feeb8777c16bbe2230",
		"html-summary-code-free":     "8384c89aceb70fcb37d77b2d439d06dfa616b4ca0f41a133ee9e9e36c24fe3b0",
		"markdown-full-code-free":    "d932cd89c5e2616d3bee4315cc6eb46b9d6903ec10b3ff5cef204493324a32c9",
		"html-full-code-free":        "8f973dfe237f12ce1644400918754d888f3afd30b419d4622382ae5024faf900",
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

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
		"html-summary":               "77bef0e130af078c807598ed583af4de11b4199711e56a5ee0e87f3bbbdc6620",
		"markdown-full":              "3c93d7c92f2cad82b9e9bd7a36dce103760a19251b6926c82cab41d4e2665cc8",
		"html-full":                  "c2b8d344ec6d4d0e7413f46e5842b34cb317a32dcd234b0b058987c78616fee2",
		"json-code":                  "226a2a358b042bd14e5a6a1503309dc67e9cb630212f415ae9fe759eb782459e",
		"json-code-free":             "c0e306d4eaf8949c3e29e9a91e171b920ca03d45892d74abef345a9a666e6651",
		"markdown-summary-code-free": "6d43e57f6540aba76b9c0aba2f70f80574d827bb4be2160976b5dacd0f0fd1cd",
		"html-summary-code-free":     "c28dc9f8bf432394444d943e1d6c1eb8edb58e57a1631648a7d39e16f423083c",
		"markdown-full-code-free":    "a993835d1a62a3d40d15892c85e14eed05119ed203295d81395130a181d78a17",
		"html-full-code-free":        "31efdb2675c085dd770d14e48b9e7c4c480d5a306cbce93630a7db886f3afdc2",
	},
	"report-slices.json": {
		"markdown-summary":           "5de15eb313dac8bf81a4ae4b96f2e6cd14fe7eb3895373ceffa0abded51a7af9",
		"html-summary":               "2fbdcc77dab3275bf13e6867c024f5c33286d41bc5945cdc227064617b8990cb",
		"markdown-full":              "06aad2ce971e19fb41d4d900e7a459f849875dc8f4722d76114e54afdf415af4",
		"html-full":                  "e65b97e521b5a25b07925820f987a66fcff68750752c930284141a8788a54f33",
		"json-code":                  "2ce83014a6e347a2c653148b4a7bbc592509a5d13865d5b7c0e0beb9d8421d46",
		"json-code-free":             "f106bca7b9602154fd4d5268c43cff31a77a5668f5b692db3d08727f09f71845",
		"markdown-summary-code-free": "9e158b2523e7f781450f2c99b2243419dbb0eb49f9e77e0882a60b2d2bc6eabf",
		"html-summary-code-free":     "96ef144cfc994158186c4f250ee966bf8cf3596fe1cf5a564484554b87cd637b",
		"markdown-full-code-free":    "e68b99e3f2a561ca8c0844694cb62fa04623fb864e7ea8306c3a88fd0450b3c2",
		"html-full-code-free":        "c4a2469108f03a34ee0c407d54722b3a7d66249c64272373e9387771984e3115",
	},
	"report-pull-request.json": {
		"markdown-summary":           "e871a07102ffd6f039b1219de14d795ea6740724a5d7a3334b38485a99ed57b3",
		"html-summary":               "70946d7993df4da4eae51d8c133108c83382beccc4c7c0c6930726892360cc8b",
		"markdown-full":              "4d17d9d7a0e930774a394415f2293efa5e4662fde4d11702da5d9695fe189bdd",
		"html-full":                  "a09a3dbf2ec02ebfd32429753a82f43297cec54f2a497bb3939fdae74fabd89b",
		"json-code":                  "d8d19daac30d2fd6f736993e414ee3337a31a0318f3a4be4b434306bc205ec8f",
		"json-code-free":             "98221797423eba70575590769239af0d24dc08a038301932b35d6a2b0e6f1868",
		"markdown-summary-code-free": "0e70a4778b98cbc561791b500aef410212ad1aafd45c41feeb8777c16bbe2230",
		"html-summary-code-free":     "8d696540546c7f94c20fd2294e6fb606bc07efb06376fbd298bdf26d0008c8a9",
		"markdown-full-code-free":    "d932cd89c5e2616d3bee4315cc6eb46b9d6903ec10b3ff5cef204493324a32c9",
		"html-full-code-free":        "6f38f5a99dfba433e9e98ee3854797028427af96768fd42ffec4653e959df2ef",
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

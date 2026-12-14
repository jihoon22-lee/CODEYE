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
		"markdown-summary":           "d6ff0ae767da335da741d045f18c060be83c27fcab3f816e01bca46df0f6573f",
		"html-summary":               "b82e79fb39d35f79b9da4a2c21042927453927525f15b1e50cc12c01a599a0eb",
		"markdown-full":              "03bd787b88eaf0bf6480fc424bc0102c9e6deb75c195b848166302cb916dee7d",
		"html-full":                  "e9531bd9d134ded9042e34cd65868ab25f6fbb825fe3a22c7f1d7d04227e4d30",
		"json-code":                  "226a2a358b042bd14e5a6a1503309dc67e9cb630212f415ae9fe759eb782459e",
		"json-code-free":             "c0e306d4eaf8949c3e29e9a91e171b920ca03d45892d74abef345a9a666e6651",
		"markdown-summary-code-free": "44490582e5ec6551a98e3b6e033e766930196befe19a8b829ac8265c6be6be77",
		"html-summary-code-free":     "b2adca0c52afd9c201682ed250867d082a5db4c8a8ebb532a7cabe4b6a0d23cf",
		"markdown-full-code-free":    "65edb7334114b49da6afbbf00293f2422d13769169e087b543de6ef61c92b773",
		"html-full-code-free":        "f3545448524758464043ad27ffaf94dc0b23b64304c5c4ee234c17b9d8039e99",
	},
	"report-slices.json": {
		"markdown-summary":           "e7226d013d62e632638c04ae3ef9fc7147766f8c8b67dae33152c0fd34271a1f",
		"html-summary":               "5005a79cf75c0ec14c7d2e0551572d0470e6473d4299cb82623f53d13f0b5ee3",
		"markdown-full":              "912cb9431eeda0bc9153ec5caed1ce9de40aa5cb1a103a74cc2ac4c759903e20",
		"html-full":                  "ac219f73c280ecb14e1c49cc73a5e302a3ad7ca2ce71bcf8a5dee935acad7838",
		"json-code":                  "2ce83014a6e347a2c653148b4a7bbc592509a5d13865d5b7c0e0beb9d8421d46",
		"json-code-free":             "f106bca7b9602154fd4d5268c43cff31a77a5668f5b692db3d08727f09f71845",
		"markdown-summary-code-free": "f87ea6d7a353ace57ffd8ddc386f28e75015b818be1de10b17d2227b0ce196fc",
		"html-summary-code-free":     "6ff15cd0078ff5fea9d9d1f2970210e13ec4b597ccbe2d4f332dada1604cd674",
		"markdown-full-code-free":    "396fba3fda00414d9a2352ef8b1e73039e186b69ee2c829fdd92a74e00324466",
		"html-full-code-free":        "8978e24d9a90e4b6c6724992f5a00fa3bd05b838d2d9e072a7e7f5ef11c1c0d1",
	},
	"report-pull-request.json": {
		"markdown-summary":           "a6bcbf7bfbb0b0d376ed6745ed0cbb9cc0d6e39c4761959a00b363b539ff536c",
		"html-summary":               "56ddf1d8085b8864192ab8c79fb0ec3d9c13496435dfc632a881ba5b4cbd1d65",
		"markdown-full":              "1ff493e8172f8a0a9026b78abec23b1f6470cc83e7d876e9d2a3f161421de896",
		"html-full":                  "8799c0b2118e9ffeae96f47cefb59a6cf3aee18996bc81e6b6878dddbc3598ff",
		"json-code":                  "d8d19daac30d2fd6f736993e414ee3337a31a0318f3a4be4b434306bc205ec8f",
		"json-code-free":             "98221797423eba70575590769239af0d24dc08a038301932b35d6a2b0e6f1868",
		"markdown-summary-code-free": "c201c76657692f13a0a266f5bfec99c7edee9c2ae611ca349acabd2e1c6c4cf4",
		"html-summary-code-free":     "2c86b8d6bb7bb71dac41dac040388fe15e410950220cc636723a1de2c7c02b2f",
		"markdown-full-code-free":    "1ae637ef3e1cd39571e44358809d0f73f5f357e4e7adc6a1e45f218fb2c9ef2f",
		"html-full-code-free":        "bc264d8ce5c0fb25e94bc0a5c7595ece62e5be80fe4feddeb7d0fa5fb2bffa05",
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

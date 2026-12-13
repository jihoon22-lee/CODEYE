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
		"markdown-summary":           "fad1411b80eee3c618ac2816e415ffcbd45800ea2b3cd100e65839d16e9da32a",
		"html-summary":               "5f317a3a8cad00f76a59f3ed95480976a9fad0ace84739a9003130d13286c858",
		"markdown-full":              "5e63beae0ed8cb89103f7b0510e0f0c01da3026e8fd50b1d18b83fbaa463d4a6",
		"html-full":                  "5ecff3f1637551633f7bcdad22ec2c39ab3fc3f9c2f3b38843a3c7c08f6fa754",
		"json-code":                  "226a2a358b042bd14e5a6a1503309dc67e9cb630212f415ae9fe759eb782459e",
		"json-code-free":             "c0e306d4eaf8949c3e29e9a91e171b920ca03d45892d74abef345a9a666e6651",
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
		"json-code":                  "2ce83014a6e347a2c653148b4a7bbc592509a5d13865d5b7c0e0beb9d8421d46",
		"json-code-free":             "f106bca7b9602154fd4d5268c43cff31a77a5668f5b692db3d08727f09f71845",
		"markdown-summary-code-free": "8fce686e79da0fdd1e8020055ff9a8229273b67c23782a84272bac74969cbc41",
		"html-summary-code-free":     "afb70c68841c49e01e1b806ebf8b0d82b98ad021d300eb90e5c3aa9622e6c4e2",
		"markdown-full-code-free":    "ce394daaf1e243d30bf38c19e786595694b08c4ea4a52ea850da1487f88e76c7",
		"html-full-code-free":        "bf493a92b85debf66482bcf42402260b9237af98159bce507f516f88fae00373",
	},
	"report-pull-request.json": {
		"markdown-summary":           "878fd9305fef6c9525de4bb92cd0a05e8524333b9da6a3da08bf80bbf5314f99",
		"html-summary":               "cf27e39a8ab0d4d5533876ade561e93646f899ab1766b98cd49d5bc868df06ef",
		"markdown-full":              "fa2265f9f32ef1ef6242b3df9911ff08440eb5fe2c09cb5f429f4bdd009a5d12",
		"html-full":                  "ff76cada9e750639f84511d57a9c1b925695aa2a4325c2628fd9501d9d230d3d",
		"json-code":                  "d8d19daac30d2fd6f736993e414ee3337a31a0318f3a4be4b434306bc205ec8f",
		"json-code-free":             "98221797423eba70575590769239af0d24dc08a038301932b35d6a2b0e6f1868",
		"markdown-summary-code-free": "2f5b71383e81c7cafe75463cfcbc6934252994b202486c3d83ec4fb977229f53",
		"html-summary-code-free":     "cee862ed594b3bb3c6e9901590516d82b91bfafee7db75dddbaa6f490093e5a9",
		"markdown-full-code-free":    "f39fcbd6813d8898a901ff98e420f1c9e5c359af50c046e8f1246d656a1f4500",
		"html-full-code-free":        "8de26a547c922be02e88cec36cfdd3fbe159954645d8f546861e2b5c6d3e3acb",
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

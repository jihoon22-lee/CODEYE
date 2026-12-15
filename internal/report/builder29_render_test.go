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
		"markdown-summary":           "7d5638c6d9624ff29a02810cf5b5b8a6e6b43ac899085d9d644bea59a619db63",
		"html-summary":               "f6fb0082a1a4fc8c8e354b7f6dac27eddc0db23a68a4c15789f7932d189eb960",
		"markdown-full":              "8286fe58cc22c85e29d10a3e2f66cbe8def388772940b21bb803ac3a6ab262a2",
		"html-full":                  "d669c9e42e59e4be3bf680910ce9ae665c082b7b4ea376876ee8e534c2f9cfb3",
		"json-code":                  "2ce83014a6e347a2c653148b4a7bbc592509a5d13865d5b7c0e0beb9d8421d46",
		"json-code-free":             "f106bca7b9602154fd4d5268c43cff31a77a5668f5b692db3d08727f09f71845",
		"markdown-summary-code-free": "4ca3ef90204da5273e9b12218e92ed09fba6dfac361cd1afea07582012106e3e",
		"html-summary-code-free":     "10474735474eacb60f403dd86fcdcd9b24db0fbdbc3082c947b0a0313e674837",
		"markdown-full-code-free":    "6362828bd0093296ce2af39215c572bc26c0efa98c94670bd15bee3a5fd75ebf",
		"html-full-code-free":        "f6ddcfafb1ed834d9e23ea698c2b81a63b06ebbee6a511fff5aa9149d7103597",
	},
	"report-pull-request.json": {
		"markdown-summary":           "30f544126d59155e362f48f4940b17db2228be45df673347cf4e4355454b0637",
		"html-summary":               "8b4d7ea24387d7aa0b4ed8f4f947d12bcd2813eef64ee0bc418eea1573494038",
		"markdown-full":              "1b69e83bf9a4d187260f26c0f616f39578509cd61e7c330025669ec4c7348f8e",
		"html-full":                  "aefd514a616aa6e40ad3d67c88e427565ff2711bdb71f4d5a129e6e2b8a78f1a",
		"json-code":                  "d8d19daac30d2fd6f736993e414ee3337a31a0318f3a4be4b434306bc205ec8f",
		"json-code-free":             "98221797423eba70575590769239af0d24dc08a038301932b35d6a2b0e6f1868",
		"markdown-summary-code-free": "2a843f40d9fc2dfd17ce2e18bc753cb799a880fd8bcdcbd62851ee142ac60460",
		"html-summary-code-free":     "4b33c8d30bae080cf94092d928ed51018853fc22738e839cb19d8e2037a261f0",
		"markdown-full-code-free":    "6fffe33aaeef0e10660b8e5e0860672727160bdc07ad7bc4c9ba45226c416b44",
		"html-full-code-free":        "f7d9cb2161a92ebdc428628c4770128331ee547d19a3927a07a03fcf19b839a3",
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

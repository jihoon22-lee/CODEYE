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
		"markdown-summary":           "2db0c7a192c1d8125d5b2cab8af9c291b41bea1b24ff247546b45b279431063b",
		"html-summary":               "1751ae668994f5cd7058514a787dd66e5a9b462516b14b3cc2d6dc099caa8f2d",
		"markdown-full":              "6d253e55952c82d22e1c48f47f87796e942340c24857ec033e39ee7e12e6558d",
		"html-full":                  "2023101a8fff5c474b39899ff3a4d5e3dcc0ee454e992404128df1b2b045b208",
		"json-code":                  "226a2a358b042bd14e5a6a1503309dc67e9cb630212f415ae9fe759eb782459e",
		"json-code-free":             "c0e306d4eaf8949c3e29e9a91e171b920ca03d45892d74abef345a9a666e6651",
		"markdown-summary-code-free": "ea691f82517eacfca18d7512fd800497a08c4a20803f38984eec6d706a57f271",
		"html-summary-code-free":     "a7c0310ec48f4774408452f481ed2481ede15c4fd888ea968f2eae8884999034",
		"markdown-full-code-free":    "c917741cdde2a49f85a54b274c102d46027bec0c295e16f5eff6acba05f28a1e",
		"html-full-code-free":        "0f786422b708dedc7dd5eaddcbee9364f726c67f19e3e1197c450c4bbc1815ce",
	},
	"report-slices.json": {
		"markdown-summary":           "aba3373e7bdb1621d5dba8c58340702ee6cfad663612d1da2cb3cb7bef450d60",
		"html-summary":               "b288c083782bbbccda17b1932b03f012a0e377c70a2a6e9d496793ebe1d55284",
		"markdown-full":              "bebb33bf09be6583d94e008184a977c94803882306b36563ad64d4eacb419e0a",
		"html-full":                  "8d8dae0bf6401d6975ff69acad01d4d8c78200b76d4eb8552c5d82793021d515",
		"json-code":                  "2ce83014a6e347a2c653148b4a7bbc592509a5d13865d5b7c0e0beb9d8421d46",
		"json-code-free":             "f106bca7b9602154fd4d5268c43cff31a77a5668f5b692db3d08727f09f71845",
		"markdown-summary-code-free": "6d95434a61d72285e54020adb804b21720ff9447517a475ba53c8a590eeac5ad",
		"html-summary-code-free":     "6501e0626d4e015e0e10d17c77bfbdb23e83a1e8947b30463632ab1c470ef1c3",
		"markdown-full-code-free":    "3e812a224454172685db15848d922c26620c8abf3184cb8eef4a18d0b844b59e",
		"html-full-code-free":        "bce341d861682b81359f5b9d47bd764c55e87af7fde9663e7aede7ae9d926c7b",
	},
	"report-pull-request.json": {
		"markdown-summary":           "29e794efd587785b65b4289f5c8c18e4003ce550c2465ddc026936de90a3c797",
		"html-summary":               "e57a0287e6bc99883bff72d02c1a2677f419d2e64bc4f984fa25e7e3d5cf4aa0",
		"markdown-full":              "7e16a0befde941c57d275d0a873e8e043495375289309b586e5c3bdb0bf60175",
		"html-full":                  "f0da369b6e788941ad9a687c47f30244326cd462b710a8df06c3b4321dbfb1c6",
		"json-code":                  "d8d19daac30d2fd6f736993e414ee3337a31a0318f3a4be4b434306bc205ec8f",
		"json-code-free":             "98221797423eba70575590769239af0d24dc08a038301932b35d6a2b0e6f1868",
		"markdown-summary-code-free": "fa321b0321975bc95495f07c5a169580c37ed276a458aafecd2d388ce0efab40",
		"html-summary-code-free":     "00ca0850d58bb2667501348711a500c5d1eed4ac2d3e0501389cbd7d9ca2d135",
		"markdown-full-code-free":    "e125135b645877508231d6dfcde5e94627b0cfd73265c4d8dd4844f5f151c9f0",
		"html-full-code-free":        "710f089762d82fc6e40eeaeeb61a8ece09506545d95aa6842025e5326cc97e49",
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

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
		"markdown-summary":           "2db0c7a192c1d8125d5b2cab8af9c291b41bea1b24ff247546b45b279431063b",
		"html-summary":               "1751ae668994f5cd7058514a787dd66e5a9b462516b14b3cc2d6dc099caa8f2d",
		"markdown-full":              "6d253e55952c82d22e1c48f47f87796e942340c24857ec033e39ee7e12e6558d",
		"html-full":                  "2023101a8fff5c474b39899ff3a4d5e3dcc0ee454e992404128df1b2b045b208",
		"json-code":                  "b1573eee7adc13fea3c30ead71a05bff272d829b699a7aaeb545b50636129186",
		"json-code-free":             "edd04793781bc741fe99aad4b01a157a09fdbbe3651a7950c3419baf68f16590",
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
		"json-code":                  "98a61ced6da1f2a6e2d00242ec037fd1eaabda58829b309ee9389c84c4ac97de",
		"json-code-free":             "bdf186f1cee7ef54c2574a9566a0b273d35d8731f103e2acaaa571ae69787548",
		"markdown-summary-code-free": "6d95434a61d72285e54020adb804b21720ff9447517a475ba53c8a590eeac5ad",
		"html-summary-code-free":     "6501e0626d4e015e0e10d17c77bfbdb23e83a1e8947b30463632ab1c470ef1c3",
		"markdown-full-code-free":    "3e812a224454172685db15848d922c26620c8abf3184cb8eef4a18d0b844b59e",
		"html-full-code-free":        "bce341d861682b81359f5b9d47bd764c55e87af7fde9663e7aede7ae9d926c7b",
	},
	"report-pull-request.json": {
		"markdown-summary":           "7c6983337a27f88a70b6ebd257d1a5210914efc2c53b06f223532cf4884d8fa6",
		"html-summary":               "36c5c1b004ee60f25efab35c123778fbab4b8b89c6ea78eb5c879f80abad148e",
		"markdown-full":              "9b1a7dca6a1f8b56e447566963185b444b7e71909f8af3205454d49e27bf2284",
		"html-full":                  "50265e9e73aa59fd3f084f2ce904c45797d2b62db0dae80be297530eb8ffa995",
		"json-code":                  "5c69659f2399145bd582d05dc669327e9c2ab2dd94dcd29977e951b5849755eb",
		"json-code-free":             "d95d66b9afe56ef62b647f8e9003dd5c5df167d786539c8cda53a7aae5e285dd",
		"markdown-summary-code-free": "d26c94ef4617046c689b24de359e50f56c101077cc06aaa16888d3c01878cb8d",
		"html-summary-code-free":     "face25633873266abc68d84b3aaa4bb795ca74cd427c45e9d32dddef538d0203",
		"markdown-full-code-free":    "6775979536ad0d98c87e47e11adcdec570bc058c3a310e6ee9b34144f0a0b632",
		"html-full-code-free":        "798f260b6e899d09392d96322927e385ff6c43d04607b214ad439b9a2c6914ef",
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

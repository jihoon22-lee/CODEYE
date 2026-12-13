package report

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"os"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
)

// testdata/builder28 holds the stored examples as builder 28 published them,
// before the builder stored the overview opening. earlierBuilderOutputs are
// the SHA-256 digests of what the renderers of that builder produced for
// them (Markdown and HTML at both detail levels, the JSON export with and
// without code). Opening such a revision must still produce those bytes.
var earlierBuilderOutputs = map[string]map[string]string{
	"report.json": {
		"markdown-summary":           "2db0c7a192c1d8125d5b2cab8af9c291b41bea1b24ff247546b45b279431063b",
		"html-summary":               "1751ae668994f5cd7058514a787dd66e5a9b462516b14b3cc2d6dc099caa8f2d",
		"markdown-full":              "d0ac2b4f677f184e9baa8f8e37654c21bd4b6f4dc1a08f50bf739ba5ffa054d0",
		"html-full":                  "64324690636b115a80bb4b899a735256bfad5f36ff305057a028bde9b7dad4a0",
		"json-code":                  "a4870f61288f3ea7fbb1eca085f5b6d7ecb86530d38d5fd06452d426474b81e0",
		"json-code-free":             "91a1b491e35ab14a5efa5b3fa16eaeee7f7d7db19f79e45d160383c55ffd4ba5",
		"markdown-summary-code-free": "ea691f82517eacfca18d7512fd800497a08c4a20803f38984eec6d706a57f271",
		"html-summary-code-free":     "a7c0310ec48f4774408452f481ed2481ede15c4fd888ea968f2eae8884999034",
		"markdown-full-code-free":    "b456b47ed4dfec748bbb6002ae69f342d71b0a6c9f6630a2fb66cb9c81691252",
		"html-full-code-free":        "951c87975a2d4f31ac264bd3a4c438a95224bad0aa9bfe334d9e13dc362d8b14",
	},
	"report-slices.json": {
		"markdown-summary":           "aba3373e7bdb1621d5dba8c58340702ee6cfad663612d1da2cb3cb7bef450d60",
		"html-summary":               "b288c083782bbbccda17b1932b03f012a0e377c70a2a6e9d496793ebe1d55284",
		"markdown-full":              "bebb33bf09be6583d94e008184a977c94803882306b36563ad64d4eacb419e0a",
		"html-full":                  "8d8dae0bf6401d6975ff69acad01d4d8c78200b76d4eb8552c5d82793021d515",
		"json-code":                  "0b964bd3d3e9e34af23e4c584b179ed4b2c1bc14c47b8c24bbb909559c8b7095",
		"json-code-free":             "65f2c788d31a9e9da31d8a80adcaba14e3774763d10d1756fa9b1876dd6a7d16",
		"markdown-summary-code-free": "6d95434a61d72285e54020adb804b21720ff9447517a475ba53c8a590eeac5ad",
		"html-summary-code-free":     "6501e0626d4e015e0e10d17c77bfbdb23e83a1e8947b30463632ab1c470ef1c3",
		"markdown-full-code-free":    "3e812a224454172685db15848d922c26620c8abf3184cb8eef4a18d0b844b59e",
		"html-full-code-free":        "bce341d861682b81359f5b9d47bd764c55e87af7fde9663e7aede7ae9d926c7b",
	},
	"report-pull-request.json": {
		"markdown-summary":           "e52852655b11ec78c96672b3e4868c00c8433b9acfe2c16c74476f2f26e1613d",
		"html-summary":               "fe8a4f8192b92ff8e341ad92bca493b082058cc00926a352cddbedfe95f4d565",
		"markdown-full":              "f0db4f29f0ac2831a825ca0aaf5031c075c983f7354c01b06adfec05382f6d57",
		"html-full":                  "701582e12c73e412f88563373b7312b5505422a313b3ce38ceb82933fdf0b173",
		"json-code":                  "03db809b104f4cbcd436c31de9052bf0ba1df9de1ad9f0fca002150b6cba3051",
		"json-code-free":             "e0e5cad2317ebe0d381d3a326a7b37da5bc79d5f59c44bf9eae3d2f80ffcb58e",
		"markdown-summary-code-free": "9dda2f55a8f47d54052b6640afcc1505df4c5f0cfd30f8a77751362d482f4f53",
		"html-summary-code-free":     "237f9a796fdaca013af66eb669a287aa435617d8b2f14b3101502d92c20e8bc4",
		"markdown-full-code-free":    "b68862c415afe891810c761ab7521dc94dd1b1504778f5217cab9ca3ce85a9b3",
		"html-full-code-free":        "9554bfd119ec5496c30ffa2d70cb65abef6b32e8a3c79e153b277ce52d7f45b1",
	},
}

// earlierBuilderExample reads a gzipped builder-28 example as a product
// report (demo: false), the way the stored-example tests read the current
// ones.
func earlierBuilderExample(t *testing.T, name string) Report {
	t.Helper()
	f, err := os.Open("testdata/builder28/" + name + ".gz")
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

// A revision an earlier builder published opens byte for byte as it did:
// the renderers decide its opening at render time, and nothing makes it look
// as if it had the stored model.
func TestEarlierBuilderRevisionsRenderAsBefore(t *testing.T) {
	for name, want := range earlierBuilderOutputs {
		r := earlierBuilderExample(t, name)
		if r.Builder.Version != "28" || r.Overview == nil || r.Overview.Opening != nil {
			t.Fatalf("%s is not a builder-28 revision without an opening", name)
		}
		if err := ValidateStored(r); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		for _, include := range []bool{true, false} {
			b, err := MarshalStored(Project(r, include))
			if err != nil {
				t.Fatal(err)
			}
			if bytes.Contains(b, []byte(`"opening"`)) {
				t.Fatalf("%s include_code=%t: the export claims an opening", name, include)
			}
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

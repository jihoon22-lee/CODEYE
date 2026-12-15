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
		"markdown-summary":           "d6ff0ae767da335da741d045f18c060be83c27fcab3f816e01bca46df0f6573f",
		"html-summary":               "b82e79fb39d35f79b9da4a2c21042927453927525f15b1e50cc12c01a599a0eb",
		"markdown-full":              "79b64cf8343cd719a37b2b4373199b6ba76a5c4b88ca2ac3b9fe2c6d810262a5",
		"html-full":                  "5584f7fa64f933b2262112b88a06cc2c65fd52a288b10c48e64671b68594365c",
		"json-code":                  "a4870f61288f3ea7fbb1eca085f5b6d7ecb86530d38d5fd06452d426474b81e0",
		"json-code-free":             "91a1b491e35ab14a5efa5b3fa16eaeee7f7d7db19f79e45d160383c55ffd4ba5",
		"markdown-summary-code-free": "44490582e5ec6551a98e3b6e033e766930196befe19a8b829ac8265c6be6be77",
		"html-summary-code-free":     "b2adca0c52afd9c201682ed250867d082a5db4c8a8ebb532a7cabe4b6a0d23cf",
		"markdown-full-code-free":    "b7a7dcab78c4624f3fe64ab7faaa3d09432a029edf5c5704be68ce5a27495fe5",
		"html-full-code-free":        "4626e82e106cadcfbd4acc0786b2430837db515edc50c5de6cdc8599d6e064bd",
	},
	"report-slices.json": {
		"markdown-summary":           "7d5638c6d9624ff29a02810cf5b5b8a6e6b43ac899085d9d644bea59a619db63",
		"html-summary":               "f6fb0082a1a4fc8c8e354b7f6dac27eddc0db23a68a4c15789f7932d189eb960",
		"markdown-full":              "8286fe58cc22c85e29d10a3e2f66cbe8def388772940b21bb803ac3a6ab262a2",
		"html-full":                  "d669c9e42e59e4be3bf680910ce9ae665c082b7b4ea376876ee8e534c2f9cfb3",
		"json-code":                  "0b964bd3d3e9e34af23e4c584b179ed4b2c1bc14c47b8c24bbb909559c8b7095",
		"json-code-free":             "65f2c788d31a9e9da31d8a80adcaba14e3774763d10d1756fa9b1876dd6a7d16",
		"markdown-summary-code-free": "4ca3ef90204da5273e9b12218e92ed09fba6dfac361cd1afea07582012106e3e",
		"html-summary-code-free":     "10474735474eacb60f403dd86fcdcd9b24db0fbdbc3082c947b0a0313e674837",
		"markdown-full-code-free":    "6362828bd0093296ce2af39215c572bc26c0efa98c94670bd15bee3a5fd75ebf",
		"html-full-code-free":        "f6ddcfafb1ed834d9e23ea698c2b81a63b06ebbee6a511fff5aa9149d7103597",
	},
	"report-pull-request.json": {
		"markdown-summary":           "47c754d1951e8b701df00e6be1a071cab314c573784b3098ea8591b82427e485",
		"html-summary":               "3a309ddf4e8bcf9fba00836b10fcf3d5c05581ab3d0b8c9c0f121955e17d29fe",
		"markdown-full":              "b8a4c7b6341c58aeae5e4b6a072f40420fcc7700a1c7d1af3f428f519c935bf5",
		"html-full":                  "74a3868134c4b4725979273db03f32a62562e919f2f26aefaf79c5571aff2833",
		"json-code":                  "03db809b104f4cbcd436c31de9052bf0ba1df9de1ad9f0fca002150b6cba3051",
		"json-code-free":             "e0e5cad2317ebe0d381d3a326a7b37da5bc79d5f59c44bf9eae3d2f80ffcb58e",
		"markdown-summary-code-free": "e56dc1b52a13efdad07a6594d494b855ed596f6af107054b6b0310a02fe2a11d",
		"html-summary-code-free":     "b637184b4c64e59e7b24f16e9b40eac2d0593b35f3c79610499dfbe9579c2f90",
		"markdown-full-code-free":    "e416db7d8ca85688c5ef0d36a638a52ff2a516db18f7e316cbd4d07c83c9e71f",
		"html-full-code-free":        "638436a15e29f841ccf3c884d8db6ef36a7f0246af1dd315d62dc2fb2bc45052",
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

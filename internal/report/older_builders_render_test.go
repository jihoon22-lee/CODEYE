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
		"markdown-summary":           "b75f4c31ada8e05c0e517a2600c3a99bc26036957c3eafe1c754ec57ccd9518b",
		"html-summary":               "78d1820ef862318cbebe41fc8fb611dc114fd5ea83db4608de779ba41bfb4a4a",
		"markdown-full":              "49f46ea1465f20cb8ab12f8220d51a06f739f7f3785b289ba573deda0e8512f8",
		"html-full":                  "f8aa654bdac27043626e8fc3cce5bc7712a92d41691018590fa7469950126888",
		"json-code":                  "a4870f61288f3ea7fbb1eca085f5b6d7ecb86530d38d5fd06452d426474b81e0",
		"json-code-free":             "91a1b491e35ab14a5efa5b3fa16eaeee7f7d7db19f79e45d160383c55ffd4ba5",
		"markdown-summary-code-free": "6d43e57f6540aba76b9c0aba2f70f80574d827bb4be2160976b5dacd0f0fd1cd",
		"html-summary-code-free":     "09f464a6a0b20c2c20cb9e9b7b09856d5e7dc58d1e4d8aa5cbf6a76f7f42a500",
		"markdown-full-code-free":    "fdbf4efc4f487f3eaf797a330596024691508c0c98883c0310627885c397ee2b",
		"html-full-code-free":        "f5e6679bde0353161b6a36092727e0c30cec95871e9daaf23b73a7d6c12dd991",
	},
	"report-slices.json": {
		"markdown-summary":           "5de15eb313dac8bf81a4ae4b96f2e6cd14fe7eb3895373ceffa0abded51a7af9",
		"html-summary":               "0a50327e9637de2ba1e70e2b26b3217328848703b4152209c7c4583a84268cf2",
		"markdown-full":              "06aad2ce971e19fb41d4d900e7a459f849875dc8f4722d76114e54afdf415af4",
		"html-full":                  "9a7d11e055a7227ababa35f5f881736e13f79df376b502856287b9ae1d0d102e",
		"json-code":                  "0b964bd3d3e9e34af23e4c584b179ed4b2c1bc14c47b8c24bbb909559c8b7095",
		"json-code-free":             "65f2c788d31a9e9da31d8a80adcaba14e3774763d10d1756fa9b1876dd6a7d16",
		"markdown-summary-code-free": "9e158b2523e7f781450f2c99b2243419dbb0eb49f9e77e0882a60b2d2bc6eabf",
		"html-summary-code-free":     "1306caeb86bf5839e3d33ac675c6878d34a6646a4af4db3f260abd00e051d180",
		"markdown-full-code-free":    "e68b99e3f2a561ca8c0844694cb62fa04623fb864e7ea8306c3a88fd0450b3c2",
		"html-full-code-free":        "fe317d180007de1385f228e8e1ac66bc6a4c5d44bf52382a307dc8278ea61993",
	},
	"report-pull-request.json": {
		"markdown-summary":           "bd59cce7b1b11a03f4f198151c603a375c7064d04ae138db718d23c8743f88ad",
		"html-summary":               "609ebfd2de2ada4ee6c9eaf1f507138770c828f57d34ff5cf0d92e505862a8e1",
		"markdown-full":              "694df565c3d18f08c548299c80d902fbc7f625811abe77ee7681665a74a95c29",
		"html-full":                  "a963c2f34a667b58939f1dc5fda018b4869b94e656bee16cf7820fdbb0644cba",
		"json-code":                  "03db809b104f4cbcd436c31de9052bf0ba1df9de1ad9f0fca002150b6cba3051",
		"json-code-free":             "e0e5cad2317ebe0d381d3a326a7b37da5bc79d5f59c44bf9eae3d2f80ffcb58e",
		"markdown-summary-code-free": "82d128580c7c361f6efbf4f7aed9eb6a656481f66d29e8e5ec4f2373b7c187a4",
		"html-summary-code-free":     "30f9d50b44073557600e486bf987f7e955261f0b95822d6b3c41e83ca8e06f8e",
		"markdown-full-code-free":    "e81585ce3b1f598b2b4457890a0bfd2e36eedb04063561904c1d4595145f419b",
		"html-full-code-free":        "3d7616b76e15c8b59ca05e291680fa398674dc93e132b8a1e6f6517ebabaa875",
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

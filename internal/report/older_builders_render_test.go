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
		"html-summary":               "77bef0e130af078c807598ed583af4de11b4199711e56a5ee0e87f3bbbdc6620",
		"markdown-full":              "49f46ea1465f20cb8ab12f8220d51a06f739f7f3785b289ba573deda0e8512f8",
		"html-full":                  "8e964feb59c23a02c1d596d67c2cda80b40f34bbbc54c553142addfe45abe74e",
		"json-code":                  "a4870f61288f3ea7fbb1eca085f5b6d7ecb86530d38d5fd06452d426474b81e0",
		"json-code-free":             "91a1b491e35ab14a5efa5b3fa16eaeee7f7d7db19f79e45d160383c55ffd4ba5",
		"markdown-summary-code-free": "6d43e57f6540aba76b9c0aba2f70f80574d827bb4be2160976b5dacd0f0fd1cd",
		"html-summary-code-free":     "c28dc9f8bf432394444d943e1d6c1eb8edb58e57a1631648a7d39e16f423083c",
		"markdown-full-code-free":    "fdbf4efc4f487f3eaf797a330596024691508c0c98883c0310627885c397ee2b",
		"html-full-code-free":        "85bc1fcc34389fb0efc7b1433c6b14ff74c9abd68abecbfd4db33d044c20e506",
	},
	"report-slices.json": {
		"markdown-summary":           "5de15eb313dac8bf81a4ae4b96f2e6cd14fe7eb3895373ceffa0abded51a7af9",
		"html-summary":               "2fbdcc77dab3275bf13e6867c024f5c33286d41bc5945cdc227064617b8990cb",
		"markdown-full":              "06aad2ce971e19fb41d4d900e7a459f849875dc8f4722d76114e54afdf415af4",
		"html-full":                  "e65b97e521b5a25b07925820f987a66fcff68750752c930284141a8788a54f33",
		"json-code":                  "0b964bd3d3e9e34af23e4c584b179ed4b2c1bc14c47b8c24bbb909559c8b7095",
		"json-code-free":             "65f2c788d31a9e9da31d8a80adcaba14e3774763d10d1756fa9b1876dd6a7d16",
		"markdown-summary-code-free": "9e158b2523e7f781450f2c99b2243419dbb0eb49f9e77e0882a60b2d2bc6eabf",
		"html-summary-code-free":     "96ef144cfc994158186c4f250ee966bf8cf3596fe1cf5a564484554b87cd637b",
		"markdown-full-code-free":    "e68b99e3f2a561ca8c0844694cb62fa04623fb864e7ea8306c3a88fd0450b3c2",
		"html-full-code-free":        "c4a2469108f03a34ee0c407d54722b3a7d66249c64272373e9387771984e3115",
	},
	"report-pull-request.json": {
		"markdown-summary":           "bd59cce7b1b11a03f4f198151c603a375c7064d04ae138db718d23c8743f88ad",
		"html-summary":               "d1d159077f519d12bfa58a548f0f2cfd2e22d5ee2fedfdc6d9a4d634e406b997",
		"markdown-full":              "694df565c3d18f08c548299c80d902fbc7f625811abe77ee7681665a74a95c29",
		"html-full":                  "7b4b5241b420c2c542dc3f229f526c9b41fe5944ebaabd517e684fa9086dd65f",
		"json-code":                  "03db809b104f4cbcd436c31de9052bf0ba1df9de1ad9f0fca002150b6cba3051",
		"json-code-free":             "e0e5cad2317ebe0d381d3a326a7b37da5bc79d5f59c44bf9eae3d2f80ffcb58e",
		"markdown-summary-code-free": "82d128580c7c361f6efbf4f7aed9eb6a656481f66d29e8e5ec4f2373b7c187a4",
		"html-summary-code-free":     "1e29883f57c2be124e8daec600c102d9835f87d4304d281f925bad71b00c9d8f",
		"markdown-full-code-free":    "e81585ce3b1f598b2b4457890a0bfd2e36eedb04063561904c1d4595145f419b",
		"html-full-code-free":        "b1fd560652f5ab3ff6f4752f985a431224e753d3b5340eee3bdf55638fcc50bc",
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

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
		"html-summary":               "ef88cdec135aaaef25803cccbaa4b8aa3e9399995a6c343363d8d9376f4f6536",
		"markdown-full":              "49f46ea1465f20cb8ab12f8220d51a06f739f7f3785b289ba573deda0e8512f8",
		"html-full":                  "923804fbcbe220a0b96053a1c95a0a012216e4c21823c867ecd2f3af0545cfb8",
		"json-code":                  "a4870f61288f3ea7fbb1eca085f5b6d7ecb86530d38d5fd06452d426474b81e0",
		"json-code-free":             "91a1b491e35ab14a5efa5b3fa16eaeee7f7d7db19f79e45d160383c55ffd4ba5",
		"markdown-summary-code-free": "6d43e57f6540aba76b9c0aba2f70f80574d827bb4be2160976b5dacd0f0fd1cd",
		"html-summary-code-free":     "a5c8451cf0bf01912386d51c2617338eb37e7f7f65d460a930c720f0b2745d16",
		"markdown-full-code-free":    "fdbf4efc4f487f3eaf797a330596024691508c0c98883c0310627885c397ee2b",
		"html-full-code-free":        "34315867318a75cae573c353a66d4eeb9de85fb31508b7daa1af4f1687582bdb",
	},
	"report-slices.json": {
		"markdown-summary":           "5de15eb313dac8bf81a4ae4b96f2e6cd14fe7eb3895373ceffa0abded51a7af9",
		"html-summary":               "e7db4aaf3845acf2ef9e29d4d939f42d66a25f8bddc84ed8d7c6d6136238db13",
		"markdown-full":              "06aad2ce971e19fb41d4d900e7a459f849875dc8f4722d76114e54afdf415af4",
		"html-full":                  "d43eb28021e3763c7c8e15647ea854b0c70d2a6a506119ef0469f2d6efcafb91",
		"json-code":                  "0b964bd3d3e9e34af23e4c584b179ed4b2c1bc14c47b8c24bbb909559c8b7095",
		"json-code-free":             "65f2c788d31a9e9da31d8a80adcaba14e3774763d10d1756fa9b1876dd6a7d16",
		"markdown-summary-code-free": "9e158b2523e7f781450f2c99b2243419dbb0eb49f9e77e0882a60b2d2bc6eabf",
		"html-summary-code-free":     "dea507d71f570993b3dd30fb8bbec1fef85315b4164a4ea6f18d5ae430a1e522",
		"markdown-full-code-free":    "e68b99e3f2a561ca8c0844694cb62fa04623fb864e7ea8306c3a88fd0450b3c2",
		"html-full-code-free":        "1e2d9719c487e0ef7807f69ab749d66ca3c15d3ce96766031232b77e0f5476c1",
	},
	"report-pull-request.json": {
		"markdown-summary":           "bd59cce7b1b11a03f4f198151c603a375c7064d04ae138db718d23c8743f88ad",
		"html-summary":               "76169baf84e8f88a07ef7a7a4c097028d9493c8d719f9fa9eaab505733aeb996",
		"markdown-full":              "694df565c3d18f08c548299c80d902fbc7f625811abe77ee7681665a74a95c29",
		"html-full":                  "8ea2e08164b5fef757c2e3c05db242a6d1dec73ce9a84283bf73e4f056a2a1f7",
		"json-code":                  "03db809b104f4cbcd436c31de9052bf0ba1df9de1ad9f0fca002150b6cba3051",
		"json-code-free":             "e0e5cad2317ebe0d381d3a326a7b37da5bc79d5f59c44bf9eae3d2f80ffcb58e",
		"markdown-summary-code-free": "82d128580c7c361f6efbf4f7aed9eb6a656481f66d29e8e5ec4f2373b7c187a4",
		"html-summary-code-free":     "9f506e844c0535d2e84714c641799ecd2eb093962939586769e9def718ec3f34",
		"markdown-full-code-free":    "e81585ce3b1f598b2b4457890a0bfd2e36eedb04063561904c1d4595145f419b",
		"html-full-code-free":        "facfc83359e678531550e1ab2a1a885d17f98cb74a25e492f7a452fc61a31204",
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

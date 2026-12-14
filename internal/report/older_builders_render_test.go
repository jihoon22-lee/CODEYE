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
		"markdown-summary":           "e7226d013d62e632638c04ae3ef9fc7147766f8c8b67dae33152c0fd34271a1f",
		"html-summary":               "5005a79cf75c0ec14c7d2e0551572d0470e6473d4299cb82623f53d13f0b5ee3",
		"markdown-full":              "912cb9431eeda0bc9153ec5caed1ce9de40aa5cb1a103a74cc2ac4c759903e20",
		"html-full":                  "ac219f73c280ecb14e1c49cc73a5e302a3ad7ca2ce71bcf8a5dee935acad7838",
		"json-code":                  "0b964bd3d3e9e34af23e4c584b179ed4b2c1bc14c47b8c24bbb909559c8b7095",
		"json-code-free":             "65f2c788d31a9e9da31d8a80adcaba14e3774763d10d1756fa9b1876dd6a7d16",
		"markdown-summary-code-free": "f87ea6d7a353ace57ffd8ddc386f28e75015b818be1de10b17d2227b0ce196fc",
		"html-summary-code-free":     "6ff15cd0078ff5fea9d9d1f2970210e13ec4b597ccbe2d4f332dada1604cd674",
		"markdown-full-code-free":    "396fba3fda00414d9a2352ef8b1e73039e186b69ee2c829fdd92a74e00324466",
		"html-full-code-free":        "8978e24d9a90e4b6c6724992f5a00fa3bd05b838d2d9e072a7e7f5ef11c1c0d1",
	},
	"report-pull-request.json": {
		"markdown-summary":           "9151776a18a347aed5a10af3596bc9bd15f9c65b7614d5371770dd24fdb942fb",
		"html-summary":               "b602fa89d09dcdf6db57ed0d469f6ad5e7b4ddf33aab4fb2db2debf3696c2059",
		"markdown-full":              "46103b64537f6f794593eef0e1acfa711be995c95da2cf234af87103474ff1e8",
		"html-full":                  "b571ec2b2cc2778b4ced904a5cd303ba2decae07e6d00d01cb02cbee9b9ece5a",
		"json-code":                  "03db809b104f4cbcd436c31de9052bf0ba1df9de1ad9f0fca002150b6cba3051",
		"json-code-free":             "e0e5cad2317ebe0d381d3a326a7b37da5bc79d5f59c44bf9eae3d2f80ffcb58e",
		"markdown-summary-code-free": "1e17dd1adba47436832749853d743a4b496b04d3946142cd703cf124022a6adb",
		"html-summary-code-free":     "c4c8e05c55d6683e55ef5c4c48814d7cf14f46d9349674fac97859ce3dcc8cd6",
		"markdown-full-code-free":    "36ab960a2013b60c7756c046f32c13d0614860f4667c9a59cfbcdfb670c4aa6f",
		"html-full-code-free":        "c6936dbebe3e9d6aba7b7823c65d51a1ccc78834b4c4625333e8cda7fed00475",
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

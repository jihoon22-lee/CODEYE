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
		"markdown-summary":           "d6ff0ae767da335da741d045f18c060be83c27fcab3f816e01bca46df0f6573f",
		"html-summary":               "b82e79fb39d35f79b9da4a2c21042927453927525f15b1e50cc12c01a599a0eb",
		"markdown-full":              "03bd787b88eaf0bf6480fc424bc0102c9e6deb75c195b848166302cb916dee7d",
		"html-full":                  "e9531bd9d134ded9042e34cd65868ab25f6fbb825fe3a22c7f1d7d04227e4d30",
		"json-code":                  "b1573eee7adc13fea3c30ead71a05bff272d829b699a7aaeb545b50636129186",
		"json-code-free":             "edd04793781bc741fe99aad4b01a157a09fdbbe3651a7950c3419baf68f16590",
		"markdown-summary-code-free": "44490582e5ec6551a98e3b6e033e766930196befe19a8b829ac8265c6be6be77",
		"html-summary-code-free":     "b2adca0c52afd9c201682ed250867d082a5db4c8a8ebb532a7cabe4b6a0d23cf",
		"markdown-full-code-free":    "65edb7334114b49da6afbbf00293f2422d13769169e087b543de6ef61c92b773",
		"html-full-code-free":        "f3545448524758464043ad27ffaf94dc0b23b64304c5c4ee234c17b9d8039e99",
	},
	"report-slices.json": {
		"markdown-summary":           "e7226d013d62e632638c04ae3ef9fc7147766f8c8b67dae33152c0fd34271a1f",
		"html-summary":               "5005a79cf75c0ec14c7d2e0551572d0470e6473d4299cb82623f53d13f0b5ee3",
		"markdown-full":              "912cb9431eeda0bc9153ec5caed1ce9de40aa5cb1a103a74cc2ac4c759903e20",
		"html-full":                  "ac219f73c280ecb14e1c49cc73a5e302a3ad7ca2ce71bcf8a5dee935acad7838",
		"json-code":                  "98a61ced6da1f2a6e2d00242ec037fd1eaabda58829b309ee9389c84c4ac97de",
		"json-code-free":             "bdf186f1cee7ef54c2574a9566a0b273d35d8731f103e2acaaa571ae69787548",
		"markdown-summary-code-free": "f87ea6d7a353ace57ffd8ddc386f28e75015b818be1de10b17d2227b0ce196fc",
		"html-summary-code-free":     "6ff15cd0078ff5fea9d9d1f2970210e13ec4b597ccbe2d4f332dada1604cd674",
		"markdown-full-code-free":    "396fba3fda00414d9a2352ef8b1e73039e186b69ee2c829fdd92a74e00324466",
		"html-full-code-free":        "8978e24d9a90e4b6c6724992f5a00fa3bd05b838d2d9e072a7e7f5ef11c1c0d1",
	},
	"report-pull-request.json": {
		"markdown-summary":           "9490b201aa42e522c46401e4a79c6f4ba703de7c93895249cee296fd5a14480c",
		"html-summary":               "c1fc48b3d522167ef53e2f85eb616993fef51fc79632b692e8848380467d2733",
		"markdown-full":              "ed3b22952e5071f72fec5573297e5ceebdd60287ed9b05f3773b1481a95f8555",
		"html-full":                  "52764180927d2c878b02b6379c7c093464d6044a4db2e6002f032eab45139a25",
		"json-code":                  "5c69659f2399145bd582d05dc669327e9c2ab2dd94dcd29977e951b5849755eb",
		"json-code-free":             "d95d66b9afe56ef62b647f8e9003dd5c5df167d786539c8cda53a7aae5e285dd",
		"markdown-summary-code-free": "48abb235dbcbaebcce8080db1cac7a8a9f00632c1cec41e6a2ec834caacb3fac",
		"html-summary-code-free":     "bd4e1cb1b772805ae9fea29aeb479bc4e0f00090a27f376bce51c290e033283e",
		"markdown-full-code-free":    "e081884d061a7a45ee4b9b333a450faa1b23f31c7987d60800ffe03f753433ec",
		"html-full-code-free":        "776512ceb7d50baa79b6f6ddb0095416183d533b59321e15c886508fc527b268",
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

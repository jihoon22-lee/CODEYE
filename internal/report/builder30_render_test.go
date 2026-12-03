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
		"markdown-summary":           "66a04bab129a8afdfea604d4518b7f7b6261c23f6a52385a5bbc58093049363c",
		"html-summary":               "c443664197a67e0fefa94633428391af748966edc005e928dd359261ae8e4bc7",
		"markdown-full":              "1fc8b1b3a34b6b082901cdf4163591649be186dd3dd636901a096346db9f28d5",
		"html-full":                  "5ad1d7f2cd9bb7606a507cf4589b9d7dfa6200ffbe70ffdb95656155e3a4517f",
		"json-code":                  "b1573eee7adc13fea3c30ead71a05bff272d829b699a7aaeb545b50636129186",
		"json-code-free":             "edd04793781bc741fe99aad4b01a157a09fdbbe3651a7950c3419baf68f16590",
		"markdown-summary-code-free": "c045c80e4a0df4eaee9e15b377988f07155c3420fae4853bdb9421414af445e9",
		"html-summary-code-free":     "7e01dd9a17393760b4620c0a99ef26d8ba41277e7c0feecdeec18d837470392e",
		"markdown-full-code-free":    "46884767bbd7ec70875e85f464087b20264c4fbc445376fce0f62da425d12d15",
		"html-full-code-free":        "4d6abd4d425e641806d7555457188dd3df6ddbf49f33369aef10cf7727de10f2",
	},
	"report-slices.json": {
		"markdown-summary":           "18078227fe2c8ff73e419b038832bdcf8d5c4bf538bf36911518c3bde8941ee2",
		"html-summary":               "0cbbbd8872684dcb3f1714c266c8e120eb2f2b86e8c6458fe4c647027ab99b5a",
		"markdown-full":              "754402897bb42902ae5701d3cd72eefa6ffdc06178a2407abe88d7782a029131",
		"html-full":                  "d48296e69021a97d66888965bdafcce2ffdd6e5dd7bc5dcdaf07691f9cac1afd",
		"json-code":                  "98a61ced6da1f2a6e2d00242ec037fd1eaabda58829b309ee9389c84c4ac97de",
		"json-code-free":             "bdf186f1cee7ef54c2574a9566a0b273d35d8731f103e2acaaa571ae69787548",
		"markdown-summary-code-free": "62cb92fb91f3928fe531a9cf3574dd8ed7a9f349fa9083c74b86451f737f192d",
		"html-summary-code-free":     "fc93a9aa38125f7de85ce0ceaf4506d223f9c881a05c86bd3ca13fa05ae9fd0a",
		"markdown-full-code-free":    "9adaae0acbc2af164906b29a8a3ace199416db3ce6aaafbf9248b4f266d89327",
		"html-full-code-free":        "2c9de75b6c8e507ac8dd2e2979114a5b61288b557de8cf0eade622af7b725d97",
	},
	"report-pull-request.json": {
		"markdown-summary":           "cf2d7d63a105df7c2c3bb93553f7aa63e4227e4e562d129ec1c95c98adec0836",
		"html-summary":               "41133fb3f5d62a293a35fe222ab1781e0b4e084850a63c7e5a9ab55f71fd2936",
		"markdown-full":              "282c71bf043a1cbf4ebfd64986261c11d03678a69205d794bacc3eed1db158a0",
		"html-full":                  "0259f46a8407658146356f9a0ccb9ebf19408cff45785e55e6e9994ac24c526c",
		"json-code":                  "5c69659f2399145bd582d05dc669327e9c2ab2dd94dcd29977e951b5849755eb",
		"json-code-free":             "d95d66b9afe56ef62b647f8e9003dd5c5df167d786539c8cda53a7aae5e285dd",
		"markdown-summary-code-free": "a4d41d710391b9ef8b5299a8c675460e429a804ff2050be9cfa2eeb081f699a2",
		"html-summary-code-free":     "97741430ed61e1af436f92bcf04fa9a11d18f07cc49f0c9a27779ea84ac3a31c",
		"markdown-full-code-free":    "76fed461f22458cc6da7b3b7dcf317b0b0684afa01858d665ac9631e9f9840b9",
		"html-full-code-free":        "c0a6e7b83de6ad415a764b082f2fd67f5959aa729e2743544f8c631aa9fe951d",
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

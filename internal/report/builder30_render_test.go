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
		"markdown-summary":           "7d5638c6d9624ff29a02810cf5b5b8a6e6b43ac899085d9d644bea59a619db63",
		"html-summary":               "f6fb0082a1a4fc8c8e354b7f6dac27eddc0db23a68a4c15789f7932d189eb960",
		"markdown-full":              "8286fe58cc22c85e29d10a3e2f66cbe8def388772940b21bb803ac3a6ab262a2",
		"html-full":                  "d669c9e42e59e4be3bf680910ce9ae665c082b7b4ea376876ee8e534c2f9cfb3",
		"json-code":                  "98a61ced6da1f2a6e2d00242ec037fd1eaabda58829b309ee9389c84c4ac97de",
		"json-code-free":             "bdf186f1cee7ef54c2574a9566a0b273d35d8731f103e2acaaa571ae69787548",
		"markdown-summary-code-free": "4ca3ef90204da5273e9b12218e92ed09fba6dfac361cd1afea07582012106e3e",
		"html-summary-code-free":     "10474735474eacb60f403dd86fcdcd9b24db0fbdbc3082c947b0a0313e674837",
		"markdown-full-code-free":    "6362828bd0093296ce2af39215c572bc26c0efa98c94670bd15bee3a5fd75ebf",
		"html-full-code-free":        "f6ddcfafb1ed834d9e23ea698c2b81a63b06ebbee6a511fff5aa9149d7103597",
	},
	"report-pull-request.json": {
		"markdown-summary":           "cfc9f5be50cbc708d479b4fac9f8a74ba2aad270474cf82296f779ea0deb78df",
		"html-summary":               "f27daf588d0f7141cf6aea7d3b78aa983844e9da0fe3ec6c3809b71fb39efdad",
		"markdown-full":              "cf4e9601cd4bc6bf06fc1bbb1b7950d21120c12d0b2ba40b9d4329df692bdaa6",
		"html-full":                  "742f98fa9b28b04dff4923545e6811dc965419e75d462ec7dfea0dbcb776c271",
		"json-code":                  "5c69659f2399145bd582d05dc669327e9c2ab2dd94dcd29977e951b5849755eb",
		"json-code-free":             "d95d66b9afe56ef62b647f8e9003dd5c5df167d786539c8cda53a7aae5e285dd",
		"markdown-summary-code-free": "df830ede011de3eef06f24660d2023c636e7cdaf76dd7a8a5849133fb791cd48",
		"html-summary-code-free":     "0c57d24b5f86fb3df3d74418d7cdc1451fa9bc32f67b500dee226bd52cdb615e",
		"markdown-full-code-free":    "5263f298a7834abba0614295f508d9c16d23848513789734e4abfe8e98478fbb",
		"html-full-code-free":        "823b55185cd0be0990f30a80a1b134c0a8f7693f90c3b23e26d068e113d1bebe",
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

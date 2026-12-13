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
		"markdown-summary":           "fad1411b80eee3c618ac2816e415ffcbd45800ea2b3cd100e65839d16e9da32a",
		"html-summary":               "5f317a3a8cad00f76a59f3ed95480976a9fad0ace84739a9003130d13286c858",
		"markdown-full":              "1dd28cf6fa597cc682179b78ffab8a9de3f41a0ec2229a4abb1d6184de14615a",
		"html-full":                  "78218542a78480da64136511f2335b6b9fad3608ea8904b642302fb408b91902",
		"json-code":                  "a4870f61288f3ea7fbb1eca085f5b6d7ecb86530d38d5fd06452d426474b81e0",
		"json-code-free":             "91a1b491e35ab14a5efa5b3fa16eaeee7f7d7db19f79e45d160383c55ffd4ba5",
		"markdown-summary-code-free": "96209f2ae25d39ff97b90258c66ea0b972783a8412d6e85c83aa06eb6683eb1e",
		"html-summary-code-free":     "28114edfed6d46f320b44ef82e6260db7acc735f74ce68c97c85e23adc3e696a",
		"markdown-full-code-free":    "38adc10dced30e91049904fc0885876ded697a707c00444d3b4e6e9363f78750",
		"html-full-code-free":        "016ef9c92e0b4d682e14dfa8f4fe63e7ba31456808e8da9b44455ef385b6c18d",
	},
	"report-slices.json": {
		"markdown-summary":           "d2ec326dba498ce6c023afea209aa88385d3a315ba7ed2fc461c834bcfef52c8",
		"html-summary":               "489cfc127cf972f1e0f7d3e137e613faf65da3f258af2815554bfd2dee0825fd",
		"markdown-full":              "cc74537b556adb4f767bede35e9d5e32abfece3cef295afe90531b8988809161",
		"html-full":                  "50b1f35f30e18ecd50ee12cf3b7197e996ae082123a268776068e50cc33dde66",
		"json-code":                  "0b964bd3d3e9e34af23e4c584b179ed4b2c1bc14c47b8c24bbb909559c8b7095",
		"json-code-free":             "65f2c788d31a9e9da31d8a80adcaba14e3774763d10d1756fa9b1876dd6a7d16",
		"markdown-summary-code-free": "8fce686e79da0fdd1e8020055ff9a8229273b67c23782a84272bac74969cbc41",
		"html-summary-code-free":     "afb70c68841c49e01e1b806ebf8b0d82b98ad021d300eb90e5c3aa9622e6c4e2",
		"markdown-full-code-free":    "ce394daaf1e243d30bf38c19e786595694b08c4ea4a52ea850da1487f88e76c7",
		"html-full-code-free":        "bf493a92b85debf66482bcf42402260b9237af98159bce507f516f88fae00373",
	},
	"report-pull-request.json": {
		"markdown-summary":           "05d0eaec50e564dd3b15e94404894b03cb4ed304f464aa3a0ffc875afa6ff62c",
		"html-summary":               "f0f7005156081b454197934e2bb0e09e18fb6c05a7d53f207c2d0ad6cad835f5",
		"markdown-full":              "c479426f4d3be0532ffbb55bdb4e2e7545e6b55b69a7b37b84f2f211818b3b7c",
		"html-full":                  "12a83c62edcbf657f398e196290eb5023c07c1a2eb8fa1cf147a492c50bdc266",
		"json-code":                  "03db809b104f4cbcd436c31de9052bf0ba1df9de1ad9f0fca002150b6cba3051",
		"json-code-free":             "e0e5cad2317ebe0d381d3a326a7b37da5bc79d5f59c44bf9eae3d2f80ffcb58e",
		"markdown-summary-code-free": "a24d22a20087f14fad81c68db1a84cc1aebcc48e1fd5377bf9e5610dc8cef3d9",
		"html-summary-code-free":     "790a643574851390b505a06f9da238494efad6b7d71c132d0e9b8305d9c94fdf",
		"markdown-full-code-free":    "c5289e4db77cc787c104969d74365a1dedf19bfb27c45a1ff28c4281f976e88a",
		"html-full-code-free":        "b731d7e4f4f9b85ee8d7e86246bea184e4c3ebbca6d4416b9e92abc990104099",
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

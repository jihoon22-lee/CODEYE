package report

import (
	"compress/gzip"
	"encoding/json"
	"io"
	"os"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
)

// testdata/builder29 holds the stored examples as builder 29 published them,
// before the builder listed the calls of a review record it set aside for
// its lineage. builder29Outputs are the SHA-256 digests of what the
// renderers of that builder produced for them (Markdown and HTML at both
// detail levels, the JSON export with and without code).
var builder29Outputs = map[string]map[string]string{
	"report.json": {
		"markdown-summary":           "fad1411b80eee3c618ac2816e415ffcbd45800ea2b3cd100e65839d16e9da32a",
		"html-summary":               "7f22b8bb04d4ddfa07fc850e865e21d70688feb395f44a0bf125e033c62cd968",
		"markdown-full":              "5e63beae0ed8cb89103f7b0510e0f0c01da3026e8fd50b1d18b83fbaa463d4a6",
		"html-full":                  "df2cbfcf58c22487a230a806bdf451b626f8d66034fa5d23ba6faee148404222",
		"json-code":                  "226a2a358b042bd14e5a6a1503309dc67e9cb630212f415ae9fe759eb782459e",
		"json-code-free":             "c0e306d4eaf8949c3e29e9a91e171b920ca03d45892d74abef345a9a666e6651",
		"markdown-summary-code-free": "96209f2ae25d39ff97b90258c66ea0b972783a8412d6e85c83aa06eb6683eb1e",
		"html-summary-code-free":     "b0fc20ba1e5af2c33d260494708d95e57c8806479d9b81ce5cf8b652e006cbe4",
		"markdown-full-code-free":    "4b5efb8e40aaba0970f4008de119e341960eeb74b0149731064862fa8b280cea",
		"html-full-code-free":        "80c34d8a2eccfb2850d3a8fd7c21ce1c6c4117807dc713787e756343e6e666fa",
	},
	"report-slices.json": {
		"markdown-summary":           "d2ec326dba498ce6c023afea209aa88385d3a315ba7ed2fc461c834bcfef52c8",
		"html-summary":               "fd085ba80f49ff0617f749773b30f304a5bd979697c9a5da421e3f534e164769",
		"markdown-full":              "cc74537b556adb4f767bede35e9d5e32abfece3cef295afe90531b8988809161",
		"html-full":                  "bc0336e8972078a4e68e7b9e2860dc63a0850007c5db5b6e474bd801446e60e1",
		"json-code":                  "2ce83014a6e347a2c653148b4a7bbc592509a5d13865d5b7c0e0beb9d8421d46",
		"json-code-free":             "f106bca7b9602154fd4d5268c43cff31a77a5668f5b692db3d08727f09f71845",
		"markdown-summary-code-free": "8fce686e79da0fdd1e8020055ff9a8229273b67c23782a84272bac74969cbc41",
		"html-summary-code-free":     "08dd4e576e94b1da17d82d6de53b6e700942f3b31fbaecec08ab4dd643804cf1",
		"markdown-full-code-free":    "ce394daaf1e243d30bf38c19e786595694b08c4ea4a52ea850da1487f88e76c7",
		"html-full-code-free":        "6d339445b82b5e4b6e734a194f66494da5e91353cb23f5da6d792762749ce174",
	},
	"report-pull-request.json": {
		"markdown-summary":           "878fd9305fef6c9525de4bb92cd0a05e8524333b9da6a3da08bf80bbf5314f99",
		"html-summary":               "fa3b4b1c53574f4cefccebb019a8b91e53f42d9d04807eb80e1f6458ab15a868",
		"markdown-full":              "fa2265f9f32ef1ef6242b3df9911ff08440eb5fe2c09cb5f429f4bdd009a5d12",
		"html-full":                  "0bc8ba314b949ba7d6321d8dc01601bf95278ee98519f92eb0083318e39ef3a3",
		"json-code":                  "d8d19daac30d2fd6f736993e414ee3337a31a0318f3a4be4b434306bc205ec8f",
		"json-code-free":             "98221797423eba70575590769239af0d24dc08a038301932b35d6a2b0e6f1868",
		"markdown-summary-code-free": "2f5b71383e81c7cafe75463cfcbc6934252994b202486c3d83ec4fb977229f53",
		"html-summary-code-free":     "779e551ffaeccddbbca8ab68458388ec49418145b50632dfa754e590698b94fc",
		"markdown-full-code-free":    "f39fcbd6813d8898a901ff98e420f1c9e5c359af50c046e8f1246d656a1f4500",
		"html-full-code-free":        "b4a8cb9b4a30a791dc888d979344b8d901253c5c81b2faba3383b844830265aa",
	},
}

func builder29Example(t *testing.T, name string) Report {
	t.Helper()
	f, err := os.Open("testdata/builder29/" + name + ".gz")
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

// A builder-29 revision still validates and opens byte for byte as that
// builder rendered it: the later builder changed only what a new report of
// the same inputs lists (A102), not how a stored revision is read.
func TestBuilder29RevisionsRenderAsBefore(t *testing.T) {
	for name, want := range builder29Outputs {
		r := builder29Example(t, name)
		if r.Builder.Version != "29" {
			t.Fatalf("%s is not a builder-29 revision", name)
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

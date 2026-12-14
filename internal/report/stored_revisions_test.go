package report

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"go/ast"
	gobuild "go/build"
	"go/format"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/discovery/envdoc"
	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
	"github.com/jihoon22-lee/CODEYE/internal/worker/sourceexcerpt"
)

// testdata/builder31 holds the examples as builder 31 published them (copies
// of examples/report*.json when the read-time validation was split from the
// build-time one). builder31Outputs are the SHA-256 digests of what this
// release renders for them, so a later release shows them the same way.
var builder31Outputs = map[string]map[string]string{
	"report.json": {
		"markdown-summary":           "5c613ac2ff2068abe25c148d66b02912df1edb1728d37e42eac9789ce23902ef",
		"html-summary":               "5c1bdc2cc3fb219647068871a8c8c17cef56802954ce216c7379e45c7c216f9b",
		"markdown-full":              "4cd7c6ca19ed722ef3326d96d9914e61977415e95ec9cc2e4931753a1a48e047",
		"html-full":                  "ad263047273c4c81b9d529230a2548642703bf22b0d5a0ee3a664d9fa6ffa92f",
		"json-code":                  "4109d8fdc79ba3862c279e239e776f47e249449d270d46554de94953ad9330eb",
		"json-code-free":             "550785605954ec34a55fc45676e89209dfea41db9bd4e8098c0d5c788b86c93d",
		"markdown-summary-code-free": "6d43e57f6540aba76b9c0aba2f70f80574d827bb4be2160976b5dacd0f0fd1cd",
		"html-summary-code-free":     "09f464a6a0b20c2c20cb9e9b7b09856d5e7dc58d1e4d8aa5cbf6a76f7f42a500",
		"markdown-full-code-free":    "a993835d1a62a3d40d15892c85e14eed05119ed203295d81395130a181d78a17",
		"html-full-code-free":        "de734259119214ad58a981119a869dee13663f373d6169b813488bf2e99cab50",
	},
	"report-slices.json": {
		"markdown-summary":           "5de15eb313dac8bf81a4ae4b96f2e6cd14fe7eb3895373ceffa0abded51a7af9",
		"html-summary":               "0a50327e9637de2ba1e70e2b26b3217328848703b4152209c7c4583a84268cf2",
		"markdown-full":              "06aad2ce971e19fb41d4d900e7a459f849875dc8f4722d76114e54afdf415af4",
		"html-full":                  "9a7d11e055a7227ababa35f5f881736e13f79df376b502856287b9ae1d0d102e",
		"json-code":                  "ed6fe1b718869c95dcbe9393b073c3bcd0b5a566aed995a1b9f81ba0ed67cc22",
		"json-code-free":             "a50cfad400f7515f825bccb3d843ddca6b4321c53fb8fae379a34ac1240af24f",
		"markdown-summary-code-free": "9e158b2523e7f781450f2c99b2243419dbb0eb49f9e77e0882a60b2d2bc6eabf",
		"html-summary-code-free":     "1306caeb86bf5839e3d33ac675c6878d34a6646a4af4db3f260abd00e051d180",
		"markdown-full-code-free":    "e68b99e3f2a561ca8c0844694cb62fa04623fb864e7ea8306c3a88fd0450b3c2",
		"html-full-code-free":        "fe317d180007de1385f228e8e1ac66bc6a4c5d44bf52382a307dc8278ea61993",
	},
	"report-shipped-focus.json": {
		"markdown-summary":           "f2207272b43697bae8cf281f715ceae7d729f35a1f8a6df68a5349c2db554ec1",
		"html-summary":               "c934678620a54bf3a9ee78544d71b2bea395ca97e6c2d8d9d7efaa7936fd7e66",
		"markdown-full":              "2e01cfa14f58e4f7e1968c36f0198f232deb542d71f8caa454ee6d3e9cd1d665",
		"html-full":                  "8ce42193020b5e83c61d44ecf2e1a6aef028153b581f09ef2c1be64dcfff2c4d",
		"json-code":                  "0bf0cb9950000e7e92a491c93092254a9c283652eab83bff42f6ab5eca90b212",
		"json-code-free":             "bb9e9ec8db52919ffd18f642ec439e948d85d469fc3d9418ab31fe0db00b6dbe",
		"markdown-summary-code-free": "4ff52a76766424bbbd1703925814264df968f1b7350f9528deafc951d2f87535",
		"html-summary-code-free":     "d6f1ca9cbf36538725e96cdebc21b3b6975f92e76e020632b3409b412b4bb8e9",
		"markdown-full-code-free":    "d24aaa67704e8c6be10ac487455d035e564bd648b2b56d33273e6a1f3aa5bfd9",
		"html-full-code-free":        "c2e076f96b319bdc4a16db3cff65df0ba6d153ee7407a14d8453d803d4e1504c",
	},
	"report-pull-request.json": {
		"markdown-summary":           "e53a933205e7aae04a00f9e5ecd993c68e3120a2385c30f2596a132558f9db8c",
		"html-summary":               "11ffd7249743547dfc7d595dd5d0a4f15447f50b76dddd2e578e6902fc51b38f",
		"markdown-full":              "b7455d763afca77620c122684f9ad4f7fb1a2e18724721c6dc0cb203da71ccdc",
		"html-full":                  "7ca6d12743d66c0f2899de5a0233952370b9eb5e329613eee726f2eeb2604516",
		"json-code":                  "1abdfe650afa1557a9ec09740a4f9ccb5db89f279d36d9a296e51b835312c4bd",
		"json-code-free":             "5a2af4ce7622dd23175957654d2d6a4cadc84abd33ebbb3e0e118dc7b83848af",
		"markdown-summary-code-free": "f08aa6c408da935c422bc190a220fae8bf2e1502cb7d039adc632fa942987f42",
		"html-summary-code-free":     "2f8eaf6ec4feffe3a581760d1a9143240c133d4ca06e966e9442476ad46b1eea",
		"markdown-full-code-free":    "5b461f5898f02bec34ab7cccaf53f3bb6def652fc7dd2948d15647d4087d6dea",
		"html-full-code-free":        "096b257907ac685f61e774206d3853180e315350b1330a2da9c1d8c6733543a8",
	},
}

// testdata/builder32 holds the examples as builder 32 published them (the
// examples of the release before the pull-request change scope, and its
// report of two scopes' findings folded into one).
// builder32Outputs are what this release renders for them.
var builder32Outputs = map[string]map[string]string{
	"report.json": {
		"markdown-summary":           "5c613ac2ff2068abe25c148d66b02912df1edb1728d37e42eac9789ce23902ef",
		"html-summary":               "5c1bdc2cc3fb219647068871a8c8c17cef56802954ce216c7379e45c7c216f9b",
		"markdown-full":              "4cd7c6ca19ed722ef3326d96d9914e61977415e95ec9cc2e4931753a1a48e047",
		"html-full":                  "ad263047273c4c81b9d529230a2548642703bf22b0d5a0ee3a664d9fa6ffa92f",
		"json-code":                  "f3d0690d26d297d178dbf302ac9e6d7d96381ab7392351d9a0fe3e7b87766f1c",
		"json-code-free":             "4a376265a0c965e59745987fb8187d669dbf21762c4f2003b0c6962b7a7d1094",
		"markdown-summary-code-free": "6d43e57f6540aba76b9c0aba2f70f80574d827bb4be2160976b5dacd0f0fd1cd",
		"html-summary-code-free":     "09f464a6a0b20c2c20cb9e9b7b09856d5e7dc58d1e4d8aa5cbf6a76f7f42a500",
		"markdown-full-code-free":    "a993835d1a62a3d40d15892c85e14eed05119ed203295d81395130a181d78a17",
		"html-full-code-free":        "de734259119214ad58a981119a869dee13663f373d6169b813488bf2e99cab50",
	},
	"report-slices.json": {
		"markdown-summary":           "5de15eb313dac8bf81a4ae4b96f2e6cd14fe7eb3895373ceffa0abded51a7af9",
		"html-summary":               "0a50327e9637de2ba1e70e2b26b3217328848703b4152209c7c4583a84268cf2",
		"markdown-full":              "06aad2ce971e19fb41d4d900e7a459f849875dc8f4722d76114e54afdf415af4",
		"html-full":                  "9a7d11e055a7227ababa35f5f881736e13f79df376b502856287b9ae1d0d102e",
		"json-code":                  "ca7c1050798b7a4588298a27a86bf556f3e9740bb7e0c22f4d96fd254be28202",
		"json-code-free":             "11213a8b85493ffa76d38427925fba35ec1211435514c4434b063bb3c25a6c81",
		"markdown-summary-code-free": "9e158b2523e7f781450f2c99b2243419dbb0eb49f9e77e0882a60b2d2bc6eabf",
		"html-summary-code-free":     "1306caeb86bf5839e3d33ac675c6878d34a6646a4af4db3f260abd00e051d180",
		"markdown-full-code-free":    "e68b99e3f2a561ca8c0844694cb62fa04623fb864e7ea8306c3a88fd0450b3c2",
		"html-full-code-free":        "fe317d180007de1385f228e8e1ac66bc6a4c5d44bf52382a307dc8278ea61993",
	},
	"report-pull-request.json": {
		"markdown-summary":           "15a4779c0c4e9c8dfade83e1209d4b65cdaee6f8d35aae4c348f5d2f8cdf61b9",
		"html-summary":               "d2e7d8ae4316d8710d7c0192130635cafb10d90e3ec3dd479cad11782a78fba0",
		"markdown-full":              "9c3f9c473c8144fc2359d3bdfa025db04cedfb8e192a1bde43641ac7cc365dae",
		"html-full":                  "66b1acca79f04f44d6bce2884a5d55505ee9ef177d3d8a6a1c83ccd3ebcabf42",
		"json-code":                  "bdbe8a072ae03b09007be8f8fc55cb35995ce7eaf432f79298f492884f9c293a",
		"json-code-free":             "a4a76d11a459d8b0d086a7546b003c2df245d7beb240c5e8993f4e99b9147a54",
		"markdown-summary-code-free": "681ac85f4bd34454da8d55c1972f6655ee193604c5d2e87534318ef0cce80e12",
		"html-summary-code-free":     "d2683fb7455ac2933af575c318eaa614bb0b8eac644055bcf84bf02727b28d02",
		"markdown-full-code-free":    "f2e6ef11798589e62ee13c3b087be938299cc54cf2a9dc5335f167500ec43ef6",
		"html-full-code-free":        "327af899d420d57dc3b541298d1dd89b91c3fc5bb73a4da10edab78f4bf76c42",
	},
	"report-folded.json": {
		"markdown-summary":           "f510c70f0dc1f2d76f7b77c33c2d551a7140d3f832a44f7297031f3f2d1eab34",
		"html-summary":               "6623edea49eea847443451add8990fcf4d8975a3b3e165cf7625cc2de2e90b3f",
		"markdown-full":              "35f4f3d4305d235f2cf8959e643990d5ae4a2cfae33ef65d547e96b2450fe32c",
		"html-full":                  "658b7691e1ccd94426f43d0f09013c6d1df5d56464ca1698e54b7e7ceb80c465",
		"json-code":                  "585e95f6068f8201c7de9c97ed7c26ab139d82b56da432753baf0165465556be",
		"json-code-free":             "43c7f1709924715d3d8b181b1814ff8bc4c610c77cf4b4af079db3cc1f214986",
		"markdown-summary-code-free": "f3f2a8944bb9b682638e3166b2c9fbc859d26ad9462dba5a1c37328f60f7bcc5",
		"html-summary-code-free":     "bf97f5bd962866edcf1865febf17d59be09021d0b043a31ddcdf9e922a34766b",
		"markdown-full-code-free":    "79aaad363a3725ad0fc495bea2f6086e02f7df7577a84723ea20dd4845cdbfa9",
		"html-full-code-free":        "0adf037647b31ebfc4db6cc01f845264fa54cd81444aaf7d798a474ba01e8ad9",
	},
}

// storedRevision is a pinned revision as the database holds it: the bytes a
// reader passes to Unmarshal.
type storedRevision struct {
	name    string
	builder string
	body    []byte
	outputs map[string]string
}

func storedRevisions(t *testing.T) []storedRevision {
	t.Helper()
	var out []storedRevision
	for _, set := range []struct {
		builder string
		outputs map[string]map[string]string
	}{{"19", builder19Outputs}, {"23", builder23Outputs}, {"28", earlierBuilderOutputs}, {"29", builder29Outputs}, {"30", builder30Outputs}, {"31", builder31Outputs}, {"32", builder32Outputs}} {
		files, err := filepath.Glob("testdata/builder" + set.builder + "/*.json.gz")
		if err != nil || len(files) != len(set.outputs) {
			t.Fatalf("builder %s: %d pinned files for %d pinned outputs (%v)", set.builder, len(files), len(set.outputs), err)
		}
		for _, file := range files {
			name := strings.TrimSuffix(filepath.Base(file), ".gz")
			want, ok := set.outputs[name]
			if !ok {
				t.Fatalf("builder %s %s has no pinned outputs", set.builder, name)
			}
			out = append(out, storedRevision{name: "builder" + set.builder + "/" + name, builder: set.builder, body: storedBody(t, file), outputs: want})
		}
	}
	return out
}

// testdata/builder19 is examples/report.json of release v0.1.3 (builder 19,
// the release before this one) and testdata/builder23 the examples of the
// commit that introduced builder 23 (the legacy path-class rule). Their
// digests are what this release renders for them, pinned so a later release
// renders them the same way.
var builder19Outputs = map[string]map[string]string{
	"report.json": {
		"markdown-summary":           "870c3089d308fdef53ba73fa9d02734d6e3e40567fa9cec16253c1631e0b6368",
		"html-summary":               "6f613b27318f9abec6c490c26d3c28e8cd456a19aad9d57d99a7b5443196f24d",
		"markdown-full":              "683e327fdc47fc8e0dfbff4454c8ed10dd09b470003814d3b6e46da517475e80",
		"html-full":                  "5e663d94d4ee573c1a0c4c38590c1473cbf0f83c77d907fcfc999826667a6436",
		"json-code":                  "9bd575d2345f8c91af6a00afed3a23b938b3cb93a240d60d11431ff1dd84ed33",
		"json-code-free":             "b6656fbfe05a7598e4c791e9951a5f122258d1f3f04d59d5291e8fd97410d5ed",
		"markdown-summary-code-free": "31a34a7acdd2e145abcce03d848d9c1b1c079c29bd54c616e9be5b01a60e8f78",
		"html-summary-code-free":     "f6e432dcb63a07474e5a28157b1bffaf42cfdd04334a8b6cbbd54579f30b8951",
		"markdown-full-code-free":    "d7fd002ffcf5fcd2acc0c5bc94b504b6d0f7c8b8bf490c91db793574257eb4f6",
		"html-full-code-free":        "6f1e0dfdb68b7c1656ade4fb366f4aa5b2c7a278607d3b4be36910fc058e6a02",
	},
}

var builder23Outputs = map[string]map[string]string{
	"report.json": {
		"markdown-summary":           "b725e2570a612651d4ef5953bd9aa917e9e635762c7447bb263684dc79b6e5b9",
		"html-summary":               "5cfdf2391993c0d3342456fee6b7dd650d6be494e6ef4906b7e222d9dbf79a45",
		"markdown-full":              "5b2719f93f221058f472804bbcbd7e852d432af9a6aceac19dd0438a67a28dd3",
		"html-full":                  "f7c627769a529205fdc6f18094f0d2554ad10eadd5069d8995758a2aeab2a346",
		"json-code":                  "d36b224fdb46a0cd2b3a81afa82d2f65441bdf57d15f410e717975a55ecc73aa",
		"json-code-free":             "7b741a6266a035515b40b1d989469fa5714f4b9616ff7fdaaa89c5d81b87cfbc",
		"markdown-summary-code-free": "181ca45087a86cc9392e6054ebeca85f674643c810c0ff57fa242e7c9e5af981",
		"html-summary-code-free":     "09a667a697e543f5adcaebeff2439a570bb5121577b9d11cfbd0b24d9dae9c5e",
		"markdown-full-code-free":    "45034da2c25644aa09db335913ade35459e061c86403d9ffdf8cd69680988171",
		"html-full-code-free":        "d647f6aee903c17f3dcd0cfcae1a4e662c9daf6caa89fdf0a67f7e8db2e8e408",
	},
	"report-slices.json": {
		"markdown-summary":           "389bb2cb3df06ad182aad836d3573e87ec0ee8735afc372acd4ffc0588db0189",
		"html-summary":               "a19d0ea1609a4d220b69f857810c9bd44bf9dfbd7fb5e806c3fbd8ae1570a37b",
		"markdown-full":              "b92f3332d17d120347a2bd21d54c1d10dbd8efa1b9a636ed27ddd809dd42a1be",
		"html-full":                  "f683b3b01ef8a68575f3327445eff1197b1ee782c6396517e4483fc7c8ca254a",
		"json-code":                  "024643d4642697061809ba749d55221658fbf9a378f4ae3a3bf497834cf3362e",
		"json-code-free":             "4fbfec3c8990e7779578eb75969f3a4fb37b1fb0b77e7009374cb334d06683b8",
		"markdown-summary-code-free": "6e5284f41be74fd4eae6bcfcd46095f1539afbb39b35464087abc06edd4c0369",
		"html-summary-code-free":     "0fa26e12e68233974c55fa7824277733abd4b3ee44ee5039f0fcb90271197959",
		"markdown-full-code-free":    "e4ff535977fa3e829b11e9da1928db0d85696f7f5cf7a12d8085d6f1c7e4b32c",
		"html-full-code-free":        "11ebee6bd710f56a73ff88fa110123d5a0dbed6ef84904d367d20b55968255a6",
	},
}

// builtRevisions are revisions this builder publishes for inputs the pinned
// examples lack (related tool notes, documentation gaps, a with-tests run),
// stored as Marshal stores them. Their outputs are not pinned.
func builtRevisions(t *testing.T) []storedRevision {
	t.Helper()
	var out []storedRevision
	add := func(name string, r Report) {
		body, err := Marshal(r)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		out = append(out, storedRevision{name: "built/" + name, builder: BuilderVersion, body: body})
	}
	clang := analyzerFixture(t, nil, taskSpec{key: "clang-tidy", status: "succeeded", doc: readExample(t, "clang-tidy")})
	add("clang-tidy notes", build(t, clang.in, DefaultRegistry()))
	gaps := documentationReportFixture(t, "Instructions for printing a summary.\nMore examples below.\n")
	add("documentation gap", build(t, gaps.in, DefaultRegistry()))
	tests := newFixture(t, goVet(t), taskSpec{key: "test.go", status: "failed", required: true})
	tests.in.Run.Profile = "with-tests"
	for i := 1; i < len(tests.in.Tasks); i++ {
		tests.in.Tasks[i].Stage = string(domain.StageTest)
	}
	add("with-tests", build(t, tests.in, DefaultRegistry()))
	observed, _, _, _, _ := additionalObservationReport(t)
	add("additional observation", observed)
	// Two review scopes that reported one defect, folded (the review
	// worker's TestTwoScopesReportingOneDefectFold).
	add("folded findings", storedExample(t, "testdata/report-folded.json"))
	// A pull-request review that cites removed lines (the review worker's
	// TestPullRequestReportShowsTheChangeScope).
	add("pull request change", storedExample(t, "testdata/report-pr-change.json"))
	return out
}

// storedBody reads a pinned example as a stored body: the published example
// with demo false (an example carries demo true; a stored report never does).
func storedBody(t *testing.T, path string) []byte {
	t.Helper()
	f, err := os.Open(path)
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
	return raw
}

// readOutputs opens a stored body the way the readers do (Unmarshal, the
// projections, MarshalStored for the code-free JSON) and returns the digests
// of the outputs.
func readOutputs(t *testing.T, body []byte) (map[string]string, error) {
	t.Helper()
	return readOutputsWith(t, body, record.Sensitive)
}

// readOutputsWith is readOutputs with the secret patterns the code-free
// projection withholds by (the one rule the output path applies, Project).
// The outputs are the API's: Markdown and HTML at both detail levels and
// JSON, with and without code.
func readOutputsWith(t *testing.T, body []byte, sensitive func([]byte) bool) (map[string]string, error) {
	t.Helper()
	r, err := Unmarshal(body)
	if err != nil {
		return nil, err
	}
	return renderOutputs(r, sensitive)
}

// renderOutputs are the SHA-256 digests of the outputs of a stored revision.
func renderOutputs(r Report, sensitive func([]byte) bool) (map[string]string, error) {
	sum := func(b []byte) string { s := sha256.Sum256(b); return hex.EncodeToString(s[:]) }
	digest := strings.Repeat("0", 64)
	got := map[string]string{}
	for include, suffix := range map[bool]string{true: "", false: "-code-free"} {
		p := project(r, include, sensitive)
		for _, detail := range []string{DetailSummary, DetailFull} {
			got["markdown-"+detail+suffix] = sum(RenderMarkdownAt(p, digest, Korean, detail))
			h, err := RenderHTMLAt(p, digest, Korean, detail)
			if err != nil {
				return nil, err
			}
			got["html-"+detail+suffix] = sum(h)
		}
		b, err := MarshalStored(p)
		if err != nil {
			return nil, err
		}
		if include {
			got["json-code"] = sum(b)
		} else {
			got["json-code-free"] = sum(b)
		}
	}
	return got, nil
}

// changedRules are rule changes a later release could make. Each must make
// build-time validation of a revision that carries the derived value fail
// (the check still exists where it belongs). None may change whether a
// stored revision opens, and none may change what it renders, except the
// ones mayWithhold names.
func changedRules() map[string]func(*rules) {
	return map[string]func(*rules){
		"summary counts one more finding": func(x *rules) {
			f := x.summary
			x.summary = func(fs []Finding, os []Observation) Summary { s := f(fs, os); s.TotalFindings++; return s }
		},
		"verdict decided otherwise": func(x *rules) {
			f := x.verdict
			x.verdict = func(r Report) string {
				if f(r) == VerdictInconclusive {
					return VerdictAttention
				}
				return VerdictInconclusive
			}
		},
		"test status decided otherwise": func(x *rules) {
			x.testStatus = func([]Task, map[string]Execution) string { return "changed" }
		},
		"path classes swapped": func(x *rules) {
			f := x.pathClass
			x.pathClass = func(p string) string {
				if f(p) == "" {
					return record.PathTest
				}
				return ""
			}
		},
		"legacy path classes swapped": func(x *rules) {
			f := x.legacyPathClass
			x.legacyPathClass = func(p string) string {
				if f(p) == "" {
					return record.PathTest
				}
				return ""
			}
		},
		"instruction packs no longer set candidates aside": func(x *rules) {
			x.packSetsAside = func(string) bool { return false }
		},
		"hypothesis marker decided otherwise": func(x *rules) {
			f := x.hypothesisNotShipped
			x.hypothesisNotShipped = func(c record.Candidate, p func(string) (string, bool), cat map[string]record.Excerpt) bool {
				return !f(c, p, cat)
			}
		},
		"no analyzer keeps related locations": func(x *rules) { x.carriesRelated = func(string) bool { return false } },
		"overview chooses another attention order": func(x *rules) {
			f := x.overview
			x.overview = func(r Report) Overview {
				o := f(r)
				o.Attention = append([]Attention{{Section: "overview", Code: "changed_rule", Count: 1}}, o.Attention...)
				return o
			}
		},
		"opening leads otherwise": func(x *rules) {
			f := x.opening
			x.opening = func(r Report) *OverviewOpening {
				o := f(r)
				if o == nil {
					return nil
				}
				c := *o
				c.Lead = OpeningLeadNotAssessed
				if o.Lead == OpeningLeadNotAssessed {
					c.Lead = OpeningLeadNoneFound
				}
				return &c
			}
		},
		"triage takes no diagnostic": func(x *rules) { x.triageEligible = func(Report) []string { return nil } },
		"triage buckets renamed": func(x *rules) {
			x.triageBucket = func(string, *Finding) string { return "changed" }
		},
		"ledger status decided otherwise": func(x *rules) {
			x.ledgerStatus = func(ReviewLedger, []Task) string { return "changed" }
		},
		"secret patterns match everything": func(x *rules) { x.sensitive = func([]byte) bool { return true } },
		"prose policy refuses everything":  func(x *rules) { x.proseText = func(string, int) bool { return false } },
		"every path is a credential file":  func(x *rules) { x.safePath = func(string) bool { return false } },
		"tool notes fail the credential screen": func(x *rules) {
			x.safeDiagnosticText = func(string) bool { return false }
		},
		"diagnostic windows narrowed": func(x *rules) {
			x.diagnosticExcerpt = func(sourceexcerpt.Excerpt, int) bool { return false }
		},
		"citation windows narrowed": func(x *rules) {
			x.citationExcerpt = func(sourceexcerpt.Excerpt, int, int, string, string) bool { return false }
		},
		"no path is source": func(x *rules) { x.sourceKind = func(string) string { return "" } },
		"document quality outside its citations": func(x *rules) {
			x.qualityWithin = func(record.DocumentQuality, map[string]record.Excerpt, int) bool { return false }
		},
		"strengths outside their citations": func(x *rules) {
			x.strengthWithin = func(record.Strength, map[string]record.Excerpt, int) bool { return false }
		},
		"contract comparisons outside their citations": func(x *rules) {
			x.comparisonWithin = func(record.ContractComparison, map[string]record.Excerpt, int) bool { return false }
		},
		"additional observations not new": func(x *rules) {
			x.additionalWithin = func(record.ContractComparison, map[string]record.Excerpt, []record.Excerpt) bool { return false }
		},
		"directives may name no file": func(x *rules) { x.directivePath = func(record.Excerpt) bool { return false } },
		"package references never accepted": func(x *rules) {
			x.packageReference = func(record.Excerpt, bool) bool { return false }
		},
		"document claims never cover their scope": func(x *rules) {
			x.claimCovers = func([]string, map[string]record.Excerpt, string, string) bool { return false }
		},
		"no document is a user guide": func(x *rules) { x.userGuide = func(envdoc.Doc, string) bool { return false } },
		"every description is a completion claim": func(x *rules) {
			x.forbiddenClaim = func(string) bool { return true }
		},
		"every finding folds into one": func(x *rules) {
			x.fold = func(r Report) []Finding { return r.Findings[:min(len(r.Findings), 1)] }
		},
		"changed lines relate to the changed file only": func(x *rules) {
			f := x.changeRelation
			x.changeRelation = func(scope string) string {
				if scope == ScopeChangedLines {
					return RelationInChangedFile
				}
				return f(scope)
			}
		},
	}
}

// mayWithhold are the changed rules the output path applies at output time:
// under them a code-free export may withhold more (TestCodeFreeProjectionOnlyWithholds),
// so its outputs are not compared byte for byte.
var mayWithhold = map[string]bool{"secret patterns match everything": true}

// TC-601, TC-602: for each changed rule, build-time validation fails on a
// pinned revision that carries the value the rule decides (so the check is
// still made, at build time). Every pinned revision (builders 19, 23, 28 to
// 32) renders, with the changed rule in force where the output path applies
// one, byte for byte as pinned, code-free outputs under mayWithhold rules
// apart. That the read path and the renderers apply no other rule is shown
// by the call graph tests, not here: read-time validation takes no rules, so
// it passes under every changed rule by construction.
func TestStoredRevisionsOpenUnderChangedRules(t *testing.T) {
	revisions := storedRevisions(t)
	for _, rev := range revisions {
		got, err := readOutputs(t, rev.body)
		if err != nil {
			t.Fatalf("%s does not open: %v", rev.name, err)
		}
		if len(got) != len(rev.outputs) {
			t.Errorf("%s: %v", rev.name, got)
		}
		for key, want := range rev.outputs {
			if got[key] != want {
				t.Errorf("%s %s: the output changed (sha256 %s, was %s)", rev.name, key, got[key], want)
			}
		}
		r, err := Unmarshal(rev.body)
		if err != nil {
			t.Fatal(err)
		}
		if r.Builder.Version != rev.builder {
			t.Fatalf("%s is a revision of builder %s", rev.name, r.Builder.Version)
		}
	}
	built := builtRevisions(t)
	for _, rev := range built {
		if _, err := readOutputs(t, rev.body); err != nil {
			t.Fatalf("%s does not open: %v", rev.name, err)
		}
	}
	// A rule change shows only on revisions today's rules still accept; a
	// pinned revision that a later rule no longer accepts at build time still
	// has to open, and is left out of the build-time signal.
	var all []storedRevision
	for _, rev := range append(slices.Clone(revisions), built...) {
		r, err := Unmarshal(rev.body)
		if err != nil {
			t.Fatal(err)
		}
		if err := validateReport(r, currentRules()); err != nil {
			t.Logf("%s no longer passes today's build-time validation (%v); it still opens", rev.name, err)
			continue
		}
		all = append(all, rev)
	}
	for name, change := range changedRules() {
		t.Run(name, func(t *testing.T) {
			x := currentRules()
			change(x)
			withheld := 0
			for _, rev := range revisions {
				got, err := readOutputsWith(t, rev.body, x.sensitive)
				if err != nil {
					t.Fatalf("%s does not render: %v", rev.name, err)
				}
				for key, want := range rev.outputs {
					if mayWithhold[name] && strings.HasSuffix(key, "-code-free") {
						if got[key] != want {
							withheld++
						}
						continue
					}
					if got[key] != want {
						t.Errorf("%s %s: the output changed under the changed rule", rev.name, key)
					}
				}
			}
			if mayWithhold[name] && withheld == 0 {
				t.Error("no code-free output depends on this rule; drop it from mayWithhold")
			}
			failed := []string{}
			for _, rev := range all {
				r, err := Unmarshal(rev.body)
				if err != nil {
					t.Fatalf("%s does not open: %v", rev.name, err)
				}
				if validateReport(r, x) != nil {
					failed = append(failed, rev.name)
				}
			}
			if len(failed) == 0 {
				t.Fatal("build-time validation does not depend on this rule for any revision")
			}
			t.Logf("build-time validation fails for %s", strings.Join(failed, ", "))
		})
	}
}

// TC-603: reading bounds a related diagnostic note at relatedNoteBytes, the
// analyzer document's bound since related notes exist. A change to it shows
// here: a note of exactly that many bytes opens, one byte more does not.
func TestRelatedNoteBoundIsFixed(t *testing.T) {
	if relatedNoteBytes != 8192 {
		t.Fatalf("relatedNoteBytes is %d; revisions stored with notes up to 8192 bytes must still open (docs/DECISIONS.md A107)", relatedNoteBytes)
	}
	for _, rev := range builtRevisions(t) {
		r, err := Unmarshal(rev.body)
		if err != nil {
			t.Fatal(err)
		}
		for i := range r.Observations {
			for j := range r.Observations[i].Related {
				if r.Observations[i].Related[j].RawMessage == nil {
					continue
				}
				for n, opens := range map[int]bool{relatedNoteBytes: true, relatedNoteBytes + 1: false} {
					var m map[string]any
					if err := json.Unmarshal(rev.body, &m); err != nil {
						t.Fatal(err)
					}
					o := m["observations"].([]any)[i].(map[string]any)
					o["related_locations"].([]any)[j].(map[string]any)["raw_message"] = strings.Repeat("a", n)
					b, err := json.Marshal(m)
					if err != nil {
						t.Fatal(err)
					}
					if _, err := Unmarshal(b); (err == nil) != opens {
						t.Errorf("%s: a related note of %d bytes: %v", rev.name, n, err)
					}
				}
				return
			}
		}
	}
	t.Fatal("no built revision carries a related note")
}

// TC-602: the code-free projection is the one rule the output path applies
// today (renderPolicies). Whatever the secret patterns are, it only withholds
// a requirement constraint an earlier builder showed in the export with code
// (never alters or adds one), keeps every constraint the patterns do not
// flag, changes nothing else, and its result still opens.
func TestCodeFreeProjectionOnlyWithholds(t *testing.T) {
	never := func([]byte) bool { return false }
	always := func([]byte) bool { return true }
	constraints := 0
	for _, rev := range storedRevisions(t) {
		r, err := Unmarshal(rev.body)
		if err != nil {
			t.Fatal(err)
		}
		if r.Environment == nil || !r.Export.IncludeCode {
			continue
		}
		strip := func(p Report) []byte {
			c := *p.Environment
			c.Requirements = slices.Clone(c.Requirements)
			for i := range c.Requirements {
				c.Requirements[i].Constraint = nil
			}
			p.Environment = &c
			b, err := MarshalStored(p)
			if err != nil {
				t.Fatal(err)
			}
			return b
		}
		var rest []byte
		for name, sensitive := range map[string]func([]byte) bool{"today": record.Sensitive, "never": never, "always": always} {
			p := project(r, false, sensitive)
			if err := ValidateStored(p); err != nil {
				t.Fatalf("%s %s: the code-free projection does not open: %v", rev.name, name, err)
			}
			if b := strip(p); rest == nil {
				rest = b
			} else if !bytes.Equal(rest, b) {
				t.Errorf("%s %s: the secret patterns change more than constraints", rev.name, name)
			}
			for i, q := range r.Environment.Requirements {
				got := p.Environment.Requirements[i].Constraint
				if q.Constraint == nil {
					if got != nil {
						t.Errorf("%s %s: requirement %d gained a constraint", rev.name, name, i)
					}
					continue
				}
				constraints++
				pattern := requirementConstraintPattern.MatchString(*q.Constraint)
				switch {
				case got != nil && *got != *q.Constraint:
					t.Errorf("%s %s: requirement %d constraint altered", rev.name, name, i)
				case got != nil && !pattern:
					t.Errorf("%s %s: requirement %d keeps a constraint that is not version text", rev.name, name, i)
				case name == "always" && got != nil:
					t.Errorf("%s: requirement %d keeps a constraint every pattern flags", rev.name, i)
				case name == "never" && pattern && got == nil:
					t.Errorf("%s: requirement %d withholds a constraint no pattern flags", rev.name, i)
				}
			}
		}
	}
	if constraints == 0 {
		t.Fatal("no pinned revision with code carries a requirement constraint")
	}
}

// TC-601: the changed-rule test sees only the rules a validator is given. A
// read path that reached a rule helper another way — directly, through an
// unexported wrapper, a function value, a package variable or a helper of
// another CODEYE package — would make reading depend on it unnoticed. So the
// read path is walked as a static call graph over the type-checked source of
// this package and of every CODEYE package it imports, transitively, from
// OpenStored, ValidateStored, Decode, Unmarshal and MarshalStored. An edge is
// any use of a function or method (a call or a function value) and any use
// of a package-level variable (its initializer is walked). A call through an
// interface method follows every CODEYE method of that name whose type
// implements the interface. Methods the standard library calls implicitly
// (encoding/json, encoding, fmt, sort, errors) are followed for every CODEYE
// type the reached code hands to an interface (a parameter of interface type,
// a conversion, an assignment), for every error type it handles, and for
// every type nested in their fields. Fields of *rules are variables, not
// declarations: they are the seam the changed-rule test swaps, and the walk
// stops there. No declaration the walk reaches may be a rule helper; the
// build path, walked the same way from ValidateBuilt, reaches them all, so
// the walk is not vacuous.
//
// What it does not see: a value stored in an interface-typed field or
// returned as a non-error interface; a call through a func-typed field or
// variable other than *rules whose assignment is not in reached code; init
// functions. The output path is walked the same way by
// TestRenderPathAppliesOnlyDeclaredRules, and the rules of other packages
// both paths depend on are pinned by TestOutsideRulesOfStoredRevisionsArePinned.
func TestReadPathDoesNotReachRuleHelpers(t *testing.T) {
	forbidden := ruleHelpers()
	g := loadCallGraph(t)
	read := g.reach(t, readRoots...)
	for fn, via := range read {
		if forbidden[fn.name] {
			t.Errorf("reading reaches %s: %s", fn, chain(read, fn, via))
		}
	}
	build := g.reach(t, "ValidateBuilt")
	reached := map[string]bool{}
	for fn := range build {
		if forbidden[fn.name] {
			reached[fn.name] = true
		}
	}
	for name := range forbidden {
		if !reached[name] {
			t.Errorf("the build path does not reach %s", name)
		}
	}
	if len(read) < 100 {
		t.Fatalf("the read path reaches only %d declarations", len(read))
	}
}

// ruleHelpers are the rules a builder derives stored values with: the
// read path reaches none of them, and the output path only those
// renderPolicies names.
func ruleHelpers() map[string]bool {
	forbidden := map[string]bool{}
	for _, name := range strings.Fields(`PathClass LegacyPathClass Sensitive ProseText ClaimsExecution SafePath SafeDiagnosticText SourceKind
		DocumentClaimCovers UserGuide PackSetsAside HypothesisNotShipped ComputeSummary overviewOf openingOf decideOpening reportVerdict
		DecideVerdict overallTestStatus diagnosticIDs ledgerStatus triageBucket carriesRelated containsForbidden ValidDiagnostic
		ValidCitation ValidDocumentCitation validReportCitation ValidWithin ValidDirectivePath ValidPackageReference
		validAdditionalObservation currentRules SafeExcerptText foldDuplicateFindings changeRelationOf ResultPathClass`) {
		forbidden[name] = true
	}
	return forbidden
}

// readRoots open a stored revision; renderRoots turn an opened one into what
// a reader sees: the renderers, the JSON projection, SARIF, the fix request
// and the pull-request review comment.
var (
	readRoots   = []string{"OpenStored", "ValidateStored", "Decode", "Unmarshal", "MarshalStored"}
	renderRoots = []string{"RenderMarkdownAt", "RenderHTMLAt", "RenderMarkdown", "RenderHTML", "RenderSARIF", "Project",
		"BuildFixRequest", "ActionItems", "BuildReviewComment"}
)

// renderPolicies are the rule helpers the output path may reach, each with
// the one declaration allowed to reach it (docs/DECISIONS.md A107):
//   - Sensitive, from Project: an output-time policy. The code-free
//     projection withholds a requirement constraint today's secret patterns
//     flag, so a later release may withhold more in an old revision's
//     code-free export, never show more (TestCodeFreeProjectionOnlyWithholds).
//   - decideOpening, from earlierOpening: the fallback for a revision of a
//     builder before OpeningSince, which stored no opening. A change to it
//     changes the pinned outputs of builders 19, 23 and 28.
var renderPolicies = map[string]string{"Sensitive": "Project", "decideOpening": "earlierOpening"}

// TC-601, TC-602: the output path, walked like the read path from
// renderRoots, reaches no rule helper but those renderPolicies names, and
// those only from the declaration named there. A rule an earlier builder
// applied at output time is a copy in this package (secondaryPath,
// legacyThirdPartyPath), so it cannot move with the rule the builder uses
// today. DefaultSecondary is the builder's secondary-path rule.
func TestRenderPathAppliesOnlyDeclaredRules(t *testing.T) {
	forbidden := ruleHelpers()
	forbidden["DefaultSecondary"] = true
	forbidden["ThirdPartyDirectory"] = true
	g := loadCallGraph(t)
	out := g.reach(t, renderRoots...)
	seen := map[string]bool{}
	for n := range out {
		ast.Inspect(n.body, func(node ast.Node) bool {
			id, ok := node.(*ast.Ident)
			if !ok {
				return true
			}
			obj := n.info.Uses[id]
			if fn, ok := obj.(*types.Func); ok {
				obj = fn.Origin()
			}
			m := g.nodes[obj]
			if m == nil || !forbidden[m.name] {
				return true
			}
			if renderPolicies[m.name] == n.name {
				seen[m.name] = true
			} else {
				t.Errorf("the output path reaches %s from %s: %s", m, n, chain(out, n, out[n]))
			}
			return true
		})
	}
	for name := range renderPolicies {
		if !seen[name] {
			t.Errorf("the output path no longer reaches %s; drop it from renderPolicies and docs/DECISIONS.md A107", name)
		}
	}
	if len(out) < 300 {
		t.Fatalf("the output path reaches only %d declarations", len(out))
	}
}

// pinnedOutsideRules are SHA-256 digests, by CODEYE package, of the source of
// every declaration outside this package the read path and the output path
// reach (renderPolicies apart), with the values of the constants they use.
// They are rules this package does not own: domain.ValidateEvidencePath,
// obsdoc.SafeText, the identifier formats of record, envdoc, resultdoc and
// faildoc, gograph's validation and graph walks, domain.RepositoryHost. A
// change that would refuse or show differently a value an earlier builder
// stored must keep the old behaviour for revisions of that builder (gate it
// on the builder version) or copy the old rule here; then pin the new digest
// (docs/DECISIONS.md A107).
var pinnedOutsideRules = map[string]string{
	"domain":                    "7f301f5552949577cb34fed00e037521ec1209cd091ff3434a1a08f1e0a59c73",
	"progress":                  "46433e4eea307be9ff120c9abb8e1fe9e915d06755baa1449e1165c3d41c491c",
	"worker/analysis/gograph":   "f13f5a09083b3b3ff2639145a5f293172d6dba1cbf427635dd98b5d9a5c7ea07",
	"worker/analysis/obsdoc":    "8c9ac9503facaf9bf6c32a66bbec0a88e202afba4e7eab8aca78e35aca17d259",
	"worker/discovery/envdoc":   "96d574c869d65d7e25c81c8ada42d4ed989433e1158427d4e5d07b599fa132bd",
	"worker/review/record":      "26fec1afeca31a69bbd0a5adf97961bff62fda59e4167b3c1e7ee16fce8c6ad1",
	"worker/testexec/faildoc":   "bc07a68a2c8f65630e1d0e4d2f6209c2ade6e95862a029f8888cef8509710df2",
	"worker/testexec/resultdoc": "537edeba4e26c34230ca58c29e80d2692aad92189c3710144104b6622bdb38d7",
}

// TC-601: a change to a rule of another package that reading or rendering a
// stored revision depends on is seen here, not by a reader of an old revision.
func TestOutsideRulesOfStoredRevisionsArePinned(t *testing.T) {
	g := loadCallGraph(t)
	for name := range renderPolicies {
		g.stop[name] = true
	}
	out := g.reach(t, append(slices.Clone(readRoots), renderRoots...)...)
	var nodes []*graphNode
	for n := range out {
		if n.pkg != modulePath+"/internal/report" {
			nodes = append(nodes, n)
		}
	}
	slices.SortFunc(nodes, func(a, b *graphNode) int { return strings.Compare(a.label, b.label) })
	src := map[string]*bytes.Buffer{}
	for _, n := range nodes {
		pkg := strings.TrimPrefix(n.pkg, modulePath+"/internal/")
		if src[pkg] == nil {
			src[pkg] = &bytes.Buffer{}
		}
		b := src[pkg]
		fmt.Fprintf(b, "%s\n", n.label)
		if err := format.Node(b, g.fset, n.body); err != nil {
			t.Fatal(err)
		}
		consts := map[string]string{}
		ast.Inspect(n.body, func(node ast.Node) bool {
			if id, ok := node.(*ast.Ident); ok {
				if c, ok := n.info.Uses[id].(*types.Const); ok && c.Pkg() != nil && strings.HasPrefix(c.Pkg().Path(), modulePath+"/") {
					consts[c.Pkg().Path()+"."+c.Name()] = c.Val().ExactString()
				}
			}
			return true
		})
		for _, k := range slices.Sorted(maps.Keys(consts)) {
			fmt.Fprintf(b, "\n%s = %s", k, consts[k])
		}
		b.WriteString("\n")
	}
	for _, name := range []string{"domain", "worker/analysis/obsdoc"} {
		if src[name] == nil {
			t.Errorf("nothing of %s is reached", name)
		}
	}
	for pkg, b := range src {
		s := sha256.Sum256(b.Bytes())
		if got := hex.EncodeToString(s[:]); pinnedOutsideRules[pkg] != got {
			t.Errorf("%s changed (sha256 %s, pinned %s): keep what an earlier builder stored readable and shown as before, then pin it", pkg, got, pinnedOutsideRules[pkg])
		}
	}
	if len(src) != len(pinnedOutsideRules) {
		t.Errorf("%d packages reached, %d pinned", len(src), len(pinnedOutsideRules))
	}
}

const modulePath = "github.com/jihoon22-lee/CODEYE"

// graphNode is a function, method or package-level variable declaration.
type graphNode struct {
	name, label, pkg string
	body             ast.Node
	info             *types.Info
}

func (n *graphNode) String() string { return n.label }

type callGraph struct {
	fset    *token.FileSet
	std     types.Importer
	pkgs    map[string]*types.Package
	nodes   map[types.Object]*graphNode
	methods map[string][]*types.Func // CODEYE methods by name
	stop    map[string]bool          // declarations the walk does not enter
}

func loadCallGraph(t *testing.T) *callGraph {
	t.Helper()
	fset := token.NewFileSet()
	g := &callGraph{fset: fset, std: importer.ForCompiler(fset, "source", nil), pkgs: map[string]*types.Package{},
		nodes: map[types.Object]*graphNode{}, methods: map[string][]*types.Func{}, stop: map[string]bool{}}
	if _, err := g.Import(modulePath + "/internal/report"); err != nil {
		t.Fatal(err)
	}
	return g
}

// Import type-checks a CODEYE package from source and records its
// declarations; any other package comes from the source importer.
func (g *callGraph) Import(path string) (*types.Package, error) {
	if !strings.HasPrefix(path, modulePath+"/") {
		return g.std.Import(path)
	}
	if p := g.pkgs[path]; p != nil {
		return p, nil
	}
	dir := filepath.Join("..", "..", filepath.FromSlash(strings.TrimPrefix(path, modulePath+"/")))
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var files []*ast.File
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		if ok, err := gobuild.Default.MatchFile(dir, name); err != nil || !ok {
			continue
		}
		f, err := parser.ParseFile(g.fset, filepath.Join(dir, name), nil, 0)
		if err != nil {
			return nil, err
		}
		files = append(files, f)
	}
	info := &types.Info{Defs: map[*ast.Ident]types.Object{}, Uses: map[*ast.Ident]types.Object{}, Types: map[ast.Expr]types.TypeAndValue{}}
	p, err := (&types.Config{Importer: g}).Check(path, g.fset, files, info)
	if err != nil {
		return nil, err
	}
	g.pkgs[path] = p
	for _, f := range files {
		for _, decl := range f.Decls {
			switch decl := decl.(type) {
			case *ast.FuncDecl:
				fn := info.Defs[decl.Name].(*types.Func)
				g.nodes[fn] = &graphNode{name: fn.Name(), label: fn.FullName(), pkg: path, body: decl, info: info}
				if decl.Recv != nil {
					g.methods[fn.Name()] = append(g.methods[fn.Name()], fn)
				}
			case *ast.GenDecl:
				for _, spec := range decl.Specs {
					if vs, ok := spec.(*ast.ValueSpec); ok {
						for _, id := range vs.Names {
							if v, ok := info.Defs[id].(*types.Var); ok {
								g.nodes[v] = &graphNode{name: v.Name(), label: path + "." + v.Name(), pkg: path, body: vs, info: info}
							}
						}
					}
				}
			}
		}
	}
	return p, nil
}

// implicit are the methods the standard library may call on a value it is
// handed: encoding/json, encoding, fmt, sort and errors.
var implicit = strings.Fields("MarshalJSON UnmarshalJSON MarshalText UnmarshalText String Error Format GoString Len Less Swap Unwrap Is As")

var errorType = types.Universe.Lookup("error").Type().Underlying().(*types.Interface)

// reach walks from the named report functions and returns each reached
// declaration with the one it was reached from (nil for a root).
func (g *callGraph) reach(t *testing.T, roots ...string) map[*graphNode]*graphNode {
	t.Helper()
	reached := map[*graphNode]*graphNode{}
	var queue []*graphNode
	add := func(obj types.Object, via *graphNode) {
		if fn, ok := obj.(*types.Func); ok {
			obj = fn.Origin()
		}
		n := g.nodes[obj]
		if n == nil || g.stop[n.name] {
			return
		}
		if _, ok := reached[n]; !ok {
			reached[n] = via
			queue = append(queue, n)
		}
	}
	report := g.pkgs[modulePath+"/internal/report"]
	for _, name := range roots {
		obj := report.Scope().Lookup(name)
		if obj == nil {
			t.Fatalf("no root %s", name)
		}
		add(obj, nil)
	}
	handled := map[*types.Named]bool{}
	var handle func(typ types.Type, via *graphNode)
	handle = func(typ types.Type, via *graphNode) {
		switch u := typ.(type) {
		case *types.Pointer:
			handle(u.Elem(), via)
		case *types.Slice:
			handle(u.Elem(), via)
		case *types.Array:
			handle(u.Elem(), via)
		case *types.Map:
			handle(u.Key(), via)
			handle(u.Elem(), via)
		case *types.Alias:
			handle(types.Unalias(u), via)
		case *types.Named:
			if u.Obj().Pkg() == nil || !strings.HasPrefix(u.Obj().Pkg().Path(), modulePath+"/") || handled[u.Origin()] {
				return
			}
			handled[u.Origin()] = true
			for _, ms := range []*types.MethodSet{types.NewMethodSet(u), types.NewMethodSet(types.NewPointer(u))} {
				for i := range ms.Len() {
					if slices.Contains(implicit, ms.At(i).Obj().Name()) {
						add(ms.At(i).Obj(), via)
					}
				}
			}
			handle(u.Underlying(), via)
		case *types.Struct:
			for i := range u.NumFields() {
				handle(u.Field(i).Type(), via)
			}
		}
	}
	for len(queue) > 0 {
		n := queue[0]
		queue = queue[1:]
		ast.Inspect(n.body, func(node ast.Node) bool {
			switch node := node.(type) {
			case *ast.CallExpr:
				// A value handed to an interface: a parameter of interface
				// type (json.Marshal, fmt, sort) or a conversion to one.
				fun := n.info.Types[node.Fun]
				if fun.IsType() {
					if types.IsInterface(fun.Type) && len(node.Args) == 1 {
						handle(n.info.TypeOf(node.Args[0]), n)
					}
					break
				}
				sig, ok := fun.Type.(*types.Signature)
				if !ok {
					break
				}
				for i, arg := range node.Args {
					var param types.Type
					switch {
					case sig.Variadic() && i >= sig.Params().Len()-1:
						param = sig.Params().At(sig.Params().Len() - 1).Type()
						if node.Ellipsis == token.NoPos {
							param = param.(*types.Slice).Elem()
						}
					case i < sig.Params().Len():
						param = sig.Params().At(i).Type()
					}
					if param != nil && types.IsInterface(param) {
						handle(n.info.TypeOf(arg), n)
					}
				}
			case *ast.AssignStmt:
				for i, lhs := range node.Lhs {
					if i < len(node.Rhs) && len(node.Lhs) == len(node.Rhs) && types.IsInterface(n.info.TypeOf(lhs)) {
						handle(n.info.TypeOf(node.Rhs[i]), n)
					}
				}
			case ast.Expr:
				// An error value may leave by a return and be printed or
				// unwrapped anywhere.
				if typ := n.info.TypeOf(node); typ != nil && !types.IsInterface(typ) && (types.Implements(typ, errorType) || types.Implements(types.NewPointer(typ), errorType)) {
					handle(typ, n)
				}
			}
			if id, ok := node.(*ast.Ident); ok {
				switch obj := n.info.Uses[id].(type) {
				case *types.Func:
					add(obj, n)
					if sig, ok := obj.Type().(*types.Signature); ok && sig.Recv() != nil {
						if iface, ok := sig.Recv().Type().Underlying().(*types.Interface); ok {
							for _, m := range g.methods[obj.Name()] {
								recv := m.Type().(*types.Signature).Recv().Type()
								if types.Implements(recv, iface) || types.Implements(types.NewPointer(recv), iface) {
									add(m, n)
								}
							}
						}
					}
				case *types.Var:
					if obj.Pkg() != nil && obj.Parent() == obj.Pkg().Scope() {
						add(obj, n)
					}
				}
			}
			return true
		})
	}
	return reached
}

func chain(reached map[*graphNode]*graphNode, n, via *graphNode) string {
	parts := []string{n.String()}
	for via != nil && len(parts) < 40 {
		parts = append(parts, via.String())
		via = reached[via]
	}
	slices.Reverse(parts)
	return strings.Join(parts, " -> ")
}

// TC-603: read-time validation still refuses what a renderer cannot draw or a
// reader must not trust: a reference to a missing finding, a count that does
// not count its own list, a marker on a finding that cannot carry it, a code
// a closed list does not have.
func TestStoredRevisionsKeepStructuralChecks(t *testing.T) {
	var base storedRevision
	for _, rev := range storedRevisions(t) {
		if rev.name == "builder31/report.json" {
			base = rev
		}
	}
	for name, corrupt := range map[string]func(m map[string]any){
		"priority names a missing finding": func(m map[string]any) {
			s := m["summary"].(map[string]any)
			s["priorities"] = append(s["priorities"].([]any), "missing_finding")
		},
		"unknown status": func(m map[string]any) { m["status"] = "done" },
		"overview count contradicts its list": func(m map[string]any) {
			for _, s := range m["overview"].(map[string]any)["sections"].([]any) {
				if line := s.(map[string]any); line["key"] == SectionGaps {
					line["counts"].(map[string]any)["gaps"] = float64(len(m["gaps"].([]any)) + 1)
				}
			}
		},
		"overview lists a section twice": func(m map[string]any) {
			o := m["overview"].(map[string]any)
			o["sections"] = append(o["sections"].([]any), o["sections"].([]any)[0])
		},
		"overview attention points at no line": func(m map[string]any) {
			o := m["overview"].(map[string]any)
			o["attention"] = append(o["attention"].([]any), map[string]any{"section": "pull_request", "code": "actionable_findings", "count": float64(1)})
		},
		"overview attention counts nothing": func(m map[string]any) {
			o := m["overview"].(map[string]any)
			o["attention"] = append(o["attention"].([]any), map[string]any{"section": SectionGaps, "code": "noted", "count": float64(0)})
		},
		"clean verdict on a partial report": func(m map[string]any) {
			m["status"], m["quality_verdict"] = StatusPartial, VerdictNoActionable
		},
		"opening lists a missing finding": func(m map[string]any) {
			o := m["overview"].(map[string]any)["opening"].(map[string]any)
			o["candidates"] = append(o["candidates"].([]any), "missing_finding")
		},
		"path class on an observation without location": func(m map[string]any) {
			for _, o := range m["observations"].([]any) {
				o := o.(map[string]any)
				if o["location"] == nil {
					o["path_class"] = record.PathTest
					return
				}
			}
			o := m["observations"].([]any)[0].(map[string]any)
			o["location"], o["evidence_state"], o["path_class"] = nil, "unresolved", record.PathTest
		},
		"candidate marker on a tool finding": func(m map[string]any) {
			for _, f := range m["findings"].([]any) {
				f := f.(map[string]any)
				if !strings.HasPrefix(f["id"].(string), "review_") {
					f["limitations"] = append(f["limitations"].([]any), record.LimCandidateNotShipped)
					return
				}
			}
			t.Fatal("no tool finding")
		},
		"triaged count contradicts the groups": func(m map[string]any) {
			d := m["code_review"].(map[string]any)["diagnostic_triage"].(map[string]any)
			d["triaged"], d["interpreted"] = d["triaged"].(float64)+1, float64(0)
		},
		"triage counts more than the diagnostics": func(m map[string]any) {
			d := m["code_review"].(map[string]any)["diagnostic_triage"].(map[string]any)
			d["diagnostics"] = d["triaged"].(float64) + d["interpreted"].(float64) - 1
		},
		"excerpt with a control character": func(m map[string]any) {
			for _, f := range m["findings"].([]any) {
				for _, e := range f.(map[string]any)["evidence"].([]any) {
					if x, ok := e.(map[string]any)["excerpt"].(map[string]any); ok && x != nil {
						x["text"] = x["text"].(string) + "\x1b"
						return
					}
				}
			}
			t.Fatal("no excerpt")
		},
	} {
		t.Run(name, func(t *testing.T) {
			var m map[string]any
			if err := json.Unmarshal(base.body, &m); err != nil {
				t.Fatal(err)
			}
			corrupt(m)
			b, err := json.Marshal(m)
			if err != nil {
				t.Fatal(err)
			}
			_, err = Unmarshal(b)
			if err == nil {
				t.Fatal("read-time validation accepted the corrupted revision")
			}
			t.Log(err)
		})
	}
}

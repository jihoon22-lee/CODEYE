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
		"markdown-summary":           "ef506333a792e16df1937ac14ec80608a978abacbaa0a7f7e04039b15c4b1d25",
		"html-summary":               "0bdc0e680ce6ec52828c4e3852a79f940fb01e389bb331a0881d0f2d208cc71e",
		"markdown-full":              "f3ed8d277b2c392c4fb487d0e48c4a994ebd29e3f083aa5f92549ea9af12cee8",
		"html-full":                  "05a0f67c50901c161258d8a6aaaf54c1682ed5fcd0f918fda25f67787e49fe89",
		"json-code":                  "4109d8fdc79ba3862c279e239e776f47e249449d270d46554de94953ad9330eb",
		"json-code-free":             "550785605954ec34a55fc45676e89209dfea41db9bd4e8098c0d5c788b86c93d",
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
		"json-code":                  "ed6fe1b718869c95dcbe9393b073c3bcd0b5a566aed995a1b9f81ba0ed67cc22",
		"json-code-free":             "a50cfad400f7515f825bccb3d843ddca6b4321c53fb8fae379a34ac1240af24f",
		"markdown-summary-code-free": "f87ea6d7a353ace57ffd8ddc386f28e75015b818be1de10b17d2227b0ce196fc",
		"html-summary-code-free":     "6ff15cd0078ff5fea9d9d1f2970210e13ec4b597ccbe2d4f332dada1604cd674",
		"markdown-full-code-free":    "396fba3fda00414d9a2352ef8b1e73039e186b69ee2c829fdd92a74e00324466",
		"html-full-code-free":        "8978e24d9a90e4b6c6724992f5a00fa3bd05b838d2d9e072a7e7f5ef11c1c0d1",
	},
	"report-shipped-focus.json": {
		"markdown-summary":           "25bf1055979189a07a111411edde2be32451bc638146ff9855e14b3683d3264b",
		"html-summary":               "b886b8c59f0478c6ff920a39f72bdab58c17d5540b5fc8cc82a4005b0e5e947c",
		"markdown-full":              "0c20aa6e5a5ed708616c6c13f263909e36f55cd6d10e6f5ae3a9b8877bc81564",
		"html-full":                  "20e5b91a8e18ff17a315a139ad2d5aa909f707d9e459db2144c681cd158a0fdb",
		"json-code":                  "0bf0cb9950000e7e92a491c93092254a9c283652eab83bff42f6ab5eca90b212",
		"json-code-free":             "bb9e9ec8db52919ffd18f642ec439e948d85d469fc3d9418ab31fe0db00b6dbe",
		"markdown-summary-code-free": "0462114b4b8a86752f0184ddc171dae05c7b57a7928606f7ec5134abfc41466c",
		"html-summary-code-free":     "70e4f6adf5b9d43a0bce4f653ce8e450b9ec1478a416b00cab717573ba3301bc",
		"markdown-full-code-free":    "dc98ea571591f0d63eb6e1a79a0a1d0acc68306bb2b9ef41f9875d538820b82c",
		"html-full-code-free":        "459e4a08310481261bb3f750234d0aa26d2c7c2e6fc4a4016ebd8302544c6a52",
	},
	"report-pull-request.json": {
		"markdown-summary":           "51d39a28fe408be721a7e80c7bf87536d442b85f45e107acf290dc66d32ea9e8",
		"html-summary":               "d36a0a8883333be63e4b3c8b3b989df9b7e10191305909ef6402c7e55d48c7f8",
		"markdown-full":              "a9cc67f4656806377bbb3961772f664ac08deed6c2a16bd7f508cb6c3e0fb04e",
		"html-full":                  "b3c4895ecbf2a8f48ce4502cb06ffe3e2390b67be7e969729caee554ed899795",
		"json-code":                  "1abdfe650afa1557a9ec09740a4f9ccb5db89f279d36d9a296e51b835312c4bd",
		"json-code-free":             "5a2af4ce7622dd23175957654d2d6a4cadc84abd33ebbb3e0e118dc7b83848af",
		"markdown-summary-code-free": "8fb4b8dd07b6b3e7f59fda456fc616ba5336df4a69e565bee759aeb650c4582e",
		"html-summary-code-free":     "fdffff6ec09470356703ccf657886d7cd2cb63c2aae5e1b1a033e9ea2e6981fc",
		"markdown-full-code-free":    "fb0c03d0393fcae7393331b16cbf42ebdad064b17acc053f97509d5c0de3b323",
		"html-full-code-free":        "28f848e351b6abcceb66915f266d57deaf1e4ec9fc1d5497fef7fef6d85aa7ba",
	},
}

// testdata/builder32 holds the examples as builder 32 published them (the
// examples of the release before the pull-request change scope, and its
// report of two scopes' findings folded into one).
// builder32Outputs are what this release renders for them.
var builder32Outputs = map[string]map[string]string{
	"report.json": {
		"markdown-summary":           "ef506333a792e16df1937ac14ec80608a978abacbaa0a7f7e04039b15c4b1d25",
		"html-summary":               "0bdc0e680ce6ec52828c4e3852a79f940fb01e389bb331a0881d0f2d208cc71e",
		"markdown-full":              "f3ed8d277b2c392c4fb487d0e48c4a994ebd29e3f083aa5f92549ea9af12cee8",
		"html-full":                  "05a0f67c50901c161258d8a6aaaf54c1682ed5fcd0f918fda25f67787e49fe89",
		"json-code":                  "f3d0690d26d297d178dbf302ac9e6d7d96381ab7392351d9a0fe3e7b87766f1c",
		"json-code-free":             "4a376265a0c965e59745987fb8187d669dbf21762c4f2003b0c6962b7a7d1094",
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
		"json-code":                  "ca7c1050798b7a4588298a27a86bf556f3e9740bb7e0c22f4d96fd254be28202",
		"json-code-free":             "11213a8b85493ffa76d38427925fba35ec1211435514c4434b063bb3c25a6c81",
		"markdown-summary-code-free": "f87ea6d7a353ace57ffd8ddc386f28e75015b818be1de10b17d2227b0ce196fc",
		"html-summary-code-free":     "6ff15cd0078ff5fea9d9d1f2970210e13ec4b597ccbe2d4f332dada1604cd674",
		"markdown-full-code-free":    "396fba3fda00414d9a2352ef8b1e73039e186b69ee2c829fdd92a74e00324466",
		"html-full-code-free":        "8978e24d9a90e4b6c6724992f5a00fa3bd05b838d2d9e072a7e7f5ef11c1c0d1",
	},
	"report-pull-request.json": {
		"markdown-summary":           "2dc1274fe5f2404e935913915a6976f7991b27e3b0f511da48aca43dc97addff",
		"html-summary":               "f9f02db0a0e7c3e543676e89c9177f2b6a4863a7d066e4c42787e6c33234f068",
		"markdown-full":              "b4e5c95301d8a5432ea50e8b045c67a39bbd6d653d9e13783577c0ce6d15172b",
		"html-full":                  "b234f5dfee2263489e790cf6e575c2b252617031ca7fecb8d004f828d6f0e1c7",
		"json-code":                  "bdbe8a072ae03b09007be8f8fc55cb35995ce7eaf432f79298f492884f9c293a",
		"json-code-free":             "a4a76d11a459d8b0d086a7546b003c2df245d7beb240c5e8993f4e99b9147a54",
		"markdown-summary-code-free": "06f016b7627c82f92b598e564a6b6f8750515f82d9e152e2157b92b674583b23",
		"html-summary-code-free":     "a4acabdf9bdc64fdde40a2f26ec3f0e22950fe02faa674f1175f4bc5bc2798e9",
		"markdown-full-code-free":    "18d50a1c52eec542ca1f25ae6c85e9d9d9a5958f62fb1f2da5fbcf49e5bd5fc5",
		"html-full-code-free":        "993c0b23c2c5f0434f96450e4abe017bee985c9e869c84e0a4dc7d9ff636d57e",
	},
	"report-folded.json": {
		"markdown-summary":           "912af4be0ce586b89e44439bc4004a9e0a0ef12fa12f08301566295253d69f92",
		"html-summary":               "3fb2d8be5fe0a1d8f12ea7035e15a5efac0f6b00ec4ab572baed67eb7166520c",
		"markdown-full":              "ebd08c23c22143143c22314c6e38e20da553d92517a3e55357b266b452a54526",
		"html-full":                  "4736cc9b091af0d642eb406d901c6641d130d42389a71fcecc7874da8773b8ec",
		"json-code":                  "585e95f6068f8201c7de9c97ed7c26ab139d82b56da432753baf0165465556be",
		"json-code-free":             "43c7f1709924715d3d8b181b1814ff8bc4c610c77cf4b4af079db3cc1f214986",
		"markdown-summary-code-free": "0247e71ac93a2501a3c3e988a2cf974903c3a9bb8b2c6a93491661b4709f9c93",
		"html-summary-code-free":     "5513a71f8b447fb1f29c646e1e5dff66209b935e213a205a672d1ad9d47e1786",
		"markdown-full-code-free":    "8e276836415b02557d99fe7457c9f36bd965660effcb08c930a245614dc1bd93",
		"html-full-code-free":        "4273df9c6a8b0e93f0dbe1b36f3b9ad2ddf3b10f9570ae8e09d50dd3d4209def",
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
		"markdown-summary":           "d01757cb0c66a32f5bf0cf789d5896e4917a9ce98d08ae684f098fd1c92bf60d",
		"html-summary":               "8d2453f632d93daccab96eb1e3fcb4c70dbc1b765d071c5f0521f048e88dc0dc",
		"markdown-full":              "3387efe53e84cefebc1d97ed9fdc0b8c3e7f68a681f5d8ae24cffa102a05f88a",
		"html-full":                  "d09ea7e97c6f1b37d12258dc79033d2fada60db3c190acfc890df8471d889b9b",
		"json-code":                  "9bd575d2345f8c91af6a00afed3a23b938b3cb93a240d60d11431ff1dd84ed33",
		"json-code-free":             "b6656fbfe05a7598e4c791e9951a5f122258d1f3f04d59d5291e8fd97410d5ed",
		"markdown-summary-code-free": "5a251441f3d8d65d7ea1a1681da3ef56ef20c461b9fb00d4b20720e7cfdb8460",
		"html-summary-code-free":     "d8d37e3065ec05dd38025f1ad992931e2c2aba1bebff3b866f31d1e67ccbec6e",
		"markdown-full-code-free":    "511f85fa10e63d73233ad969aad91159583083fe50eeed3a87bfa99b7a557cee",
		"html-full-code-free":        "5e5f3a87679411fe67c7e215f410fe6373134dbfca25baca5d4bab611f149902",
	},
}

var builder23Outputs = map[string]map[string]string{
	"report.json": {
		"markdown-summary":           "ad9ef5270dd1a4cdeb07c082370bff72981a846aa096b05ed330f8bad0ed39ff",
		"html-summary":               "ace24af5d4135acdb33bdc252455d9590929042efeb668a1967c8c719f0f92ee",
		"markdown-full":              "2d90ce7c199952eb0d0c95670b65d874d11c449e5b847094732157b0c4190c05",
		"html-full":                  "3a0caeb262bd016fc5f0f9c2e4f3a3b86b86e137ebb188966a0b8c967aec079b",
		"json-code":                  "d36b224fdb46a0cd2b3a81afa82d2f65441bdf57d15f410e717975a55ecc73aa",
		"json-code-free":             "7b741a6266a035515b40b1d989469fa5714f4b9616ff7fdaaa89c5d81b87cfbc",
		"markdown-summary-code-free": "07a1295402b4b444be5ebb1c852b9d5a308dffdac456cd96460732a572a09523",
		"html-summary-code-free":     "01467d778fec90539bacea840cbed6c135129e02d73731ce7f30113787747408",
		"markdown-full-code-free":    "cc7fe266bca3ee843a95a5a4a25203302b57b16325e421e97633e8cff4ac9926",
		"html-full-code-free":        "a6ae96ab30c671066ce4520914aa56e89e19b7ffdbfd87dc10097cad08058fa1",
	},
	"report-slices.json": {
		"markdown-summary":           "5f0fa030fcb86e9e214870ecc8e063b545a4d54bc404ec4d585f28d4e24d3b97",
		"html-summary":               "48ee917883dc710ba82383a16ed6c7c816a57f49a957bad7063777dc1b1141e1",
		"markdown-full":              "291d379a0f46774a463baba1f324a10082af37f53dd37be9d07e299345a9e726",
		"html-full":                  "10ef284899a3aef0fde925c45348b393daf9508c4da576bb9b90c9559fd1b360",
		"json-code":                  "024643d4642697061809ba749d55221658fbf9a378f4ae3a3bf497834cf3362e",
		"json-code-free":             "4fbfec3c8990e7779578eb75969f3a4fb37b1fb0b77e7009374cb334d06683b8",
		"markdown-summary-code-free": "69fe743cf4ac70b609695def7f7ae2dc494a8ccccfd369d62c5bb3fb020f2206",
		"html-summary-code-free":     "b358556746ed35e38ebec39d5b8ef629127d33685f8d569b786b48227123e999",
		"markdown-full-code-free":    "e4b2387139697640922a1552604e7a82eaa753b43c184d9347af9d7e654fab28",
		"html-full-code-free":        "a3d362daf04fc21879be421117aa0459273eef198203bf3e11584eac40b3217a",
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

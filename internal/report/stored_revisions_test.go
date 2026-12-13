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
		"markdown-summary":           "ce663388b724871083c8f5104b89bf71bb01269c306d6881ca9c35b814a82495",
		"html-summary":               "e645971fdece3f2c0a8b6d5ea3a2fa00950bf0af2f5c7ea3187c9b750b0cba4e",
		"markdown-full":              "f5a9e003374065c2332446cd754d408e97c5f6d903c2bf631558d23ae19f4f33",
		"html-full":                  "4e4834b1fe1e79693f3d69976c85e26b5014f6f169a9b418e3bcc8bfe7ad45b1",
		"json-code":                  "4109d8fdc79ba3862c279e239e776f47e249449d270d46554de94953ad9330eb",
		"json-code-free":             "550785605954ec34a55fc45676e89209dfea41db9bd4e8098c0d5c788b86c93d",
		"markdown-summary-code-free": "96209f2ae25d39ff97b90258c66ea0b972783a8412d6e85c83aa06eb6683eb1e",
		"html-summary-code-free":     "534d2a3436cc898474917540347c39834333bbf622e330a145e0420b672f2b3b",
		"markdown-full-code-free":    "4b5efb8e40aaba0970f4008de119e341960eeb74b0149731064862fa8b280cea",
		"html-full-code-free":        "cdfa2516e33543a99aeea7bb8945c7a9228dfb3e403189968c9cb97d0cefd708",
	},
	"report-slices.json": {
		"markdown-summary":           "d2ec326dba498ce6c023afea209aa88385d3a315ba7ed2fc461c834bcfef52c8",
		"html-summary":               "8a8e603c5b2d2922bf2bac7007b40db7655d291f3f2661d6866ed3790d78ed82",
		"markdown-full":              "cc74537b556adb4f767bede35e9d5e32abfece3cef295afe90531b8988809161",
		"html-full":                  "7172aa3e9e5d18bbdd95eaf4d38e4f408198c9a76cb15a126ff840caa7ce5c88",
		"json-code":                  "ed6fe1b718869c95dcbe9393b073c3bcd0b5a566aed995a1b9f81ba0ed67cc22",
		"json-code-free":             "a50cfad400f7515f825bccb3d843ddca6b4321c53fb8fae379a34ac1240af24f",
		"markdown-summary-code-free": "8fce686e79da0fdd1e8020055ff9a8229273b67c23782a84272bac74969cbc41",
		"html-summary-code-free":     "f1fe098a641429a8413c62cc1f41707bb9cf77a514a067be1772ab3bae56ada7",
		"markdown-full-code-free":    "ce394daaf1e243d30bf38c19e786595694b08c4ea4a52ea850da1487f88e76c7",
		"html-full-code-free":        "8c7c37c271680ead8e383fbba623ffdbce8467b0f85af367d63779fb8293081e",
	},
	"report-shipped-focus.json": {
		"markdown-summary":           "9984dcca927524e374316e61a89d4ff8c07735191b32918b35b7c27b5b12ff8e",
		"html-summary":               "d5e988119a4cfa0cb780051980c005350c720ffb290d85667fdfb6a3a3f34067",
		"markdown-full":              "50b7a3ddbec590dbffd534b18dcc50ecaaafd5c90125de19bc918106c14b8e12",
		"html-full":                  "9cdbbd1cfad76a5bef05c83ad20fa4ed7528e0657fd9231e0846225b2c1f3e6c",
		"json-code":                  "0bf0cb9950000e7e92a491c93092254a9c283652eab83bff42f6ab5eca90b212",
		"json-code-free":             "bb9e9ec8db52919ffd18f642ec439e948d85d469fc3d9418ab31fe0db00b6dbe",
		"markdown-summary-code-free": "f62000c242c666fb386e0717cb9f3bee35355ffea665faa1d808677244440a6f",
		"html-summary-code-free":     "4a0aa59382a14a13ab0ebec1da391b38a003c5f2e94a244f7248ada1f239534b",
		"markdown-full-code-free":    "ff11a79195874cae612b1c2a57a7c8f4fc397386856830aa38cc7b16debe39e0",
		"html-full-code-free":        "5315a05c9ebc600d86f650ec7784df115a3505b4e12dce6d8d7ee5d580e0ff79",
	},
	"report-pull-request.json": {
		"markdown-summary":           "a0014fad41cee68a821edfb16a64e6ba110bcbb749d84be2525cca4c90e2b5a0",
		"html-summary":               "c1b3ac1e1d9fc2b3cd3c044ad8eec289b815f951e9a15ea08f6690b1c7ff9df3",
		"markdown-full":              "05c002f47cdebed5f7c2e88fe8b059ad4f5ca108957dde5fcf964cbfeb41c76a",
		"html-full":                  "c3fffd749b71033f0a509188fd34315f62a155eb9ac97256396e1c0f5bf1997c",
		"json-code":                  "1abdfe650afa1557a9ec09740a4f9ccb5db89f279d36d9a296e51b835312c4bd",
		"json-code-free":             "5a2af4ce7622dd23175957654d2d6a4cadc84abd33ebbb3e0e118dc7b83848af",
		"markdown-summary-code-free": "4b146f313d2dd1ec3b276e20665dbf2be8f93b91b6420d446d43e9488eb6b4f8",
		"html-summary-code-free":     "34d806e7d9b41707aca147bc0aab2b778d5089f74ef1b7307844e306b0e469bc",
		"markdown-full-code-free":    "4997c312443ad2a16ba7cc035eff9d4f99b58ae0af82cfa1738c7b1c644a9f49",
		"html-full-code-free":        "141a04394921b77c4fe8c8acbe9b6f832b0088c298dcae16055fa138731f2288",
	},
}

// testdata/builder32 holds the examples as builder 32 published them (the
// examples of the release before the pull-request change scope, and its
// report of two scopes' findings folded into one).
// builder32Outputs are what this release renders for them.
var builder32Outputs = map[string]map[string]string{
	"report.json": {
		"markdown-summary":           "ce663388b724871083c8f5104b89bf71bb01269c306d6881ca9c35b814a82495",
		"html-summary":               "e645971fdece3f2c0a8b6d5ea3a2fa00950bf0af2f5c7ea3187c9b750b0cba4e",
		"markdown-full":              "f5a9e003374065c2332446cd754d408e97c5f6d903c2bf631558d23ae19f4f33",
		"html-full":                  "4e4834b1fe1e79693f3d69976c85e26b5014f6f169a9b418e3bcc8bfe7ad45b1",
		"json-code":                  "f3d0690d26d297d178dbf302ac9e6d7d96381ab7392351d9a0fe3e7b87766f1c",
		"json-code-free":             "4a376265a0c965e59745987fb8187d669dbf21762c4f2003b0c6962b7a7d1094",
		"markdown-summary-code-free": "96209f2ae25d39ff97b90258c66ea0b972783a8412d6e85c83aa06eb6683eb1e",
		"html-summary-code-free":     "534d2a3436cc898474917540347c39834333bbf622e330a145e0420b672f2b3b",
		"markdown-full-code-free":    "4b5efb8e40aaba0970f4008de119e341960eeb74b0149731064862fa8b280cea",
		"html-full-code-free":        "cdfa2516e33543a99aeea7bb8945c7a9228dfb3e403189968c9cb97d0cefd708",
	},
	"report-slices.json": {
		"markdown-summary":           "d2ec326dba498ce6c023afea209aa88385d3a315ba7ed2fc461c834bcfef52c8",
		"html-summary":               "8a8e603c5b2d2922bf2bac7007b40db7655d291f3f2661d6866ed3790d78ed82",
		"markdown-full":              "cc74537b556adb4f767bede35e9d5e32abfece3cef295afe90531b8988809161",
		"html-full":                  "7172aa3e9e5d18bbdd95eaf4d38e4f408198c9a76cb15a126ff840caa7ce5c88",
		"json-code":                  "ca7c1050798b7a4588298a27a86bf556f3e9740bb7e0c22f4d96fd254be28202",
		"json-code-free":             "11213a8b85493ffa76d38427925fba35ec1211435514c4434b063bb3c25a6c81",
		"markdown-summary-code-free": "8fce686e79da0fdd1e8020055ff9a8229273b67c23782a84272bac74969cbc41",
		"html-summary-code-free":     "f1fe098a641429a8413c62cc1f41707bb9cf77a514a067be1772ab3bae56ada7",
		"markdown-full-code-free":    "ce394daaf1e243d30bf38c19e786595694b08c4ea4a52ea850da1487f88e76c7",
		"html-full-code-free":        "8c7c37c271680ead8e383fbba623ffdbce8467b0f85af367d63779fb8293081e",
	},
	"report-pull-request.json": {
		"markdown-summary":           "5d5cd3b26269db005485ee76f6bd362007b124e45e90aea8f39bee343d080862",
		"html-summary":               "1dadd8053927d0e59a62223432e65335790670bb894f15bcb59dc28a2e2446e7",
		"markdown-full":              "e4b747570e01f6c46b85fefff998ab7e8561ec3d0863e3cf59a8a23fb5087ad4",
		"html-full":                  "0c17f44a4c580c7e11fb41492009bbb2db67b6353cb32ae9bbefb6949b5a8671",
		"json-code":                  "bdbe8a072ae03b09007be8f8fc55cb35995ce7eaf432f79298f492884f9c293a",
		"json-code-free":             "a4a76d11a459d8b0d086a7546b003c2df245d7beb240c5e8993f4e99b9147a54",
		"markdown-summary-code-free": "9a8824a2db65171ec41526c83504076d52485f97d15e2b5c35e4826f96e1d3ef",
		"html-summary-code-free":     "a1dbc3bbffda0dba9f024e4cafffbc30171c077a0b8a6c53f29c4c4b40f4c4f1",
		"markdown-full-code-free":    "1bda3a800e870e14c9ce31172af0eb7eb76f853fda839bfbbf230e5568a0936a",
		"html-full-code-free":        "19d0cdcfd61b384d0889c414754220a48126a621b5f960f23810421bc5dc8aab",
	},
	"report-folded.json": {
		"markdown-summary":           "d80d809818ccd9610723a728f7e41ef4a0986b3e9f6f1ab43a2ae4b0e2bff0c0",
		"html-summary":               "7ad0ce98d435b8cf4a45918ee7e67df24bb0a491f22eb1fd63af034e98a7c561",
		"markdown-full":              "f4f043f197a13fe8293b88cd62d83947074174c0013820ef93dc77ac317efd6d",
		"html-full":                  "26501b0dcccabe311fb5a191cbfe10c632e30cad38f172afc1701c7a540150b4",
		"json-code":                  "585e95f6068f8201c7de9c97ed7c26ab139d82b56da432753baf0165465556be",
		"json-code-free":             "43c7f1709924715d3d8b181b1814ff8bc4c610c77cf4b4af079db3cc1f214986",
		"markdown-summary-code-free": "bc4b87fd20ee98812a4848f611ab9e1229180b880f99efa37a98543fe8ef9883",
		"html-summary-code-free":     "4f7a0449bbd6173b168f4b4d3b06712d121b58fcf3a22c95767f3d9066a8a22e",
		"markdown-full-code-free":    "b1faa9086c5917e0f6d1d9b86f7edc0130aa9fa3eb275eb7a6da64ec9a2da76a",
		"html-full-code-free":        "5ffb37a766ff6990a22e447cbafd7b96104fd4f34c9d89590bdf69a632641329",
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
		"markdown-summary":           "a60b3f54219e733dfdc89feac863920519ac5f4c9d5ba18e1e57e53f377a2700",
		"html-summary":               "0fca3e94a0454c347727e557ea847ea721a83b8e91f0a27e21af2dd21440194e",
		"markdown-full":              "13fbe252f1a7114639e56b42ffaf004cd42be75afccc98670323042eb7ae3056",
		"html-full":                  "aec1e6f67bc4284fbfc18d5c7c1ab1107a79bd9841234b183cce42670d9be8b1",
		"json-code":                  "9bd575d2345f8c91af6a00afed3a23b938b3cb93a240d60d11431ff1dd84ed33",
		"json-code-free":             "b6656fbfe05a7598e4c791e9951a5f122258d1f3f04d59d5291e8fd97410d5ed",
		"markdown-summary-code-free": "c6fc324cd8d31fe2675ea3415a3d1352dffc595d27b951c038fbb797fa05ba5a",
		"html-summary-code-free":     "ab30423d7c27190e412f2461c33c9839154616c4730d7e98ef8f60f9d7147703",
		"markdown-full-code-free":    "d679259789b135bfd57e96f9c2fbf5eca4710f34e303c72ef98a27d176216b20",
		"html-full-code-free":        "a286fa694d3453720384b9cc2833539d9a3d589c588c9044a092b9b26b4bdef0",
	},
}

var builder23Outputs = map[string]map[string]string{
	"report.json": {
		"markdown-summary":           "6ed997ccf41976b9bf95ea47219177fd27dcc66e20623d16cc241b5e466e8528",
		"html-summary":               "8c7c8ced584f71f13a83ebefce7c710c96d6fcea47c7855e75b9c2bf1c0a5e8e",
		"markdown-full":              "8b4f8e7b5ee0e918d2d7ecbbf2db3675edbc703389c059a774d03f48fd786b65",
		"html-full":                  "ed07ffd88e2ca536f82cd52957719f04b73f4dab44d47338c509da33b7ebf5e9",
		"json-code":                  "d36b224fdb46a0cd2b3a81afa82d2f65441bdf57d15f410e717975a55ecc73aa",
		"json-code-free":             "7b741a6266a035515b40b1d989469fa5714f4b9616ff7fdaaa89c5d81b87cfbc",
		"markdown-summary-code-free": "b929414375930b5ac1a2a4313147a281af4019aff32c99ec29f08ca7f0e50d31",
		"html-summary-code-free":     "7953f40ca90c1c5fc26ea1d33daa29cc06b9290a90fd8cc7f56d0f8f5202ef54",
		"markdown-full-code-free":    "39beb13a6ffd082cd4f19fde98eb85f3857a72061e699937f30055d44e64c3f5",
		"html-full-code-free":        "6ed6eedca7d10191712eb469318422952cb75da2e6d8a150c634806cee5cdba6",
	},
	"report-slices.json": {
		"markdown-summary":           "967a99e9358099c25af94ce68829a1de4c82e78c22cf23023f4fc647c17c8c94",
		"html-summary":               "a4d2a8b3c44ccd5021d1c9fa95c76bf18a236c45a0369a74f05b311ff6675c8e",
		"markdown-full":              "0d21c1095f0c20b49ec114a76fb0b646610f6f3910ce6ed0e1e85086c37d3381",
		"html-full":                  "5e2b87872d40531f3645c63c2c364ae53818284033832fcf62776fe1bcdde52a",
		"json-code":                  "024643d4642697061809ba749d55221658fbf9a378f4ae3a3bf497834cf3362e",
		"json-code-free":             "4fbfec3c8990e7779578eb75969f3a4fb37b1fb0b77e7009374cb334d06683b8",
		"markdown-summary-code-free": "25db3917aa4cd264828bdff8aaecaa5ae7634b057448f5c697a267e5cdbaea09",
		"html-summary-code-free":     "268b167c685c86ef0414f5e3ac2e0b66a86d8547ac7a3970830f417d2b717532",
		"markdown-full-code-free":    "ef5e92faaa0989fb3df0c95b6e201cde38192c423badfade352cce48d6a9f668",
		"html-full-code-free":        "7b472ca21ddb029543fb6f2e5d7c0fea12d24683f12c47baa40614143676e43b",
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

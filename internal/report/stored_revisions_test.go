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
		"markdown-summary":           "623c42328e22684f2503fdaa4614195c90102dafeb9115e545e661abf068cf6c",
		"html-summary":               "dc040c779dc513dbf6705eb36f6716796318ff0595d4b8ae203cc919a55da3d8",
		"markdown-full":              "d368edfe9ad1349806208e0e558afc4a6b9264c7436bdb2f4e346f6ca9119dd7",
		"html-full":                  "c536f4f5919674876f182d262e9d25da37fb9103717f3b9b6ed5a700d9a6b708",
		"json-code":                  "4109d8fdc79ba3862c279e239e776f47e249449d270d46554de94953ad9330eb",
		"json-code-free":             "550785605954ec34a55fc45676e89209dfea41db9bd4e8098c0d5c788b86c93d",
		"markdown-summary-code-free": "ea691f82517eacfca18d7512fd800497a08c4a20803f38984eec6d706a57f271",
		"html-summary-code-free":     "a7c0310ec48f4774408452f481ed2481ede15c4fd888ea968f2eae8884999034",
		"markdown-full-code-free":    "c917741cdde2a49f85a54b274c102d46027bec0c295e16f5eff6acba05f28a1e",
		"html-full-code-free":        "0f786422b708dedc7dd5eaddcbee9364f726c67f19e3e1197c450c4bbc1815ce",
	},
	"report-slices.json": {
		"markdown-summary":           "aba3373e7bdb1621d5dba8c58340702ee6cfad663612d1da2cb3cb7bef450d60",
		"html-summary":               "b288c083782bbbccda17b1932b03f012a0e377c70a2a6e9d496793ebe1d55284",
		"markdown-full":              "bebb33bf09be6583d94e008184a977c94803882306b36563ad64d4eacb419e0a",
		"html-full":                  "8d8dae0bf6401d6975ff69acad01d4d8c78200b76d4eb8552c5d82793021d515",
		"json-code":                  "ed6fe1b718869c95dcbe9393b073c3bcd0b5a566aed995a1b9f81ba0ed67cc22",
		"json-code-free":             "a50cfad400f7515f825bccb3d843ddca6b4321c53fb8fae379a34ac1240af24f",
		"markdown-summary-code-free": "6d95434a61d72285e54020adb804b21720ff9447517a475ba53c8a590eeac5ad",
		"html-summary-code-free":     "6501e0626d4e015e0e10d17c77bfbdb23e83a1e8947b30463632ab1c470ef1c3",
		"markdown-full-code-free":    "3e812a224454172685db15848d922c26620c8abf3184cb8eef4a18d0b844b59e",
		"html-full-code-free":        "bce341d861682b81359f5b9d47bd764c55e87af7fde9663e7aede7ae9d926c7b",
	},
	"report-shipped-focus.json": {
		"markdown-summary":           "2faac7b13e87e2de663a160092fe2e1655b0b12ed5e0d7570a9a0c4641709279",
		"html-summary":               "f5e14ff2c7169fd8c21b7c02ec3dfb3861def796c5d2ed4898d1aae633c54d59",
		"markdown-full":              "0da811b949c06904607832dc346268875e377c38c1dc565947909ac776b8503a",
		"html-full":                  "c8c723dc8ea722bd7284d77606a5c988efc1bc057a420387305617f4952b2cfb",
		"json-code":                  "0bf0cb9950000e7e92a491c93092254a9c283652eab83bff42f6ab5eca90b212",
		"json-code-free":             "bb9e9ec8db52919ffd18f642ec439e948d85d469fc3d9418ab31fe0db00b6dbe",
		"markdown-summary-code-free": "eeac9687c0bd49e85971521837485fdaa915c7d092ec6480542b3f17513e1f90",
		"html-summary-code-free":     "dfc005143cc73460eeadf1e5cc57e7db2adbeffab4c79c5e97d5b7a311a15a8f",
		"markdown-full-code-free":    "8edda11d6142258bc27c9d44dba8243c9ba6cbad51d7fc459a3583767d58909a",
		"html-full-code-free":        "6bebff2c87365aa641b90a6767f48c121399c67c371a6795a8bff98d81ce3d25",
	},
	"report-pull-request.json": {
		"markdown-summary":           "791babda2579e266606a0b376865bf831b3bd85095feac5df0a3dc1d2d740174",
		"html-summary":               "57b23e956dabe28cae6290854e273b9d1704c0351541349560325d88be836087",
		"markdown-full":              "b994112d73917131045945a00b808865221e5077b768ea1d7ec7b7b0304ab6e5",
		"html-full":                  "0974ec85af27aa1cc364376d922f036bc3bab94a3c67001bee06da0f42262e32",
		"json-code":                  "1abdfe650afa1557a9ec09740a4f9ccb5db89f279d36d9a296e51b835312c4bd",
		"json-code-free":             "5a2af4ce7622dd23175957654d2d6a4cadc84abd33ebbb3e0e118dc7b83848af",
		"markdown-summary-code-free": "53a983a980b96b1ac406b2a9cb2ac1fa241a4a7b865735e0e84553621d2aacd5",
		"html-summary-code-free":     "9d51034b196f03dcd1fabef48e95fb61df1bcf45ea50006323fb3bdd78834234",
		"markdown-full-code-free":    "51b0c6d827e50ab52f7d4fa39e8d52495f5513ea9b97304ebde207d9e0838798",
		"html-full-code-free":        "29360730960d877e05f31494eb713441c6ea6700d1658fbac011800e23f4805d",
	},
}

// testdata/builder32 holds the examples as builder 32 published them (the
// examples of the release before the pull-request change scope, and its
// report of two scopes' findings folded into one).
// builder32Outputs are what this release renders for them.
var builder32Outputs = map[string]map[string]string{
	"report.json": {
		"markdown-summary":           "623c42328e22684f2503fdaa4614195c90102dafeb9115e545e661abf068cf6c",
		"html-summary":               "dc040c779dc513dbf6705eb36f6716796318ff0595d4b8ae203cc919a55da3d8",
		"markdown-full":              "d368edfe9ad1349806208e0e558afc4a6b9264c7436bdb2f4e346f6ca9119dd7",
		"html-full":                  "c536f4f5919674876f182d262e9d25da37fb9103717f3b9b6ed5a700d9a6b708",
		"json-code":                  "f3d0690d26d297d178dbf302ac9e6d7d96381ab7392351d9a0fe3e7b87766f1c",
		"json-code-free":             "4a376265a0c965e59745987fb8187d669dbf21762c4f2003b0c6962b7a7d1094",
		"markdown-summary-code-free": "ea691f82517eacfca18d7512fd800497a08c4a20803f38984eec6d706a57f271",
		"html-summary-code-free":     "a7c0310ec48f4774408452f481ed2481ede15c4fd888ea968f2eae8884999034",
		"markdown-full-code-free":    "c917741cdde2a49f85a54b274c102d46027bec0c295e16f5eff6acba05f28a1e",
		"html-full-code-free":        "0f786422b708dedc7dd5eaddcbee9364f726c67f19e3e1197c450c4bbc1815ce",
	},
	"report-slices.json": {
		"markdown-summary":           "aba3373e7bdb1621d5dba8c58340702ee6cfad663612d1da2cb3cb7bef450d60",
		"html-summary":               "b288c083782bbbccda17b1932b03f012a0e377c70a2a6e9d496793ebe1d55284",
		"markdown-full":              "bebb33bf09be6583d94e008184a977c94803882306b36563ad64d4eacb419e0a",
		"html-full":                  "8d8dae0bf6401d6975ff69acad01d4d8c78200b76d4eb8552c5d82793021d515",
		"json-code":                  "ca7c1050798b7a4588298a27a86bf556f3e9740bb7e0c22f4d96fd254be28202",
		"json-code-free":             "11213a8b85493ffa76d38427925fba35ec1211435514c4434b063bb3c25a6c81",
		"markdown-summary-code-free": "6d95434a61d72285e54020adb804b21720ff9447517a475ba53c8a590eeac5ad",
		"html-summary-code-free":     "6501e0626d4e015e0e10d17c77bfbdb23e83a1e8947b30463632ab1c470ef1c3",
		"markdown-full-code-free":    "3e812a224454172685db15848d922c26620c8abf3184cb8eef4a18d0b844b59e",
		"html-full-code-free":        "bce341d861682b81359f5b9d47bd764c55e87af7fde9663e7aede7ae9d926c7b",
	},
	"report-pull-request.json": {
		"markdown-summary":           "32ea57814ddaf3d5b11afaae29c39b01547c6d3e3b55843e3017bc168172fd3f",
		"html-summary":               "9747380bf62dcd6be998a35fc15b5e12c4bebed4de3f2ba708f64f23dd971e5b",
		"markdown-full":              "959e02f977bdb41ad05cd27fc2a84d384f393d38f70e11d6ec6496e842e9c8fe",
		"html-full":                  "752b03215afc3ce8b996ba5927f14e3f49fa3178e2899378134cd5981087762b",
		"json-code":                  "bdbe8a072ae03b09007be8f8fc55cb35995ce7eaf432f79298f492884f9c293a",
		"json-code-free":             "a4a76d11a459d8b0d086a7546b003c2df245d7beb240c5e8993f4e99b9147a54",
		"markdown-summary-code-free": "b283e84f9c749b82780586a7c9ff7e1117a9b6b2f67a528ba6b407619e9c8761",
		"html-summary-code-free":     "d248195e0944b6c44988d122436e7e7bb0b3690c57780f3ecb360396ada2559d",
		"markdown-full-code-free":    "0633bbf35aa89a17b8c84cbbde799895f2b5d0544d852b68d454f51fdc4f4222",
		"html-full-code-free":        "1526e560a6d46f73f8cf8dafc490340ba926507fde980731a0230a9cde099c75",
	},
	"report-folded.json": {
		"markdown-summary":           "072233e9b94cf3136c22255da88cd4611510be0c325ccc0feeb444eb8e68d613",
		"html-summary":               "63e286160b65f3db25950660d3ae8205abd0318a37884d62a856596525a35bef",
		"markdown-full":              "2c9ec6044461c10982f3b4a066282ba951e4a7ef7f2ec9b56602d927293cb24c",
		"html-full":                  "7a70a5b141606421f31aaa648f168c18620f6247f1ad472d2f076436b25bc23c",
		"json-code":                  "585e95f6068f8201c7de9c97ed7c26ab139d82b56da432753baf0165465556be",
		"json-code-free":             "43c7f1709924715d3d8b181b1814ff8bc4c610c77cf4b4af079db3cc1f214986",
		"markdown-summary-code-free": "006b7332735eee64c822185076b67e6156b2bc3262c7fd452569ac2a46e6505f",
		"html-summary-code-free":     "8251adc571926d9584b7ea7b1136ab34a83625df3132f9e9efe06799428843bb",
		"markdown-full-code-free":    "57a9f73fb315ccbb16e91a6947a7705aca334f08c49dcea813a0e4e3f7c304cc",
		"html-full-code-free":        "e5d211822b78c3239c18e3646d5c57fb011c60948d907205a649e1523669dbf3",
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
		"markdown-summary":           "5a88869572466911e268cadff303411a709502d2b516abeefc7ce1a1b5970a74",
		"html-summary":               "03e44c00198fda34dbd79307771da66411fc87b84e81296b8d7000b589bdaab9",
		"markdown-full":              "c7530255dd6b0391d9105902028c898287ce10f2e6dc8cab88640aa3fca73ec7",
		"html-full":                  "c7eccb77bb3111f790ec1368c27f6d7a17a2b25ac862f997a8bb08919ef9b069",
		"json-code":                  "9bd575d2345f8c91af6a00afed3a23b938b3cb93a240d60d11431ff1dd84ed33",
		"json-code-free":             "b6656fbfe05a7598e4c791e9951a5f122258d1f3f04d59d5291e8fd97410d5ed",
		"markdown-summary-code-free": "9576a9dc14164f9ad068f6cbc75123841bad076a1794d419407601a38300c591",
		"html-summary-code-free":     "94a38438f8041a0ebc065321c7a3772ea985f13cb26784a910c4d0178f22530e",
		"markdown-full-code-free":    "3ba11671849c0069f9dfbb448a4474ed2aa0c0b11703d4ccb0d1141f02436fb2",
		"html-full-code-free":        "44c46c60337e4263de2c89a4538fe0254d364c3430320f1c08cc343a0127e78b",
	},
}

var builder23Outputs = map[string]map[string]string{
	"report.json": {
		"markdown-summary":           "1dc2b33cb1d13baded8afd7150f96f1b04fb17873d233282e0af578fc53e5289",
		"html-summary":               "60b6888d32fc4de8ce143a35dc01d455d0ffc86f5aa770e28c26e99bfe801eb7",
		"markdown-full":              "2bc6c5b9460a4f3123aa39c475b131e7bc415ded8f1a5e9febb1bb3728db217e",
		"html-full":                  "5ae85b8178e35665ae92da1f2edd3498d89db8b1c3a04a78fd720e3f1af6e5ed",
		"json-code":                  "d36b224fdb46a0cd2b3a81afa82d2f65441bdf57d15f410e717975a55ecc73aa",
		"json-code-free":             "7b741a6266a035515b40b1d989469fa5714f4b9616ff7fdaaa89c5d81b87cfbc",
		"markdown-summary-code-free": "be99c5089d40aee94bd0be2f14073d3692b023d8c89df8ceb94a6e350bac097d",
		"html-summary-code-free":     "d1fe779e7f34dcdcd634456ff60468becdbef1a8c74c5b3c023821ad89e9e261",
		"markdown-full-code-free":    "08c0ab657c9c9cf3ce03a2cae753cf49557cc5decf8c9aebef57c842a25d1717",
		"html-full-code-free":        "daced2b9f48d8ebbf46ded6f605c7f8e2baef8cb35052ec8f5da8fa2ce565e19",
	},
	"report-slices.json": {
		"markdown-summary":           "c3176058eb84aa60785ba06860733cae5c73f3548b262fe66255dbc8087a51ff",
		"html-summary":               "8810dcd699826906f278b3e89c79960e547c1fdf31bc598db4bbd9360f34d6b2",
		"markdown-full":              "df6d460ab46e95b94dc52e877d86660fd96b9e426557d19bbb463a8e8e78b8bc",
		"html-full":                  "671a81652e8b26afe7d3b2e1baae04137888949126f3840d5c70eb19802853af",
		"json-code":                  "024643d4642697061809ba749d55221658fbf9a378f4ae3a3bf497834cf3362e",
		"json-code-free":             "4fbfec3c8990e7779578eb75969f3a4fb37b1fb0b77e7009374cb334d06683b8",
		"markdown-summary-code-free": "238d1510c3cb2c8d7f579e275857fd6908edaee1a531e0310d31393e4e68ce06",
		"html-summary-code-free":     "ded36d5ae6f9bf1f6d665c0539125d24c47a74235ec0cbc6fa14e9ecea32a9c5",
		"markdown-full-code-free":    "7cf902b9e8f5bc38cdd11fc72ce4ec2f4c491a6f1056c05ed929a1d8dea590be",
		"html-full-code-free":        "35a7dbcaf546ab7ad5efa0f833c7a778e1fc9270bb03a2416bda407f758c05e1",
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

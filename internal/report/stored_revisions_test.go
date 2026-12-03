package report

import (
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"go/ast"
	gobuild "go/build"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"io"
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
		"markdown-summary": "6623259fa999ed7155193dc445da3630f2b05f67582a4ad6dba17bf721c49252",
		"html-summary":     "2cd5bd20b3114908c17e36f133065227da22e49c6e572decf985bb1fd8b6ba00",
		"markdown-full":    "949614f95892e76ae42f36643f05c25117172cf19d47170df57984de9538d707",
		"html-full":        "d6cc89d980ac63ac2a8c2d60f67ddf87f816df28e860730ece63dbe625a9edde",
		"json-code":        "4109d8fdc79ba3862c279e239e776f47e249449d270d46554de94953ad9330eb",
		"json-code-free":   "550785605954ec34a55fc45676e89209dfea41db9bd4e8098c0d5c788b86c93d",
	},
	"report-slices.json": {
		"markdown-summary": "18078227fe2c8ff73e419b038832bdcf8d5c4bf538bf36911518c3bde8941ee2",
		"html-summary":     "0cbbbd8872684dcb3f1714c266c8e120eb2f2b86e8c6458fe4c647027ab99b5a",
		"markdown-full":    "754402897bb42902ae5701d3cd72eefa6ffdc06178a2407abe88d7782a029131",
		"html-full":        "d48296e69021a97d66888965bdafcce2ffdd6e5dd7bc5dcdaf07691f9cac1afd",
		"json-code":        "ed6fe1b718869c95dcbe9393b073c3bcd0b5a566aed995a1b9f81ba0ed67cc22",
		"json-code-free":   "a50cfad400f7515f825bccb3d843ddca6b4321c53fb8fae379a34ac1240af24f",
	},
	"report-shipped-focus.json": {
		"markdown-summary": "10e21cdba56673ba5765aa3f823e907b61438d5b2a430ce8e324d54d6d2c6398",
		"html-summary":     "c82e91dce66d1d9a8223fcae7a7dfb06244c4b84ce4da0fc985fde9cab6935f7",
		"markdown-full":    "bb2fede54ecb7e22690812c774943905da374b784b844e77995a4671c7622205",
		"html-full":        "1b8e4963efd094a2986a85778954b302065963df1069e351bfe1cefd7a5c556f",
		"json-code":        "0bf0cb9950000e7e92a491c93092254a9c283652eab83bff42f6ab5eca90b212",
		"json-code-free":   "bb9e9ec8db52919ffd18f642ec439e948d85d469fc3d9418ab31fe0db00b6dbe",
	},
	"report-pull-request.json": {
		"markdown-summary": "a0014fad41cee68a821edfb16a64e6ba110bcbb749d84be2525cca4c90e2b5a0",
		"html-summary":     "797cece2e5be88e84bcc7aa1fcaacc353865b1d2bb6c02026870743e21c6e32c",
		"markdown-full":    "0e581ef9399d2a239cd6f8fcb772fdb0c5cfa5a94ebfe4422505245cf68d435f",
		"html-full":        "55f04454489a8fdb444808df766f6847a32e58d984892de40c625ed695e3dc8b",
		"json-code":        "1abdfe650afa1557a9ec09740a4f9ccb5db89f279d36d9a296e51b835312c4bd",
		"json-code-free":   "5a2af4ce7622dd23175957654d2d6a4cadc84abd33ebbb3e0e118dc7b83848af",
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
	}{{"19", builder19Outputs}, {"23", builder23Outputs}, {"28", earlierBuilderOutputs}, {"29", builder29Outputs}, {"30", builder30Outputs}, {"31", builder31Outputs}} {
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
		"markdown-summary": "b0ba59ede8b152ddba3d7761e381e597d815e7620819c36d5329bdc3d2b7b0e8",
		"html-summary":     "6000e4304f7cfe2a920d906708f8c1ce98d17fe8737931f5ab85b645cfa03f4e",
		"markdown-full":    "ec272f83adc00f571143a846f1006e564780b15e1bfcad00ef72623a8bf843cb",
		"html-full":        "ce52f7e31bcb59c931323bcbedd0e50c8c92918976b05e14637898e48b68fa8a",
		"json-code":        "9bd575d2345f8c91af6a00afed3a23b938b3cb93a240d60d11431ff1dd84ed33",
		"json-code-free":   "b6656fbfe05a7598e4c791e9951a5f122258d1f3f04d59d5291e8fd97410d5ed",
	},
}

var builder23Outputs = map[string]map[string]string{
	"report.json": {
		"markdown-summary": "7d0361a4621c5e5780315b235db96fddc5a55128300b3021b4abe511334aeca6",
		"html-summary":     "49934abad9adf2777eaf0cbaee196a035dcd853702e0d266b352d127fbf4bb2e",
		"markdown-full":    "347d37b2813eac56eb3e452418ccb6434c6018df392060b42eacbd414ac912df",
		"html-full":        "867b016b66f53d49a3d28d85bafd660bdf4def00bc2845629983445b5fa19246",
		"json-code":        "d36b224fdb46a0cd2b3a81afa82d2f65441bdf57d15f410e717975a55ecc73aa",
		"json-code-free":   "7b741a6266a035515b40b1d989469fa5714f4b9616ff7fdaaa89c5d81b87cfbc",
	},
	"report-slices.json": {
		"markdown-summary": "a8d888d32ced9c03244c1dc30e7f46770a0c488b52391071819073fc7bcaed2d",
		"html-summary":     "96a76d3d3c0c73e1b51ac849a8fc917ac89046a8c7bf1436bf458dcece3a0f8c",
		"markdown-full":    "ca83a6bbc8c5f464cf778c2208030d11588ea269d1957c0468276b20fbcbd745",
		"html-full":        "bf04a0fdd79f8ddc57d15792c9f69bebb3461d7e0f3dd5c2590a06af59aa3f37",
		"json-code":        "024643d4642697061809ba749d55221658fbf9a378f4ae3a3bf497834cf3362e",
		"json-code-free":   "4fbfec3c8990e7779578eb75969f3a4fb37b1fb0b77e7009374cb334d06683b8",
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
	r, err := Unmarshal(body)
	if err != nil {
		return nil, err
	}
	sum := func(b []byte) string { s := sha256.Sum256(b); return hex.EncodeToString(s[:]) }
	digest := strings.Repeat("0", 64)
	got := map[string]string{}
	for _, detail := range []string{DetailSummary, DetailFull} {
		got["markdown-"+detail] = sum(RenderMarkdownAt(r, digest, Korean, detail))
		h, err := RenderHTMLAt(r, digest, Korean, detail)
		if err != nil {
			return nil, err
		}
		got["html-"+detail] = sum(h)
	}
	for include, key := range map[bool]string{true: "json-code", false: "json-code-free"} {
		b, err := MarshalStored(Project(r, include))
		if err != nil {
			return nil, err
		}
		got[key] = sum(b)
	}
	return got, nil
}

// changedRules are rule changes a later release could make. Each must make
// build-time validation of a revision that carries the derived value fail
// (the check still exists where it belongs), and none may change whether or
// how a stored revision opens.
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
	}
}

// TC-601, TC-602: a pinned stored revision (builders 19, 23, 28 to 31) opens and renders
// byte for byte whatever a later release changes in the rules the builder
// derived its values with, while build-time validation still fails on the
// changed rule wherever a pinned revision carries the derived value.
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
			failed := []string{}
			for _, rev := range all {
				r, err := Unmarshal(rev.body)
				if err != nil {
					t.Fatalf("%s does not open: %v", rev.name, err)
				}
				if err := validateReport(r, nil); err != nil {
					t.Fatalf("%s: read-time validation fails: %v", rev.name, err)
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
// functions. Project and the renderers are not roots: they run after the
// read-time validation and may apply today's rules to what they show (the
// code-free projection withholds a requirement constraint today's secret
// patterns flag, docs/DECISIONS.md A107 4), which changes output, never
// whether a revision opens.
func TestReadPathDoesNotReachRuleHelpers(t *testing.T) {
	forbidden := map[string]bool{}
	for _, name := range strings.Fields(`PathClass LegacyPathClass Sensitive ProseText ClaimsExecution SafePath SafeDiagnosticText SourceKind
		DocumentClaimCovers UserGuide PackSetsAside HypothesisNotShipped ComputeSummary overviewOf openingOf decideOpening reportVerdict
		DecideVerdict overallTestStatus diagnosticIDs ledgerStatus triageBucket carriesRelated containsForbidden ValidDiagnostic
		ValidCitation ValidDocumentCitation validReportCitation ValidWithin ValidDirectivePath ValidPackageReference
		validAdditionalObservation currentRules SafeExcerptText`) {
		forbidden[name] = true
	}
	g := loadCallGraph(t)
	read := g.reach(t, "OpenStored", "ValidateStored", "Decode", "Unmarshal", "MarshalStored")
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

const modulePath = "github.com/jihoon22-lee/CODEYE"

// graphNode is a function, method or package-level variable declaration.
type graphNode struct {
	name, label string
	body        ast.Node
	info        *types.Info
}

func (n *graphNode) String() string { return n.label }

type callGraph struct {
	fset    *token.FileSet
	std     types.Importer
	pkgs    map[string]*types.Package
	nodes   map[types.Object]*graphNode
	methods map[string][]*types.Func // CODEYE methods by name
}

func loadCallGraph(t *testing.T) *callGraph {
	t.Helper()
	fset := token.NewFileSet()
	g := &callGraph{fset: fset, std: importer.ForCompiler(fset, "source", nil), pkgs: map[string]*types.Package{},
		nodes: map[types.Object]*graphNode{}, methods: map[string][]*types.Func{}}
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
				g.nodes[fn] = &graphNode{name: fn.Name(), label: fn.FullName(), body: decl, info: info}
				if decl.Recv != nil {
					g.methods[fn.Name()] = append(g.methods[fn.Name()], fn)
				}
			case *ast.GenDecl:
				for _, spec := range decl.Specs {
					if vs, ok := spec.(*ast.ValueSpec); ok {
						for _, id := range vs.Names {
							if v, ok := info.Defs[id].(*types.Var); ok {
								g.nodes[v] = &graphNode{name: v.Name(), label: path + "." + v.Name(), body: vs, info: info}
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
		if n == nil {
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

package report

import (
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"io/fs"
	"os"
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
	}{{"28", earlierBuilderOutputs}, {"29", builder29Outputs}, {"30", builder30Outputs}, {"31", builder31Outputs}} {
		for _, name := range []string{"report.json", "report-slices.json", "report-pull-request.json"} {
			want, ok := set.outputs[name]
			if !ok {
				t.Fatalf("builder %s %s has no pinned outputs", set.builder, name)
			}
			out = append(out, storedRevision{name: "builder" + set.builder + "/" + name, builder: set.builder, body: storedBody(t, "testdata/builder"+set.builder+"/"+name+".gz"), outputs: want})
		}
	}
	return out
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
		"document claims never cover their scope": func(x *rules) {
			x.claimCovers = func([]string, map[string]record.Excerpt, string, string) bool { return false }
		},
		"no document is a user guide": func(x *rules) { x.userGuide = func(envdoc.Doc, string) bool { return false } },
		"every description is a completion claim": func(x *rules) {
			x.forbiddenClaim = func(string) bool { return true }
		},
	}
}

// notCarried names the rules no revision of the test carries a value of, and
// why: the check exists at build time, and reading cannot depend on it.
var notCarried = map[string]string{
	"legacy path classes swapped":                      "the legacy class rule applies to builder 23 revisions only; none is pinned",
	"instruction packs no longer set candidates aside": "no pinned revision records an instruction pack that sets candidates aside",
}

// TC-601, TC-602: a stored revision of builders 28 to 31 opens and renders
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
				if notCarried[name] == "" {
					t.Fatal("build-time validation does not depend on this rule for any revision")
				}
				t.Skip(notCarried[name])
			}
			t.Logf("build-time validation fails for %s", strings.Join(failed, ", "))
		})
	}
}

// TC-601: the changed-rule test cannot see a validator that calls a rule
// helper directly instead of through the rules it is given, so the source of
// the validators is checked for such calls. (ValidWithin, ValidDirectivePath,
// ValidPackageReference and validAdditionalObservation are record acceptance
// rules called only under x.built(); they are not in the rules the tests
// change.)
func TestValidatorsReachRulesOnlyThroughTheirParameter(t *testing.T) {
	validators := map[string]bool{}
	for _, name := range strings.Fields(`validateReport validateExcerptOmitted validateFinding validateRuleContext validateSections validStage
		validateModelSections validateDocumentationGaps validateInsights validWorkflowCitations validateNotShipped countHypothesesNotShipped
		validateHypothesisNotShipped validateOverviewShape validateOpening validateDiagnosticTriage validateLedger validateLedgerLines
		validateLeadFollowups validateLeadRefinements validateExploration validIncompleteVerify validPullRequestSection validateTestCases
		validateGoTestFailureEvidence validateGoGraphs validBasis`) {
		validators[name] = true
	}
	forbidden := map[string]bool{}
	for _, name := range strings.Fields(`PathClass LegacyPathClass Sensitive ProseText ClaimsExecution SafePath SafeDiagnosticText SourceKind
		DocumentClaimCovers UserGuide PackSetsAside HypothesisNotShipped ComputeSummary overviewOf openingOf decideOpening reportVerdict
		DecideVerdict overallTestStatus diagnosticIDs ledgerStatus triageBucket carriesRelated containsForbidden ValidDiagnostic
		ValidCitation ValidDocumentCitation validReportCitation`) {
		forbidden[name] = true
	}
	fset := token.NewFileSet()
	pkgs, err := parser.ParseDir(fset, ".", func(fi fs.FileInfo) bool { return !strings.HasSuffix(fi.Name(), "_test.go") }, 0)
	if err != nil {
		t.Fatal(err)
	}
	seen := 0
	for _, pkg := range pkgs {
		for _, file := range pkg.Files {
			for _, decl := range file.Decls {
				fn, ok := decl.(*ast.FuncDecl)
				if !ok || fn.Recv != nil || !validators[fn.Name.Name] {
					continue
				}
				seen++
				ast.Inspect(fn.Body, func(n ast.Node) bool {
					call, ok := n.(*ast.CallExpr)
					if !ok {
						return true
					}
					name := ""
					switch f := call.Fun.(type) {
					case *ast.Ident:
						name = f.Name
					case *ast.SelectorExpr:
						// x.ledgerStatus(...) is the rule passed in.
						if recv, ok := f.X.(*ast.Ident); ok && (recv.Name == "x" || recv.Name == "rx") {
							return true
						}
						name = f.Sel.Name
					}
					if forbidden[name] {
						t.Errorf("%s calls %s directly (%s)", fn.Name.Name, name, fset.Position(call.Pos()))
					}
					return true
				})
			}
		}
	}
	if seen != len(validators) {
		t.Fatalf("found %d of %d validators", seen, len(validators))
	}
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

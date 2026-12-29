package testexec

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/pack/packtest"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/testexec/resultdoc"
)

const explicitNodeTest = `import {test} from 'node:test'; test('price',()=>{})`

func TestNodeRegistrations(t *testing.T) {
	for _, tc := range []struct {
		source string
		want   bool
	}{
		{explicitNodeTest, true},
		{`const {test} = require("node:test"); test.only("selected",()=>{});`, true},
		{`require('node:test').test('adds',()=>{})`, true},
		{`import {describe,
 it} from "node:test"
 describe("price",()=>{it.skip("future",()=>{})})`, true},
		{`import {test} from 'node:test'`, false},
		{`import type {Context} from "node:test"; test("other",()=>{})`, false},
		{`import {test} from 'vitest';test("other",()=>{})`, false},
		{`// import {test} from 'node:test'
test("other",()=>{})`, false},
		{`import {test} from 'node:test';
 /*test("example",()=>{})*/`, false},
		{`const message = "import {test} from 'node:test'; test('name',fn)"`, false},
		{`import {mock} from 'node:test'; /text/.test('value')`, false},
		{`const text="node:test"; test('no import', ()=>{})`, false},
	} {
		if registersNodeTest([]byte(tc.source)) != tc.want {
			t.Errorf("wrong detection: %s", tc.source)
		}
	}
}

func nodeReviewJob(t *testing.T, files map[string]string, scope domain.Scope) analysis.Job {
	t.Helper()
	job := packtest.NewFixture(t, "", files, scope).Job
	rev := domain.NewAnalysisRevision(strings.Repeat("a", 64))
	job.Revision = &rev
	return job
}

func TestStandaloneNodeScopeAndScriptOwnership(t *testing.T) {
	files := map[string]string{
		"workspace/package.json":                  `{"scripts":{"test":"node --test"}}`,
		"workspace/tests/nested.test.mjs":         explicitNodeTest,
		"unselected.test.js":                      explicitNodeTest,
		"app/another.test.cts":                    explicitNodeTest,
		"app/one check.test.ts":                   explicitNodeTest,
		"app/node_modules/pkg/dependency.test.js": explicitNodeTest,
		"app/third_party/examples/demo.test.mjs":  explicitNodeTest,
		"app/mock.test.tsx":                       explicitNodeTest,
		"app/ordinary.ts":                         explicitNodeTest,
		"app/.cache/generated.test.ts":            explicitNodeTest,
		"app/project/package.json":                `{}`,
		"app/project/test/example.test.ts":        explicitNodeTest,
		"app/[selected]/group.test.ts":            explicitNodeTest,
	}
	job := nodeReviewJob(t, files, domain.Scope{Kind: "paths", Paths: []string{"app", "workspace"}})
	legacy := job
	legacy.Revision = nil
	if ps, err := plans(legacy); err != nil || len(ps) != 1 || ps[0].spec.Key != jsUnit+".m02" {
		t.Fatalf("legacy script selection changed: %+v %v", ps, err)
	}
	ps, err := plans(job)
	if err != nil || len(ps) != 2 {
		t.Fatalf("plans: %+v, %v", ps, err)
	}
	p := ps[1]
	want := []string{"./app/another.test.cts", "./app/one check.test.ts"}
	if ps[0].standaloneNode || ps[0].spec.Key != jsUnit+".m02" || p.spec.Key != jsUnit || !p.standaloneNode || !slices.Equal(p.args, want) {
		t.Fatalf("unexpected file selection: %+v", ps)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	h := New(nil, Config{Node: exe})
	if x := h.Run(t.Context(), job, p.spec, &sandboxRunner{}); x.Reason != "repository_code_not_allowed" || len(x.Executions) != 0 {
		t.Fatalf("ran before approval: %s", x.Reason)
	}
	spec, reason := h.command(job, p, testKind(p.spec.Key), t.TempDir(), job.Snapshot.WorkspaceDir)
	args := append([]string{"--test", "--test-reporter=tap", "--test-concurrency=1", "--"}, want...)
	if reason != "" || !slices.Equal(spec.Args, args) || spec.Env["CI"] != "true" {
		t.Errorf("direct argv %v %s", spec.Args, reason)
	}
	if _, reason := New(nil, Config{}).command(job, p, testKind(p.spec.Key), t.TempDir(), job.Snapshot.WorkspaceDir); reason != toolUnavailable {
		t.Error("no runtime", reason)
	}
	files["package.json"] = `{"scripts":{"test":"node --test"}}`
	ps, err = plans(nodeReviewJob(t, files, domain.Scope{}))
	if err != nil || len(ps) != 2 || ps[0].standaloneNode || ps[1].standaloneNode {
		t.Fatalf("script double run: %+v %v", ps, err)
	}
}

func TestStandaloneNodeMultipleBatchesKeepDistinctTaskKeys(t *testing.T) {
	files := map[string]string{"scripts/package.json": `{"scripts":{"test":"node --test"}}`}
	for i := range 260 {
		files[fmt.Sprintf("collection/check-%03d.test.cjs", i)] = `const {test} = require("node:test");test("item",()=>{})`
	}
	job := nodeReviewJob(t, files, domain.Scope{})
	ps, err := plans(job)
	if err != nil || len(ps) != 4 {
		t.Fatalf("got %d batches, %v", len(ps), err)
	}
	var got []string
	for i, k := range []string{jsUnit + ".m01", jsUnit, jsUnit + ".m02", jsUnit + ".m03"} {
		if ps[i].spec.Key != k {
			t.Errorf("unexpected key: %s", ps[i].spec.Key)
		}
		if i > 0 {
			got = append(got, ps[i].args...)
		}
	}
	if len(got) != 260 || !slices.IsSorted(got) || len(slices.Compact(got)) != 260 {
		t.Error("missing, repeated or unordered file")
	}
}

func TestNodeSuiteDiagnosticsKeepOnlyTestNames(t *testing.T) {
	tap := `TAP version 13
    ok 1 - price
      ---
      duration_ms: 1.1
      type: 'test'
      ...
    not ok 2 - tax
      ---
      type: 'test'
      ...
not ok 1 - money
  ---
  duration_ms: 2
  type: 'suite'
  ...
ok 2 - future # SKIP
  ---
  type: 'suite'
  ...
# tests 2
# pass 1
# fail 1
# cancelled 0
# skipped 0
# todo 0
`
	for _, text := range []string{tap, strings.ReplaceAll(tap, "\n", "\r\n")} {
		v := nodeResults([]byte(text))
		if !v.confirmed || v.counts != (resultdoc.Counts{Passed: 1, Failed: 1}) || len(v.cases) != 2 || v.cases[0].Name != "price" || v.cases[1].Name != "tax" {
			t.Fatalf("suite included: %+v", v)
		}
	}
	if nodeResults([]byte(tap + "# tests 2\n")).confirmed {
		t.Error("accepted conflicting statistics")
	}
	raw := []byte("TAP version 13\nok 1 - empty.test.mjs\n# tests 1\n# pass 1\n# fail 0\n# cancelled 0\n# skipped 0\n# todo 0\n")
	if r := nodeResults(raw, "./empty.test.mjs"); !r.confirmed || r.hasTests() || len(r.cases) > 0 {
		t.Fatalf("file-only pass: %+v", r)
	}
}

func TestNativeStandaloneNodeEvidence(t *testing.T) {
	node := os.Getenv("CODEYE_TEST_NODE")
	if node == "" {
		t.Skip("set CODEYE_TEST_NODE to the node binary")
	}
	files := map[string]string{
		"core.test.mjs":           `import {describe, it} from 'node:test'; describe('outer',()=>describe('inner',()=>{it('first',()=>{});it.todo('later')}))`,
		"tests/separate.test.cjs": `require('node:test').test('second',()=>{})`,
	}
	job := nodeReviewJob(t, files, domain.Scope{})
	job.AllowRepositoryCode = true
	job.RunID, job.AttemptID = domain.NewID(), domain.NewID()
	runFrameworkJob(t, Config{Node: node}, job, jsUnit, func(doc resultdoc.Document, r analysis.TaskResult) {
		if doc.Runner != "node-test" || doc.Counts != (resultdoc.Counts{Passed: 2, Skipped: 1}) || len(doc.Cases) != 3 || r.Status != domain.TaskSucceeded {
			t.Fatalf("wrong evidence: %s %+v %+v", r.Status, doc.Counts, doc.Cases)
		}
	})
}

func TestNodeUnavailableTestOption(t *testing.T) {
	var r executor.Result
	r.Stderr.Data = []byte("/opt/bin/node: bad option: --test-concurrency=1\n")
	if missingEnvironment("javascript-unit", "node-test", r, testResults{}) != toolUnavailable {
		t.Error("unsupported test runner option")
	}
	if missingEnvironment("javascript-unit", "node-test", r, testResults{counts: resultdoc.Counts{Failed: 1}}) != "" {
		t.Error("test failure hidden")
	}
}

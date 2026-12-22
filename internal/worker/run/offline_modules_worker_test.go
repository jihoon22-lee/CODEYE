//go:build linux

package run

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/nodeproto"
	"github.com/jihoon22-lee/CODEYE/internal/report"
	"github.com/jihoon22-lee/CODEYE/internal/skipbasis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/govet"
	"github.com/jihoon22-lee/CODEYE/internal/workerproto"
)

// A Go module whose go.sum names a module the node's (empty) offline module
// cache lacks, on a node that does not fetch dependencies.
func missingModuleFiles() map[string]string {
	return map[string]string{
		"go.mod":     "module example.test/e2e\n\ngo 1.22\n\nrequire github.com/google/go-cmp v0.6.0\n",
		"go.sum":     "github.com/google/go-cmp v0.6.0 h1:ofyhxvXcZhMsU5ulbFiLKl/XBFqE1GSq7atu8tAmTRI=\ngithub.com/google/go-cmp v0.6.0/go.mod h1:17dUlkBOakJ0+DkrSSNjCkIjxS6bF9zb3elmeNGIjoY=\n",
		"main.go":    "package main\n\nimport \"github.com/google/go-cmp/cmp\"\n\nfunc main() { _ = cmp.Equal(1, 2) }\n",
		"lib/lib.go": "package lib\n\nimport \"fmt\"\n\nfunc P() { fmt.Printf(\"%d\", \"x\") }\n",
	}
}

// TC-731: with the offline module facts recorded with the analysis inputs,
// the Go analyzers end unsupported (go_modules_not_cached), every gap of
// the run is one the same inputs give again and the report still says the
// analysis did not run. Without recorded facts the same run is a failure
// and no basis. Staticcheck and errcheck join when their tools are set
// (CODEYE_TEST_STATICCHECK, CODEYE_TEST_ERRCHECK).
func TestTC731MissingModuleOnANodeThatDoesNotFetch(t *testing.T) {
	tools := map[string]string{}
	goTasks := []string{"go-vet"}
	if v := os.Getenv("CODEYE_TEST_STATICCHECK"); v != "" {
		tools["staticcheck"] = v
		goTasks = append(goTasks, "staticcheck")
	}
	if v := os.Getenv("CODEYE_TEST_ERRCHECK"); v != "" {
		tools["errcheck"] = v
		goTasks = append(goTasks, "errcheck")
	}

	r := runPackInputs(t, missingModuleFiles(), tools, nil, staticEnvironment, true)
	rows := taskRows(r.manifest)
	for _, k := range goTasks {
		if rows[k] != "unsupported/"+govet.ReasonModulesNotCached {
			t.Fatalf("%s = %s (tasks %v)", k, rows[k], rows)
		}
	}
	for _, task := range r.manifest.Tasks {
		reason := ""
		if task.Reason != nil {
			reason = *task.Reason
		}
		if task.Status != "succeeded" && !skipbasis.TaskGap(string(task.Status), reason) {
			t.Fatalf("task %s %s/%s keeps the run from being a basis", task.Key, task.Status, reason)
		}
	}
	// Not run is not passed: the report is partial, the required go vet
	// task did not succeed, and the environment names the missing modules.
	if r.report.Status != "partial" || !contains(r.report.Limitations, report.LimRequiredTaskIncomplete) {
		t.Fatalf("report %s %v", r.report.Status, r.report.Limitations)
	}
	gap := false
	for _, g := range r.report.Gaps {
		if g.Code == report.GapDependenciesNotFetched && g.Subject != nil && *g.Subject == "go-vet" && g.Detail != nil && *g.Detail == govet.ReasonModulesNotCached {
			gap = true
		}
	}
	if !gap {
		t.Fatalf("no dependencies_not_fetched gap for go-vet: %+v", r.report.Gaps)
	}
	body, err := json.Marshal(r.report)
	if err != nil {
		t.Fatal(err)
	}
	if ok, why := skipbasis.Report(r.report.Status, body); !ok {
		t.Fatalf("the report is no basis: %s", why)
	}

	// The same run without recorded facts: the missing module is not known
	// to be the node's, so it stays a failure that never counts as a basis.
	failed := runPackInputs(t, missingModuleFiles(), tools, nil, nil, true)
	rows = taskRows(failed.manifest)
	if rows["go-vet"] != "failed/"+govet.ReasonDependency || skipbasis.TaskGap("failed", govet.ReasonDependency) {
		t.Fatalf("go-vet without recorded facts = %s", rows["go-vet"])
	}
	// The summary does not improve: the same attempt outcome, report status,
	// limitations and findings as the failed run, and every task or subject
	// with a gap in the failed run still has one in the same section (its
	// code says unsupported instead of failed: task_unsupported for
	// task_failed). errcheck's own failure code is no dependency reason, so
	// its unsupported form adds a dependencies_not_fetched gap rather than
	// losing one.
	if r.complete.Outcome != failed.complete.Outcome || r.report.Status != failed.report.Status ||
		strings.Join(r.report.Limitations, ",") != strings.Join(failed.report.Limitations, ",") || len(r.report.Findings) != len(failed.report.Findings) {
		t.Fatalf("unsupported run %s/%s %v findings %d, failed run %s/%s %v findings %d",
			r.complete.Outcome, r.report.Status, r.report.Limitations, len(r.report.Findings),
			failed.complete.Outcome, failed.report.Status, failed.report.Limitations, len(failed.report.Findings))
	}
	gapKey := func(g report.Gap) string {
		s := ""
		if g.Subject != nil {
			s = *g.Subject
		}
		if s == "" {
			return g.Section + "/" + g.Code
		}
		return g.Section + "/" + s
	}
	kept := map[string]bool{}
	for _, g := range r.report.Gaps {
		kept[gapKey(g)] = true
	}
	for _, g := range failed.report.Gaps {
		if !kept[gapKey(g)] {
			t.Fatalf("gap %s of the failed run is gone", gapKey(g))
		}
	}
}

// TC-732: the offline module facts are part of the environment digest, so
// a module that appears in (or leaves) the cache is a changed input.
func TestEnvironmentDigestCoversOfflineModules(t *testing.T) {
	env, _ := staticEnvironment("")
	job := localJob(newEnv(t))
	missing := []govet.OfflineModuleFacts{{Module: ".", GoSum: "s", Entries: []govet.OfflineModuleEntry{{Path: "a", Version: "v1", Have: []string{}, Missing: true}}}}
	present := []govet.OfflineModuleFacts{{Module: ".", GoSum: "s", Cache: true, Entries: []govet.OfflineModuleEntry{{Path: "a", Version: "v1", Have: []string{"mod", "zip"}}}}}
	none, err := environmentDigest(env, job, nil)
	if err != nil {
		t.Fatal(err)
	}
	a, _ := environmentDigest(env, job, missing)
	b, _ := environmentDigest(env, job, present)
	again, _ := environmentDigest(env, job, missing)
	if a == none || a == b || a != again {
		t.Fatalf("digests none %s missing %s present %s again %s", none, a, b, again)
	}
	if empty, _ := environmentDigest(env, job, []govet.OfflineModuleFacts{}); empty != none {
		t.Fatal("no Go module and nil facts differ")
	}
}

// TC-732: a go.sum the facts cannot read (a line over the scanner's limit)
// reports no inputs, so the run analyses and is never a basis, and the
// worker log names the cause.
func TestUnreadableGoSumIsLoggedWithItsCause(t *testing.T) {
	e := newEnv(t)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.WriteFile(e.src+"/go.mod", []byte("module example.test/m\n\ngo 1.22\n"), 0o600))
	must(os.WriteFile(e.src+"/go.sum", []byte("example.test/a v1.0.0 h1:"+strings.Repeat("x", 2<<20)+"\n"), 0o600))
	fa, in, done, _ := startWorkerWith(t, &testHandler{script: "true"}, staticEnvironment)
	fa.inputs = nodeproto.InputsSkip
	fa.hello(e)
	must(fa.conn.Send(localJob(e)))
	if c := waitComplete(t, fa); c.Outcome != "succeeded" || len(fa.inputsPayloads()) != 0 {
		t.Fatalf("unreadable go.sum: %+v, inputs %v", c, fa.inputsPayloads())
	}
	fa.mu.Lock()
	logged := ""
	for _, m := range fa.msgs {
		if l, ok := m.(*workerproto.Log); ok && l.Code == "inputs_unidentified" {
			logged = l.Message
		}
	}
	fa.mu.Unlock()
	if logged != "go_module_facts:"+govet.FactsGoSumLineTooLong+" module ." {
		t.Fatalf("log %q", logged)
	}
	in.Close()
	<-done
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

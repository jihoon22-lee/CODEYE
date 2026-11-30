package review

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
	"github.com/jihoon22-lee/CODEYE/internal/worker/source"
)

// The closed world reads a pull request's unchanged sources too: a method
// binds when no unchanged source declares another member of its name, and
// a C prototype's one definition outside the change is found and refused
// with that file's reason (the prototype is sent).
func TestLeadWorldReadsAPullRequestsUnchangedSources(t *testing.T) {
	j := treeJob(t, map[string]string{"app/job.ts": tsJob, "app/report.ts": "export class Report {\n  show() {\n    return 1;\n  }\n}\n"})
	j.PullRequest = &domain.PullRequestJob{Changed: []string{"app/job.ts"}}
	s := leadStage(t, j)
	window, anchor := leadWindow(t, s, "app/job.ts", "return this.helper(x)", 0)
	if l := resolveOne(t, s, record.LeadNeedDefinition, "helper", window, anchor); !l.Resolved() || len(l.Targets) != 1 || l.Targets[0].Path != "app/job.ts" ||
		l.Targets[0].Start != 2 || l.Targets[0].End != 4 {
		t.Fatalf("lead %+v", l)
	}

	j = treeJob(t, prototypeCase{extra: map[string]string{"native/rates.c": ratesSource}}.tree())
	j.PullRequest = &domain.PullRequestJob{Changed: []string{"native/app.c", "native/rates.h"}}
	s = leadStage(t, j)
	window, anchor = leadWindow(t, s, "native/app.c", "return rate(", 0)
	if l := resolveOne(t, s, record.LeadNeedDefinition, "rate", window, anchor, sentLines(t, s, "native/rates.h", 4, 4)); l.Resolved() || l.Reason != record.LeadOutsideChange {
		t.Fatalf("lead %+v, want the definition outside the change", l)
	}
}

// A question the world would answer by tokenizing more than maxWorldFiles
// sources (those holding the name) is unanswered: lead_scan_limit, the
// method not chosen. At maxWorldFiles it is answered. So it is for a
// name-mangled method, and a receiver of setattr is a class past the bound
// (it may be one).
func TestLeadWorldPastItsFileBoundIsUnanswered(t *testing.T) {
	notes := func(tree map[string]string, n int, ext, comment, word string) map[string]string {
		for k := range n {
			tree[fmt.Sprintf("app/notes/n%03d.%s", k, ext)] = fmt.Sprintf("%s %s notes %d\nn%d = %d\n", comment, word, k, k, k)
		}
		return tree
	}
	setattr := "def load(data):\n    for k, v in data.items():\n        setattr(Model, k, v)\n"
	for _, c := range []struct {
		name               string
		tree               map[string]string
		path, line, symbol string
		reason             string
	}{
		{"a method at the bound", notes(map[string]string{"app/job.ts": tsJob}, maxWorldFiles-1, "ts", "//", "helper"), "app/job.ts", "return this.helper(x)", "helper", ""},
		{"a method past the bound", notes(map[string]string{"app/job.ts": tsJob}, maxWorldFiles, "ts", "//", "helper"), "app/job.ts", "return this.helper(x)", "helper", record.LeadScanLimit},
		{"a name-mangled method at the bound", notes(map[string]string{"app/job.py": pyMangledJob}, maxWorldFiles-1, "py", "#", "__helper"), "app/job.py", "return self.__helper(x)", "__helper", ""},
		{"a name-mangled method past the bound", notes(map[string]string{"app/job.py": pyMangledJob}, maxWorldFiles, "py", "#", "__helper"), "app/job.py", "return self.__helper(x)", "__helper", record.LeadScanLimit},
		{"setattr on a name at the bound", notes(map[string]string{"app/job.py": pyJob, "app/config.py": setattr}, maxWorldFiles-1, "py", "#", "Model"), "app/job.py", "return self.helper(x)", "helper", ""},
		{"setattr on a name past the bound", notes(map[string]string{"app/job.py": pyJob, "app/config.py": setattr}, maxWorldFiles, "py", "#", "Model"), "app/job.py", "return self.helper(x)", "helper", record.LeadAmbiguous},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := leadStage(t, treeJob(t, c.tree))
			window, anchor := leadWindow(t, s, c.path, c.line, 0)
			l := resolveOne(t, s, record.LeadNeedDefinition, c.symbol, window, anchor)
			if c.reason != "" {
				if l.Resolved() || l.Reason != c.reason {
					t.Fatalf("lead %+v, want %s", l, c.reason)
				}
				return
			}
			if !l.Resolved() || len(l.Targets) != 1 || l.Targets[0].Path != c.path {
				t.Fatalf("lead %+v, want %s", l, c.path)
			}
		})
	}
}

// The leads of one investigate task share the world: it reads each source
// once, and every lead's result is the one it gets alone.
func TestLeadWorldIsSharedByATasksLeads(t *testing.T) {
	tree := map[string]string{"app/job.ts": tsJob + "\nexport class Other {\n  shown() {\n    return 2;\n  }\n\n  show() {\n    return this.shown();\n  }\n}\n",
		"app/report.ts": "export class Report {\n  helpers() {\n    return 1;\n  }\n}\n", "app/util.ts": "export const one = 1;\n"}
	s := leadStage(t, treeJob(t, tree))
	window, helper := leadWindow(t, s, "app/job.ts", "return this.helper(x)", 0)
	whole, shown := leadWindow(t, s, "app/job.ts", "return this.shown()", 0)
	leads := []record.Lead{
		{ID: "lead_1", Need: record.LeadNeedDefinition, Symbol: "helper", EvidenceID: helper.ID, Suspicion: "호출한 함수가 오류를 돌려주는지 확인해야 한다."},
		{ID: "lead_2", Need: record.LeadNeedDefinition, Symbol: "shown", EvidenceID: shown.ID, Suspicion: "호출한 함수가 오류를 돌려주는지 확인해야 한다."},
		{ID: "lead_3", Need: record.LeadNeedDefinition, Symbol: "helper", EvidenceID: helper.ID, Suspicion: "호출한 함수가 오류를 돌려주는지 확인해야 한다."},
	}
	anchors := map[string]record.Excerpt{helper.ID: helper, shown.ID: shown}
	sent := []record.Excerpt{window, whole}
	r := s.newLeadResolver(sent)
	reads := map[string]int{}
	r.worldRead = func(e source.Entry) (string, bool, error) {
		reads[e.Path]++
		return s.worldBytes(e)
	}
	var together []record.Lead
	for _, l := range leads {
		out, err := r.resolve(l, anchors[l.EvidenceID])
		if err != nil {
			t.Fatal(err)
		}
		together = append(together, out)
	}
	for i, l := range leads {
		alone, err := s.newLeadResolver(sent).resolve(l, anchors[l.EvidenceID])
		if err != nil {
			t.Fatal(err)
		}
		if !together[i].Resolved() || together[i].Reason != alone.Reason || !slices.Equal(together[i].Targets, alone.Targets) {
			t.Fatalf("lead %d with the others %+v, alone %+v", i, together[i], alone)
		}
	}
	if len(reads) != 3 || reads["app/job.ts"] != 1 || reads["app/report.ts"] != 1 || reads["app/util.ts"] != 1 {
		t.Fatalf("world reads %v, want each source once", reads)
	}
}

// The world searches a source larger than a review sends (maxFileBytes):
// one that does not hold the name leaves the method bound, and one holding
// it, too large to tokenize, leaves it unresolved.
func TestLeadWorldSearchesSourcesLargerThanAReviewSends(t *testing.T) {
	var b strings.Builder
	for k := 0; b.Len() <= maxFileBytes; k++ {
		fmt.Fprintf(&b, "export const table%d = [%d, %d, %d];\n", k, k, k+1, k+2)
	}
	for _, c := range []struct {
		name, big, reason string
	}{
		{"without the name", b.String(), ""},
		{"holding the name", b.String() + "export const helper = 1;\n", record.LeadDefinitionMissing},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := leadStage(t, treeJob(t, map[string]string{"app/job.ts": tsJob, "app/tables.js": c.big}))
			window, anchor := leadWindow(t, s, "app/job.ts", "return this.helper(x)", 0)
			l := resolveOne(t, s, record.LeadNeedDefinition, "helper", window, anchor)
			if c.reason == "" && (!l.Resolved() || len(l.Targets) != 1 || l.Targets[0].Path != "app/job.ts") || c.reason != "" && (l.Resolved() || l.Reason != c.reason) {
				t.Fatalf("lead %+v, want %q", l, c.reason)
			}
		})
	}
}

// The world cannot answer for a language whose sources pass maxWorldBytes
// (by one byte too), that has a source the snapshot policy left out for
// credentials or one it holds as a Git LFS pointer: a method is left
// unanswered (lead_scan_limit, lead_secret_withheld, lead_read_failed; with
// several, a withheld source before an unread one before the byte bound)
// and a C prototype sent alone; nothing is read. Sources of maxWorldBytes in
// all are read.
func TestLeadWorldNeedsEveryProjectSource(t *testing.T) {
	huge, over, pointer := int64(maxWorldBytes), int64(maxWorldBytes-len(tsJob)+1), int64(130)
	hugeSource := source.Entry{Path: "app/huge.js", Kind: "file", Size: &huge, SHA256: strings.Repeat("0", 64)}
	lfs := source.Entry{Path: "app/model.js", Kind: "lfs_pointer", Size: &pointer, SHA256: strings.Repeat("0", 64)}
	credentials := source.Entry{Path: "app/.aws/keys.js", Kind: "file", ExcludedReason: "credential_directory"}
	for _, c := range []struct {
		name   string
		extra  []source.Entry
		reason string
	}{
		{"past the byte bound", []source.Entry{hugeSource}, record.LeadScanLimit},
		{"past the byte bound by one", []source.Entry{{Path: "app/huge.js", Kind: "file", Size: &over, SHA256: strings.Repeat("0", 64)}}, record.LeadScanLimit},
		{"a Git LFS pointer", []source.Entry{lfs}, record.LeadReadFailed},
		{"left out for credentials", []source.Entry{credentials}, record.LeadWithheld},
		{"a Git LFS pointer before a source left out for credentials", []source.Entry{lfs, credentials}, record.LeadWithheld},
		{"past the byte bound beside a Git LFS pointer", []source.Entry{hugeSource, lfs}, record.LeadReadFailed},
	} {
		t.Run(c.name, func(t *testing.T) {
			j := treeJob(t, map[string]string{"app/job.ts": tsJob})
			j.Snapshot.Manifest.Entries = append(j.Snapshot.Manifest.Entries, c.extra...)
			s := leadStage(t, j)
			window, anchor := leadWindow(t, s, "app/job.ts", "return this.helper(x)", 0)
			read := 0
			r := s.newLeadResolver([]record.Excerpt{window})
			r.worldRead = func(e source.Entry) (string, bool, error) {
				read++
				return s.worldBytes(e)
			}
			l := record.Lead{ID: "lead_1", Need: record.LeadNeedDefinition, Symbol: "helper", EvidenceID: anchor.ID, Suspicion: "호출한 함수가 오류를 돌려주는지 확인해야 한다."}
			out, err := r.resolve(l, anchor)
			if err != nil || out.Resolved() || out.Reason != c.reason || read != 0 {
				t.Fatalf("lead %+v (%v) after %d reads, want %s", out, err, read, c.reason)
			}
		})
	}
	at := int64(maxWorldBytes - len(tsJob))
	j := treeJob(t, map[string]string{"app/job.ts": tsJob})
	j.Snapshot.Manifest.Entries = append(j.Snapshot.Manifest.Entries, source.Entry{Path: "app/big.js", Kind: "file", Size: &at, SHA256: strings.Repeat("0", 64)})
	s := leadStage(t, j)
	window, anchor := leadWindow(t, s, "app/job.ts", "return this.helper(x)", 0)
	r := s.newLeadResolver([]record.Excerpt{window})
	r.worldRead = func(e source.Entry) (string, bool, error) {
		if e.Path == "app/big.js" {
			return "export const big = 1;\n", true, nil
		}
		return s.worldBytes(e)
	}
	l, err := r.resolve(record.Lead{ID: "lead_1", Need: record.LeadNeedDefinition, Symbol: "helper", EvidenceID: anchor.ID, Suspicion: "호출한 함수가 오류를 돌려주는지 확인해야 한다."}, anchor)
	if err != nil || !l.Resolved() || len(l.Targets) != 1 {
		t.Fatalf("lead %+v (%v), want the method beside sources of maxWorldBytes", l, err)
	}
	j = treeJob(t, prototypeCase{extra: map[string]string{"native/rates.c": ratesSource}}.tree())
	j.Snapshot.Manifest.Entries = append(j.Snapshot.Manifest.Entries, source.Entry{Path: "native/.ssh/agent.c", Kind: "file", ExcludedReason: "credential_directory"})
	s = leadStage(t, j)
	window, anchor = leadWindow(t, s, "native/app.c", "return rate(", 0)
	if l := resolveOne(t, s, record.LeadNeedDefinition, "rate", window, anchor); !l.Resolved() || len(l.Targets) != 1 || l.Targets[0].Path != "native/rates.h" {
		t.Fatalf("lead %+v, want the prototype alone beside a source left out for credentials", l)
	}
}

// TypeScript's type declaration files emit no code and are outside a
// JavaScript method's closed world: one the snapshot holds as a Git LFS
// pointer or left out for credentials leaves a method answered, as one
// declaring the class does (TestMethodLeadsBindInAClosedWorld).
func TestLeadWorldLeavesOutTypeDeclarations(t *testing.T) {
	size := int64(40)
	for _, extra := range []source.Entry{
		{Path: "app/types/job.d.ts", Kind: "lfs_pointer", Size: &size, SHA256: strings.Repeat("0", 64)},
		{Path: "app/.aws/keys.d.mts", Kind: "file", ExcludedReason: "credential_directory"},
	} {
		t.Run(extra.Path, func(t *testing.T) {
			j := treeJob(t, map[string]string{"app/job.ts": tsJob})
			j.Snapshot.Manifest.Entries = append(j.Snapshot.Manifest.Entries, extra)
			s := leadStage(t, j)
			window, anchor := leadWindow(t, s, "app/job.ts", "return this.helper(x)", 0)
			if l := resolveOne(t, s, record.LeadNeedDefinition, "helper", window, anchor); !l.Resolved() || len(l.Targets) != 1 || l.Targets[0].Path != "app/job.ts" ||
				l.Targets[0].Start != 2 || l.Targets[0].End != 4 {
				t.Fatalf("lead %+v, want app/job.ts 2-4", l)
			}
		})
	}
}

// What the snapshot did not acquire is outside the closed world: a
// submodule (another repository, as a dependency is), a link it did not
// follow and a special file, each named like a source of the language.
// Beside them a JavaScript and a Python method bind and a C prototype
// reaches its one definition.
func TestLeadWorldLeavesOutWhatTheSnapshotDidNotAcquire(t *testing.T) {
	unacquired := func(kind, reason string, paths ...string) []source.Entry {
		var out []source.Entry
		for _, p := range paths {
			out = append(out, source.Entry{Path: p, Kind: kind, ExcludedReason: reason})
		}
		return out
	}
	for _, c := range []struct {
		name  string
		extra []source.Entry
	}{
		{"a submodule", unacquired("submodule", "submodule_not_acquired", "third_party/sdk.ts", "third_party/sdk.py", "third_party/zlib.c")},
		{"links", unacquired("symlink", "link_not_followed", "app/linked.ts", "app/linked.py", "native/linked.c")},
		{"special files", unacquired("special", "special_file_not_copied", "app/pipe.js", "app/pipe.py", "native/pipe.c")},
	} {
		t.Run(c.name, func(t *testing.T) {
			tree := prototypeCase{extra: map[string]string{"native/rates.c": ratesSource, "app/job.ts": tsJob, "app/job.py": pyJob}}.tree()
			j := treeJob(t, tree)
			j.Snapshot.Manifest.Entries = append(j.Snapshot.Manifest.Entries, c.extra...)
			s := leadStage(t, j)
			for _, m := range []struct {
				path, line string
				end        int
			}{{"app/job.ts", "return this.helper(x)", 4}, {"app/job.py", "return self.helper(x)", 3}} {
				window, anchor := leadWindow(t, s, m.path, m.line, 0)
				if l := resolveOne(t, s, record.LeadNeedDefinition, "helper", window, anchor); !l.Resolved() || len(l.Targets) != 1 || l.Targets[0].Path != m.path ||
					l.Targets[0].Start != 2 || l.Targets[0].End != m.end {
					t.Fatalf("lead %+v, want %s 2-%d", l, m.path, m.end)
				}
			}
			window, anchor := leadWindow(t, s, "native/app.c", "return rate(", 0)
			l := resolveOne(t, s, record.LeadNeedDefinition, "rate", window, anchor)
			want := []record.LeadTarget{{Path: "native/rates.c", Start: 3, End: 5}, {Path: "native/rates.h", Start: 4, End: 4, Partial: true}}
			if !l.Resolved() || len(l.Targets) != len(want) {
				t.Fatalf("lead %+v, want the definition and the prototype", l)
			}
			for k, w := range want {
				if g := l.Targets[k]; g.Path != w.Path || g.Start != w.Start || g.End != w.End || g.Partial != w.Partial {
					t.Fatalf("target %d %+v, want %+v", k, g, w)
				}
			}
		})
	}
}

// A source of huge statements costs the world one pass: a Python statement
// of 16,000 tokens reading o.helper and a JavaScript member chain of 7,000
// segments of the name are read in steps linear in their tokens (a line's
// start and assignments and a chain's start each read once), and a task
// whose world holds 199 of each answers a JavaScript and a Python method in
// time.
func TestLeadWorldReadsHugeStatementsOnce(t *testing.T) {
	py := "x = [" + strings.Repeat("o.helper, ", 4000) + "]\n"
	js := "export const v = o" + strings.Repeat(".helper", 7000) + ";\n"
	for _, c := range []struct{ path, text string }{{"app/big.py", py}, {"app/big.js", js}} {
		tokens := leadTokens(c.path, c.text)
		if len(tokens) < 14000 {
			t.Fatalf("%s: %d tokens", c.path, len(tokens))
		}
		steps := 0
		if strings.HasSuffix(c.path, ".py") {
			st := newPyStatements(tokens)
			for i := range tokens {
				if tokenIs(tokens, i, "helper") && st.targetAttribute(tokens, i) {
					t.Fatalf("a read of o.helper taken for a target")
				}
			}
			steps = st.steps
		} else {
			chains := newJsChains()
			for i := range tokens {
				if tokenIs(tokens, i, "helper") && jsWritten(tokens, i, chains) {
					t.Fatalf("a read of o.helper taken for a write")
				}
			}
			steps = chains.steps
		}
		if steps > 2*len(tokens) {
			t.Fatalf("%s: %d steps for %d tokens", c.path, steps, len(tokens))
		}
	}
	tree := map[string]string{"app/job.ts": tsJob, "app/job.py": pyJob}
	for k := 0; k < maxWorldFiles-1; k++ {
		tree[fmt.Sprintf("app/big%03d.py", k)] = py
		tree[fmt.Sprintf("app/big%03d.js", k)] = js
	}
	s := leadStage(t, treeJob(t, tree))
	limit := 10 * time.Second
	if raceDetector {
		limit = 2 * time.Minute
	}
	began := time.Now()
	for _, m := range []struct{ path, line string }{{"app/job.ts", "return this.helper(x)"}, {"app/job.py", "return self.helper(x)"}} {
		window, anchor := leadWindow(t, s, m.path, m.line, 0)
		if l := resolveOne(t, s, record.LeadNeedDefinition, "helper", window, anchor); !l.Resolved() || len(l.Targets) != 1 || l.Targets[0].Path != m.path {
			t.Fatalf("lead %+v, want %s", l, m.path)
		}
	}
	if took := time.Since(began); took > limit {
		t.Fatalf("the two leads took %v", took)
	}
}

// The receivers of a Python source's setattr calls read each name's
// bindings and each def once: a source of 2,000 such calls through the
// first parameters of four defs reads four defs and two names, and a
// method lead whose closed world holds 199 sources of 1,500
// setattr(self, k, v) each resolves in time.
func TestPythonSetattrReceiversReadEachDefOnce(t *testing.T) {
	var b strings.Builder
	b.WriteString("class Options:\n")
	for _, def := range []string{"    def load(self, k, v):\n", "    def save(self, k, v):\n", "    def merge(self, k, v):\n", "    @classmethod\n    def install(klass, k, v):\n"} {
		b.WriteString(def)
		param := "self"
		if strings.Contains(def, "klass") {
			param = "klass"
		}
		b.WriteString(strings.Repeat("        setattr("+param+", k, v)\n", 500))
	}
	patches, _, _, read := pyPatchesRead(leadTokens("app/options.py", b.String()))
	if !patches || read == nil {
		t.Fatalf("patches %v, receivers read %v", patches, read != nil)
	}
	if read.plainReads != 4 || read.scopeReads != 2 {
		t.Fatalf("read %d defs and %d names, want 4 and 2", read.plainReads, read.scopeReads)
	}
	tree := map[string]string{"app/job.py": pyJob}
	for k := range maxWorldFiles - 1 {
		tree[fmt.Sprintf("app/opts%03d.py", k)] = fmt.Sprintf("class Options%d:\n    def configure(self, k, v):\n", k) + strings.Repeat("        setattr(self, k, v)\n", 1500)
	}
	limit := 5 * time.Second
	if raceDetector {
		limit = time.Minute
	}
	s := leadStage(t, treeJob(t, tree))
	window, anchor := leadWindow(t, s, "app/job.py", "return self.helper(x)", 0)
	began := time.Now()
	l := resolveOne(t, s, record.LeadNeedDefinition, "helper", window, anchor)
	if took := time.Since(began); took > limit {
		t.Fatalf("the method lead took %v", took)
	}
	if !l.Resolved() || len(l.Targets) != 1 || l.Targets[0].Path != "app/job.py" {
		t.Fatalf("lead %+v", l)
	}
}

// A source of many comparisons and names in one statement costs the lead
// reader one pass: TypeScript arrays of 1,500 "helper < b" and 1,200
// "c > (helper)" (each "<" or "(" no longer reads to the statement's end or
// start looking for a type list) and a Python list naming a function 7,000 times (each name no
// longer reads to the line's end looking for an "=") resolve a definition
// lead in time, and a Python method whose closed world holds 199 such
// tuples. A type list is read up to maxTypeList tokens.
func TestScriptLeadsReadStatementsOfManyAnglesAndNamesInTime(t *testing.T) {
	ts := "export function helper(x: number) {\n  return x;\n} // helper end\n\nexport const v = [" + strings.Repeat("helper < b, ", 1500) + "];\nexport const w = [" + strings.Repeat("c > (helper), ", 1200) +
		"];\n\nexport function run(x: number) {\n  return helper(x);\n}\n"
	py := "def helper(x):\n    return x  # helper end\n\n\nv = [" + strings.Repeat("helper, ", 7000) + "]\n\n\ndef run(x):\n    return helper(x)\n"
	s := leadStage(t, treeJob(t, map[string]string{"app/run.ts": ts, "app/run.py": py}))
	limit := 2 * time.Second
	if raceDetector {
		limit = time.Minute
	}
	for _, p := range []string{"app/run.ts", "app/run.py"} {
		if leadTokens(p, map[string]string{"app/run.ts": ts, "app/run.py": py}[p]) == nil {
			t.Fatalf("%s: no tokens", p)
		}
		window, anchor := leadWindow(t, s, p, "return helper(x)", 0)
		began := time.Now()
		l := resolveOne(t, s, record.LeadNeedDefinition, "helper", window, anchor)
		if took := time.Since(began); took > limit {
			t.Fatalf("%s: the lead took %v", p, took)
		}
		if !l.Resolved() || len(l.Targets) != 1 || l.Targets[0].Path != p || l.Targets[0].Start != 1 {
			t.Fatalf("%s: lead %+v", p, l)
		}
	}
	// A Python method's closed world reads each source's occurrences of the
	// name: 199 sources naming it 7,000 times in one tuple each.
	tree := map[string]string{"app/job.py": pyJob}
	for k := range maxWorldFiles - 1 {
		tree[fmt.Sprintf("app/names%03d.py", k)] = "v = " + strings.Repeat("helper, ", 7000) + "0\n"
	}
	long := leadTokens("app/long.ts", "f<"+strings.Repeat("A, ", maxTypeList)+"B>(x);\n")
	if open := slices.IndexFunc(long, func(x callToken) bool { return x.text == "<" }); skipGenerics(long, open) != -1 || genericsStart(long, len(long)-5) != -1 {
		t.Fatalf("a type list past maxTypeList tokens read")
	}
	s = leadStage(t, treeJob(t, tree))
	window, anchor := leadWindow(t, s, "app/job.py", "return self.helper(x)", 0)
	began := time.Now()
	l := resolveOne(t, s, record.LeadNeedDefinition, "helper", window, anchor)
	if took := time.Since(began); took > 5*limit {
		t.Fatalf("the method lead took %v", took)
	}
	if !l.Resolved() || len(l.Targets) != 1 || l.Targets[0].Path != "app/job.py" {
		t.Fatalf("lead %+v", l)
	}
}

// The world's word search finds a name as a whole word only, but wherever
// a token of it may stand: after a number (0x1A, a token after 0x1), a
// string's quote, a sign or a non-ASCII byte; not inside a longer name.
func TestLeadWorldWordSearch(t *testing.T) {
	for _, c := range []struct {
		text, word string
		holds      bool
	}{
		{"return rate(2);", "rate", true},
		{"generate(2); rates; rate_limit; _rate", "rate", false},
		{"0rate", "rate", true},
		{"x0rate", "rate", true},
		{"$rate é rateé", "rate", true},
		{"obj['helper'] = f", "helper", true},
		{"Base.prototype[k] = f", "prototype", true},
		{"prototypes", "prototype", false},
		{"x['__proto__'] = y", "__proto__", true},
		{"", "rate", false},
	} {
		if got := holdsWord(c.text, c.word); got != c.holds {
			t.Errorf("holdsWord(%q, %q) = %v, want %v", c.text, c.word, got, c.holds)
		}
	}
}

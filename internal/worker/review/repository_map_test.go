package review

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/reposettings"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/govet"
	"github.com/jihoon22-lee/CODEYE/internal/worker/opencode"
	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
	reviewpack "github.com/jihoon22-lee/CODEYE/prompts/review"
)

// mapJob is the modules fixture with a library package of more code than
// one request holds, which gateway.go calls.
func mapJob(t *testing.T) analysis.Job {
	return modulesJob(t, func(root string) {
		lib := filepath.Join(root, "lib")
		if err := os.MkdirAll(lib, 0o700); err != nil {
			t.Fatal(err)
		}
		for i := range 20 {
			var b strings.Builder
			fmt.Fprintf(&b, "// Package lib holds helpers.\npackage lib\n\n// Helper%d returns its input.\nfunc Helper%d(v int) int {\n", i, i)
			for k := range 120 {
				fmt.Fprintf(&b, "\tv = v + %d // step %d keeps the value moving\n", k, k)
			}
			fmt.Fprintf(&b, "\treturn v\n}\n\n// Box%d holds a value.\ntype Box%d struct{ V int }\n", i, i)
			if err := os.WriteFile(filepath.Join(lib, fmt.Sprintf("lib%02d.go", i)), []byte(b.String()), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		gw := filepath.Join(root, "gateway.go")
		src, err := os.ReadFile(gw)
		if err != nil {
			t.Fatal(err)
		}
		text := strings.Replace(string(src), "package gateway\n", "package gateway\n\nimport \"example.test/modules/lib\"\n\n// Step forwards one value.\nfunc Step(v int) int { return lib.Helper7(v) }\n", 1)
		if err := os.WriteFile(gw, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	})
}

// TC-855: with repository_map a request that leaves code out carries the
// map in the room it leaves: the files with what the request sent of each,
// the declarations of the lines it did not send, and the call bindings
// (gateway.go → the library file it calls). The record keeps the counts and
// the map instruction goes with the map; without the option the request is
// the one before it.
func TestRepositoryMapTakesTheRoomLeft(t *testing.T) {
	budget := Budget{RequestBytes: 80000}
	run := func(opts opencode.ReviewOptions) (*scriptedCaller, record.Record) {
		j := mapJob(t)
		f := &scriptedCaller{script: optionScript(t, nil)}
		runRoleWith(t, j, Handler{Static: vetStub{obs: gatewayObservation}, Caller: optionsCaller{f, opts}, Budget: budget}, "1.27.4")
		return f, readRecord(t, j, "investigate")
	}
	f, inv := run(opencode.ReviewOptions{RepositoryMap: true})
	m := inv.RepositoryMap
	if m == nil || m.State != record.MapSent || m.Files == 0 || m.Symbols == 0 || m.Relations == 0 || m.Bytes == 0 || m.Bytes > mapCap(budget.limits().request) {
		t.Fatalf("map %+v", m)
	}
	var first opencode.Request
	for _, q := range f.requests {
		if q.Role == record.StageInvestigate {
			first = q
			break
		}
	}
	in := decodeAs[investigateInput](t, first)
	rm := in.Scope.RepositoryMap
	if rm == nil || len(rm.Files) != m.Files || !strings.Contains(first.Instructions, "저장소 지도 지침") || !slices.Contains(inv.Calls[0].PackFiles, reviewpack.MapFile) {
		t.Fatalf("request map %v", rm != nil)
	}
	if !slices.ContainsFunc(rm.Relations, func(r repoMapRelation) bool {
		return r.From == "gateway.go" && strings.HasPrefix(r.To, "lib/") && r.Symbol == "Helper7"
	}) {
		t.Fatalf("relations %+v", rm.Relations)
	}
	for _, f := range rm.Files {
		if f.Sent == mapWhole && len(f.Symbols) > 0 {
			t.Fatalf("a file sent whole repeats its symbols: %s", f.Path)
		}
	}
	if n, _ := json.Marshal(rm); len(n) != m.Bytes {
		t.Fatalf("bytes %d, record %d", len(n), m.Bytes)
	}
	// Off: no map, no instruction, no record field.
	f, inv = run(opencode.ReviewOptions{})
	for _, q := range f.requests {
		if strings.Contains(string(q.Input), "repository_map") || strings.Contains(q.Instructions, "저장소 지도 지침") {
			t.Fatal("a request without the option carries the map")
		}
	}
	if inv.RepositoryMap != nil || inv.ReviewOptions != nil {
		t.Fatal("a record without the option names the map")
	}
}

// trimMap takes off the last files' symbols, then the last relations, then
// the last files, counting each, and stays within the limit.
func TestTrimMap(t *testing.T) {
	m := repoMapInput{}
	for i := range 30 {
		p := fmt.Sprintf("pkg/f%02d.go", i)
		m.Files = append(m.Files, repoMapFile{Path: p, Module: "go:pkg", Sent: mapAbsent, Symbols: []repoMapSymbol{{Name: "Func", Kind: "function", Line: 3}, {Name: "Type", Kind: "type", Line: 9}}})
		if i > 0 {
			m.Relations = append(m.Relations, repoMapRelation{From: "pkg/f00.go", To: p, Symbol: "Func"})
		}
	}
	full := mapBytes(m)
	out, trim := trimMap(m, full)
	if trim != (record.MapTrim{}) || out.Trimmed {
		t.Fatal("a map within its limit was trimmed")
	}
	out, trim = trimMap(m, full-200)
	if trim.Symbols == 0 || trim.Relations != 0 || trim.Files != 0 || mapBytes(out) > full-200 || out.Files[0].Symbols == nil {
		t.Fatalf("symbols first: %+v", trim)
	}
	out, trim = trimMap(m, 1500)
	if trim.Files == 0 || mapBytes(out) > 1500 || !out.Trimmed {
		t.Fatalf("files last: %+v (%d bytes)", trim, mapBytes(out))
	}
	for _, r := range out.Relations {
		if !slices.ContainsFunc(out.Files, func(f repoMapFile) bool { return f.Path == r.To }) {
			t.Fatal("a relation names a file trimmed away")
		}
	}
}

// The declaration table names top-level declarations by language and only
// identifiers the map may show.
func TestMapDeclarations(t *testing.T) {
	cases := map[string]struct {
		text string
		want []string
	}{
		"a.go":   {"package a\n\ntype T struct{}\n\nfunc (t *T) Run() {}\n\nfunc New() *T { return nil }\n", []string{"T", "T.Run", "New"}},
		"a.py":   {"import os\n\nclass Store:\n    def get(self):\n        pass\n\nasync def fetch():\n    pass\n", []string{"Store", "fetch"}},
		"a.ts":   {"export function load() {}\nexport const save = async (x: number) => x\nclass Cache {}\n", []string{"load", "save", "Cache"}},
		"A.java": {"package p;\npublic final class Account {\n  void open() {}\n}\n", []string{"Account"}},
		"a.rs":   {"pub fn open() {}\npub(crate) struct Pool;\nimpl Pool {\n    fn get() {}\n}\n", []string{"open", "Pool"}},
		"a.c":    {"#include <x.h>\nstatic int count(const char *s)\n{\n  return 0;\n}\nint total(void);\n", []string{"count"}},
	}
	for p, c := range cases {
		var got []string
		for _, s := range declarations(p, c.text) {
			got = append(got, s.Name)
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", p, got, c.want)
		}
	}
}

// mapStage is a whole-run investigation stage over tree for computing its
// repository map, with the secrets screen's withheld and not-shown-read
// files and the repository settings' exclude list (yaml; "" for none).
func mapStage(t *testing.T, tree map[string]string, withheld, unread []string, yaml string) *roleStage {
	t.Helper()
	j := treeJob(t, tree)
	if yaml != "" {
		s, reason := reposettings.Parse([]byte(yaml), reposettings.Catalog{govet.AnalyzerID: ""})
		if reason != "" || len(s.Rejected) != 0 {
			t.Fatalf("settings refused: %s %+v", reason, s.Rejected)
		}
		s = reposettings.Resolve(s, j.Scope, j.Snapshot.Manifest)
		a := reposettings.Build(s, j.Scope)
		j.Scope, j.RepositorySettings = a.Effective, a
	}
	screen := secretScreen{state: screenApplied, withheld: map[string]bool{}, unread: map[string]bool{}}
	for _, p := range withheld {
		screen.withheld[p] = true
	}
	for _, p := range unread {
		screen.unread[p] = true
	}
	view := j.ReviewView()
	return &roleStage{h: Handler{Static: vetStub{}}, ctx: WithAttemptSourceIndex(t.Context(), view), j: view, full: &j,
		task: "review.investigate", role: record.StageInvestigate, screen: screen}
}

// secretShapedName is an identifier the credential detector matches,
// assembled at run time so no key-shaped literal is in the source.
func secretShapedName() string { return "gh" + "p_" + strings.Repeat("Tk", 10) }

// TC-867: a file the review may not show gives the map no path, no symbol
// and no relation. One the secrets screen withholds, one it did not show
// read and one whose text holds a credential-shaped name are counted
// (hidden_files); one the repository settings exclude is outside the
// review's view and is neither named nor counted (A114, A118 repository map). The files
// the review may show are mapped with their relations.
func TestMapLeavesUnshownFilesOut(t *testing.T) {
	leak := secretShapedName()
	tree := map[string]string{
		"go.mod":           "module example.test/m\n\ngo 1.22\n",
		"app/app.go":       "package app\n\nimport (\n\t\"example.test/m/held\"\n\t\"example.test/m/lib\"\n\t\"example.test/m/skip\"\n\t\"example.test/m/unread\"\n)\n\n// Run adds the parts.\nfunc Run() int {\n\treturn held.Held() + unread.Unread() + skip.Skip() + lib.Shown()\n}\n",
		"held/held.go":     "package held\n\n// Held is withheld.\nfunc Held() int { return 1 }\n\n// HeldType is withheld.\ntype HeldType struct{}\n",
		"unread/unread.go": "package unread\n\n// Unread was not shown read.\nfunc Unread() int { return 2 }\n",
		"skip/skip.go":     "package skip\n\n// Skip is excluded by the settings.\nfunc Skip() int { return 3 }\n",
		"lib/lib.go":       "package lib\n\n// Shown is mapped.\nfunc Shown() int { return 4 }\n",
		"token/token.go":   "package token\n\n// " + leak + " has a credential-shaped name.\nfunc " + leak + "() int { return 5 }\n",
	}
	s := mapStage(t, tree, []string{"held/held.go"}, []string{"unread/unread.go"}, "version: \"1\"\nexclude:\n  - skip/skip.go\n")
	m, _, err := s.repositoryMap(nil)
	if err != nil || m == nil {
		t.Fatalf("map %v %v", m, err)
	}
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	for _, unseen := range []string{"held", "Held", "HeldType", "unread", "Unread", "skip", "Skip", "token", leak} {
		if strings.Contains(string(b), unseen) {
			t.Errorf("the map names %q: %s", unseen, b)
		}
	}
	if m.HiddenFiles != 3 {
		t.Errorf("hidden files %d, want 3", m.HiddenFiles)
	}
	if !slices.ContainsFunc(m.Relations, func(r repoMapRelation) bool {
		return r.From == "app/app.go" && r.To == "lib/lib.go" && r.Symbol == "Shown"
	}) ||
		!slices.ContainsFunc(m.Files, func(f repoMapFile) bool { return f.Path == "lib/lib.go" && len(f.Symbols) == 1 }) {
		t.Errorf("the shown files are not mapped: %s", b)
	}
}

// TC-868: the map shows no credential-shaped name of a file the review may
// show: the declaration reader and the relation filter (mapName) leave it
// out, and the other names of the file stay.
func TestMapNamesSkipCredentialShapedNames(t *testing.T) {
	leak := secretShapedName()
	if !record.Sensitive([]byte(leak)) {
		t.Fatal("the assembled name is not credential-shaped")
	}
	text := "package lib\n\nfunc " + leak + "() {}\n\ntype " + leak + "Box struct{}\n\nfunc Plain() {}\n"
	var got []string
	for _, sym := range declarations("lib/lib.go", text) {
		got = append(got, sym.Name)
	}
	if !slices.Equal(got, []string{"Plain"}) {
		t.Fatalf("declarations %v", got)
	}
	if mapName(leak) || mapName("Box."+leak) || !mapName("Box.Plain") {
		t.Fatal("relation names")
	}
}

// TC-855: a file's relations past mapFileRelation are left out and the
// computation is recorded as bounded.
func TestMapRelationsPerFileAreBounded(t *testing.T) {
	tree := map[string]string{"go.mod": "module example.test/m\n\ngo 1.22\n"}
	var calls []string
	for i := range mapFileRelation + 3 {
		tree[fmt.Sprintf("lib/f%02d.go", i)] = fmt.Sprintf("package lib\n\n// F%02d returns a number.\nfunc F%02d() int { return %d }\n", i, i, i)
		calls = append(calls, fmt.Sprintf("lib.F%02d()", i))
	}
	tree["app/app.go"] = "package app\n\nimport \"example.test/m/lib\"\n\n// Run adds them.\nfunc Run() int {\n\treturn " + strings.Join(calls, " + ") + "\n}\n"
	m, bounded, err := mapStage(t, tree, nil, nil, "").repositoryMap(nil)
	if err != nil || m == nil {
		t.Fatalf("map %v %v", m, err)
	}
	if len(m.Relations) != mapFileRelation || !bounded {
		t.Fatalf("relations %d, bounded %v", len(m.Relations), bounded)
	}
	small := map[string]string{"go.mod": tree["go.mod"], "lib/f00.go": tree["lib/f00.go"],
		"app/app.go": "package app\n\nimport \"example.test/m/lib\"\n\n// Run calls one.\nfunc Run() int { return lib.F00() }\n"}
	if m, bounded, err := mapStage(t, small, nil, nil, "").repositoryMap(nil); err != nil || bounded || len(m.Relations) != 1 {
		t.Fatalf("one relation: %+v %v %v", m, bounded, err)
	}
}

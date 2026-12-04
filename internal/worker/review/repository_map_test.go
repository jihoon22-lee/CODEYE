package review

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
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

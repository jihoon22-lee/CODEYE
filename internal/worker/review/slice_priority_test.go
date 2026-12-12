package review

import (
	"fmt"
	"slices"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
)

// reviewCursor is a file with one window; the scheduler reads only its
// module, class, tier and window.
func reviewCursor(module, path, class string, tier int) *coverageCursor {
	f := record.ScopeFile{Path: path, Module: module, Class: class, Rank: record.RankSource, StartLine: 1, PlannedLines: 10, PlannedBytes: 400, TotalLines: 10}
	if class == record.ClassSecondary {
		f.Secondary = record.ReasonSecondaryPath + ":fixtures"
	}
	return &coverageCursor{file: f, tier: tier, windows: []record.ScopeFile{f}}
}

// largeProductWithTestInputs is a primary module of 40 files the overview
// already showed one file of, and 30 small test-input modules of three
// ecosystems with their own manifests.
func largeProductWithTestInputs() (cursors []*coverageCursor, overview []record.ScopeFile, secondaryModules []string) {
	for i := range 40 {
		cursors = append(cursors, reviewCursor("go:.", fmt.Sprintf("core/f%02d.go", i), record.ClassPrimary, tierChanged))
	}
	overview = []record.ScopeFile{{Path: "core/main.go", Module: "go:."}}
	for i := range 30 {
		eco, ext := []string{"python", "javascript", "rust"}[i%3], []string{"py", "js", "rs"}[i%3]
		module := fmt.Sprintf("%s:fixtures/case%02d", eco, i)
		secondaryModules = append(secondaryModules, module)
		cursors = append(cursors, reviewCursor(module, fmt.Sprintf("fixtures/case%02d/input.%s", i, ext), record.ClassSecondary, tierChanged))
	}
	return
}

// TC-1220 (docs/REVIEW.md#검토-우선순위): while a primary window is unassigned
// no slot goes to a secondary one, even to the first window of a module no
// slot or overview has shown.
func TestPrimaryWindowsFillSlotsBeforeSecondary(t *testing.T) {
	cursors, overview, _ := largeProductWithTestInputs()
	doc := record.ScopeDoc{Limits: record.ScopeLimits{MaxFiles: sliceMaxFiles, MaxBytes: sliceMaxBytes, Slots: 6}}
	doc.Overview.Files = overview
	scheduleCoverageWithin(&doc, cursors, map[string][]record.Excerpt{"core/main.go": {{}}}, nil)
	primarySlots := (40 + sliceMaxFiles - 1) / sliceMaxFiles
	if len(doc.Slices) != 6 {
		t.Fatalf("%d slots", len(doc.Slices))
	}
	for i, s := range doc.Slices {
		want := record.ClassPrimary
		if i >= primarySlots {
			want = record.ClassSecondary
		}
		if s.Class != want {
			t.Fatalf("slot %d (%s) is %s, want %s", i+1, s.Key, s.Class, want)
		}
		for _, f := range s.Files {
			if f.Class != want {
				t.Fatalf("slot %d holds %s file %s", i+1, f.Class, f.Path)
			}
		}
	}
	for _, c := range cursors {
		if c.file.Class == record.ClassPrimary && len(c.windows) != 0 {
			t.Fatalf("primary %s not assigned while secondary slots were used", c.file.Path)
		}
	}
}

// TC-1221: with room for every slot nothing is dropped; the secondary
// modules follow the primary windows, each module reached.
func TestSecondaryModulesStillReachedWithRoom(t *testing.T) {
	cursors, overview, secondaryModules := largeProductWithTestInputs()
	doc := record.ScopeDoc{Limits: record.ScopeLimits{MaxFiles: sliceMaxFiles, MaxBytes: sliceMaxBytes, Slots: 40}}
	doc.Overview.Files = overview
	scheduleCoverageWithin(&doc, cursors, nil, nil)
	reached := map[string]bool{}
	seenSecondary := false
	for _, s := range doc.Slices {
		if s.Class == record.ClassSecondary {
			seenSecondary = true
			for _, m := range s.Modules {
				reached[m] = true
			}
		} else if seenSecondary {
			t.Fatalf("primary slot %s after a secondary slot", s.Key)
		}
	}
	for _, m := range secondaryModules {
		if !reached[m] {
			t.Errorf("%s never reached", m)
		}
	}
	for _, c := range cursors {
		if len(c.windows) != 0 {
			t.Errorf("%s left unassigned", c.file.Path)
		}
	}
}

// TC-1222: pull-request tiers stay ahead of class: a neighbor primary window
// does not precede a changed secondary one.
func TestTierStaysAheadOfClass(t *testing.T) {
	cursors := []*coverageCursor{
		reviewCursor("go:.", "a/changed_input.go", record.ClassSecondary, tierChanged),
		reviewCursor("go:.", "a/neighbor.go", record.ClassPrimary, tierNeighbor),
		reviewCursor("go:.", "b/changed.go", record.ClassPrimary, tierChanged),
		reviewCursor("go:.", "b/other_input.go", record.ClassSecondary, tierOther),
		reviewCursor("go:.", "b/other.go", record.ClassPrimary, tierOther),
	}
	doc := record.ScopeDoc{Limits: record.ScopeLimits{MaxFiles: sliceMaxFiles, MaxBytes: sliceMaxBytes, Slots: 10}}
	scheduleCoverageWithin(&doc, cursors, nil, nil)
	var got []string
	for _, s := range doc.Slices {
		for _, f := range s.Files {
			got = append(got, f.Path)
		}
	}
	want := []string{"b/changed.go", "a/changed_input.go", "a/neighbor.go", "b/other.go", "b/other_input.go"}
	if !slices.Equal(got, want) {
		t.Fatalf("order %v, want %v", got, want)
	}
}

// TC-1223: the plan packs primary chunks before secondary ones, the order the
// run-time scheduler follows (TestPrimaryWindowsFillSlotsBeforeSecondary).
func TestPlannedSlotsPackPrimaryBeforeSecondary(t *testing.T) {
	files := map[string]int64{"go.mod": 40}
	for i := range 40 {
		files[fmt.Sprintf("core/f%02d.go", i)] = 900
	}
	for i := range 12 {
		files[fmt.Sprintf("fixtures/case%02d/pyproject.toml", i)] = 40
		files[fmt.Sprintf("fixtures/case%02d/input.py", i)] = 600
	}
	plan := planSlices(syntheticManifest(files), domain.Scope{Kind: "full"}, record.DefaultSecondary)
	seenSecondary := false
	for _, s := range plan.Slices {
		if s.Class == record.ClassSecondary {
			seenSecondary = true
		} else if seenSecondary {
			t.Fatalf("plan slot %s is primary after a secondary slot", s.Key)
		}
	}
	if !seenSecondary || len(plan.Slices) == 0 {
		t.Fatalf("%d planned slots without secondary", len(plan.Slices))
	}
}

// TC-1224: a root module whose eligible files are all test input is ordered
// with the secondary modules and a mixed root module gives its own files
// before any test input of any module.
func TestRootModuleOfTestInputIsSecondary(t *testing.T) {
	files := map[string]int64{
		"core/go.mod": 40, "core/a.go": 200, "core/b.go": 200,
		"package.json": 40, "fixtures/js/a.js": 100, "fixtures/js/b.js": 100,
		"pyproject.toml": 40, "app.py": 100, "app2.py": 100, "fixtures/py/case.py": 100,
		"fixtures/rs/Cargo.toml": 40, "fixtures/rs/src/lib.rs": 100,
	}
	g := planCodeGroups(syntheticManifest(files), domain.Scope{Kind: "full"}, record.DefaultSecondary)
	order := map[string]int{}
	for i, k := range g.order {
		order[moduleID(k)] = i
	}
	for _, secondary := range []string{"javascript:.", "rust:fixtures/rs"} {
		for _, primary := range []string{"go:core", "python:."} {
			if order[secondary] < order[primary] {
				t.Errorf("%s visited before %s: %v", secondary, primary, g.order)
			}
		}
	}
	var visited []string
	for e := range g.orderedFiles() {
		visited = append(visited, e.Path)
	}
	for _, own := range []string{"app.py", "app2.py", "core/a.go", "core/b.go"} {
		for _, input := range []string{"fixtures/py/case.py", "fixtures/js/a.js", "fixtures/rs/src/lib.rs"} {
			if slices.Index(visited, own) > slices.Index(visited, input) {
				t.Errorf("%s visited after %s: %v", own, input, visited)
			}
		}
	}
}

func TestModuleClassOfFileCounts(t *testing.T) {
	r := record.DefaultSecondary
	for _, c := range []struct {
		module            string
		eligible, secondy int
		want              string
	}{
		{"javascript:.", 24, 24, record.ClassSecondary},
		{"python:.", 94, 50, record.ClassPrimary},
		{"python:.", 0, 0, record.ClassPrimary},
		{"go:.", 3, 0, record.ClassPrimary},
		{"rust:fixtures/rs", 2, 0, record.ClassSecondary},
	} {
		if got := r.ModuleClassOf(c.module, c.eligible, c.secondy); got != c.want {
			t.Errorf("%s %d/%d: %s, want %s", c.module, c.secondy, c.eligible, got, c.want)
		}
	}
	if !r.ModuleClassValid("javascript:.", record.ClassPrimary, 24, 24) || !r.ModuleClassValid("javascript:.", record.ClassSecondary, 24, 24) ||
		r.ModuleClassValid("python:.", record.ClassSecondary, 94, 50) || r.ModuleClassValid("rust:fixtures/rs", record.ClassPrimary, 2, 0) {
		t.Fatal("class validity")
	}
}

// TC-1225: the stored scope reports a root module of test input secondary and
// a mixed one primary, and decodes.
func TestScopeReportsRootModuleOfTestInputSecondary(t *testing.T) {
	tree := map[string]string{
		"core/go.mod": "module example.org/core\n\ngo 1.23\n", "core/a.go": "package core\n\nfunc A() int { return 1 }\n",
		"package.json": "{}\n", "fixtures/js/a.js": "export const a = 1;\n", "fixtures/js/b.js": "export const b = 2;\n",
		"pyproject.toml": "[project]\nname = \"x\"\n", "app.py": "def run():\n    return 1\n", "fixtures/py/case.py": "x = 1\n",
		// A root module of generated files only: ordered by path, reported
		// by what the files hold.
		"Cargo.toml": "[package]\nname = \"gen\"\n", "src/api.rs": "// @generated\npub fn f() {}\n",
	}
	j := treeJob(t, tree)
	s := &roleStage{h: Handler{Static: vetStub{}, Budget: smallBudget}, ctx: t.Context(), j: j, role: record.StageLeads}
	doc, r := s.scopeDoc()
	if r != nil {
		t.Fatalf("scope %+v", r)
	}
	classes := map[string]string{}
	var ids []string
	for _, m := range doc.Modules {
		classes[m.ID] = m.Class
		ids = append(ids, m.ID)
	}
	if classes["javascript:."] != record.ClassSecondary || classes["python:."] != record.ClassPrimary || classes["go:core"] != record.ClassPrimary || classes["rust:."] != record.ClassSecondary {
		t.Fatalf("classes %v", classes)
	}
	if slices.Index(ids, "javascript:.") < slices.Index(ids, "python:.") {
		t.Fatalf("module order %v", ids)
	}
	art, err := persistScope(j, doc)
	if err != nil || art.Path == "" {
		t.Fatal(err)
	}
	if _, err := record.DecodeScope(mustRead(t, scopePath(j)), scopeExpect(j)); err != nil {
		t.Fatal(err)
	}
}

// TC-1223: the slot estimate keeps the visit order it had, so the planned slot
// count (and with it the task keys of a pinned retry) does not depend on how the
// overview now orders mixed and test-input-only modules; where no module mixes
// the classes the two orders are the same.
func TestEstimateOrderMatchesOverviewWithoutMixedModules(t *testing.T) {
	files := map[string]int64{"go.mod": 40, "a/a.go": 300, "b/b.go": 300, "pkg/mod/go.mod": 40, "pkg/mod/m.go": 300, "web/package.json": 40, "web/x.ts": 200}
	for i := range 5 {
		files[fmt.Sprintf("fixtures/m%d/go.mod", i)] = 40
		files[fmt.Sprintf("fixtures/m%d/main.go", i)] = 300
	}
	for _, changed := range [][]string{nil, {"a/a.go", "fixtures/m1/main.go"}} {
		g := planCodeGroupsFor(syntheticManifest(files), domain.Scope{Kind: "full"}, record.DefaultSecondary, changed)
		var now, estimate []string
		for e := range g.orderedFiles() {
			now = append(now, e.Path)
		}
		for e := range g.forEstimate().orderedFiles() {
			estimate = append(estimate, e.Path)
		}
		if !slices.Equal(now, estimate) {
			t.Fatalf("overview %v, estimate %v", now, estimate)
		}
	}
}

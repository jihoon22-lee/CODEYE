package rustpack

import "testing"

// TC-1382: the clippy group table holds every lint of the measured release
// once, in the groups clippy lists, and the tidy-up lints are those of the
// style, complexity and pedantic groups and rustc's style and unused locals.
func TestClippyGroupsTable(t *testing.T) {
	counts := map[string]int{}
	for _, g := range clippyGroups {
		counts[g]++
	}
	want := map[string]int{"cargo": 5, "complexity": 144, "correctness": 67, "nursery": 52, "pedantic": 145, "perf": 38, "restriction": 135, "style": 159, "suspicious": 85}
	for g, n := range want {
		if counts[g] != n {
			t.Errorf("group %s: %d lints, want %d", g, counts[g], n)
		}
	}
	if len(counts) != len(want) {
		t.Errorf("groups %v", counts)
	}
	for rule, tidy := range map[string]bool{
		"clippy::needless_return": true, "clippy::too_many_arguments": true, "clippy::doc_markdown": true,
		"clippy::eq_op": false, "clippy::await_holding_lock": false, "clippy::redundant_clone": false, "clippy::todo": false, "clippy::needless_collect": false,
		"non_snake_case": true, "unused_variables": true, "unused_imports": true, "unused_mut": true,
		"dead_code": false, "unused_must_use": false, "unused_assignments": false, "E0308": false, "clippy::not_a_lint": false,
	} {
		if TidyLint(rule) != tidy {
			t.Errorf("%s: tidy %v, want %v", rule, !tidy, tidy)
		}
	}
}

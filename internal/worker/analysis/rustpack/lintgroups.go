package rustpack

import (
	_ "embed"
	"slices"
	"strings"
)

// clippyGroupsText is the group of every clippy lint, as the clippy release
// the pack was measured with lists it (`clippy-driver -W help`, "Lint groups
// loaded by this crate", clippy 0.1.99): "group lint" lines.
//
//go:embed clippy_groups.txt
var clippyGroupsText string

var clippyGroups = func() map[string]string {
	out := map[string]string{}
	for _, line := range strings.Split(clippyGroupsText, "\n") {
		group, lint, ok := strings.Cut(line, " ")
		if ok && !strings.HasPrefix(line, "#") {
			out["clippy::"+lint] = group
		}
	}
	return out
}()

// ClippyGroup is the clippy group of a lint ("clippy::needless_return" is
// style), or "" for a lint the table does not name (another release, a
// rustc lint).
func ClippyGroup(rule string) string { return clippyGroups[rule] }

// clippyTidyGroups are the clippy groups whose lints say how code is
// written, not that it is wrong: idiom (style), a simpler form
// (complexity) and the strict, opt-in pedantic group. correctness and
// suspicious lints indicate defects; perf, restriction, nursery and cargo
// keep their place.
var clippyTidyGroups = []string{"style", "complexity", "pedantic"}

// rustcTidyLints are the rustc lints about how code is written: its
// nonstandard-style group (names) and the unused local names and imports of
// its unused group. dead_code (unused items), unused_must_use (a result not
// checked) and unused_assignments (a value overwritten before it is read)
// stay defect-indicating.
var rustcTidyLints = []string{"non_camel_case_types", "non_snake_case", "non_upper_case_globals", "unused_imports", "unused_variables", "unused_mut"}

// TidyLint reports a rustc or clippy lint about how code is written rather
// than a defect (docs/ANALYZERS.md#결함과-코드-정리).
func TidyLint(rule string) bool {
	return slices.Contains(clippyTidyGroups, ClippyGroup(rule)) || slices.Contains(rustcTidyLints, rule)
}

package record

import (
	"fmt"
	"slices"
	"strings"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
)

// HypothesisNotShipped reports an interpretation hypothesis about material
// that is not shipped code: every tool diagnostic it relates to is located on
// a test, example, benchmark, generated or vendored path (PathClass of the
// path observationPath gives; a diagnostic without a location or an unknown
// one is not on such a path), and every code or test excerpt it cites is on
// one too. A hypothesis that relates to a diagnostic of shipped code, or
// cites shipped code, is about shipped code. Only the hypothesis's own
// observations and evidence count, not the excerpts its verification added.
// The report lists such a hypothesis with the items of secondary paths and
// does not count it as an action item (docs/REPORT.md#조치-항목-우선-배치).
// The caller applies the decision only when the scope holds shipped code
// (ShippedSourceIn).
func (c Candidate) HypothesisNotShipped(observationPath func(id string) (string, bool), catalog map[string]Excerpt) bool {
	if c.Origin != StageInterpret || len(c.ObservationIDs) == 0 {
		return false
	}
	for _, id := range c.ObservationIDs {
		if p, ok := observationPath(id); !ok || PathClass(p) == "" {
			return false
		}
	}
	for _, id := range c.Evidence {
		e, ok := catalog[id]
		if ok && (e.Kind == "code" || e.Kind == "test") && PathClass(e.Path) == "" {
			return false
		}
	}
	return true
}

// PackSetsAside reports a review instruction pack that set candidates aside
// (2.10 and later): the earlier packs verified every candidate.
func PackSetsAside(version string) bool {
	var major, minor int
	if _, err := fmt.Sscanf(version, "%d.%d.", &major, &minor); err != nil {
		return false
	}
	return major > 2 || major == 2 && minor >= 10
}

// ShippedSourceIn reports whether the reviewable scope holds at least one
// source file that is shipped code (by PathClass). It is a pure function of
// the snapshot's included file paths, the run scope and, for a pull request,
// the changed files the run is judged by. When it is false the non-shipped
// code is the subject (an examples-only repository, a pull request that
// changes only tests): nothing is set aside.
func ShippedSourceIn(paths []string, scope domain.Scope, pullRequest bool, changed []string) bool {
	if scope.Kind == "" {
		scope = domain.Scope{Kind: "full"}
	}
	for _, p := range paths {
		if pullRequest && !slices.Contains(changed, p) {
			continue
		}
		if SourceKind(p) == "code" && PathClass(p) == "" && scopeHas(scope, p) {
			return true
		}
	}
	return false
}

// scopeHas reports whether a snapshot path lies in the run scope.
func scopeHas(scope domain.Scope, name string) bool {
	switch scope.Kind {
	case "full":
		return true
	case "paths":
		for _, prefix := range scope.Paths {
			if name == prefix || strings.HasPrefix(name, prefix+"/") {
				return true
			}
		}
	}
	return false
}

// SubjectNonShipped is the value of the report's code_review.subject when the
// reviewable scope holds no shipped code (ShippedSourceIn is false). It is
// absent otherwise.
const SubjectNonShipped = "non_shipped"

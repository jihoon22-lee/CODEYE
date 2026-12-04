package reposettings

import (
	"slices"
	"strings"
	"sync"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/source"
)

// ViewExcluded is the manifest exclusion reason the review's view of the
// snapshot gives a file an exclude pattern names (Applied.View). It never
// reaches the stored snapshot manifest.
const ViewExcluded = "repository_settings"

// Exclusion results other than a pattern index.
const (
	NotExcluded    = -2
	OutsideInclude = -1
)

// Applied is the effect of a settings file on one run: the scope it
// analyses and the predicates the review and the report builder share.
// The worker and the report builder derive it from the same Record and the
// run's requested scope (Build), so both sides agree on every path.
type Applied struct {
	// Requested is the run's scope; Effective is the scope after include.
	Requested, Effective domain.Scope
	exclude              []pattern
	include              bool
	rules                map[Rule]bool
	// matched caches the first matching exclude pattern of each path, so a
	// path is matched once per Applied however often it is asked about;
	// steps counts the matching work (glob.go).
	mu      sync.Mutex
	matched map[string]int
	steps   int64
}

// Build is the effect of settings s on a run whose requested scope is
// requested. It is pure: the include and exclude lists are taken as they
// are (Resolve decides them).
func Build(s Settings, requested domain.Scope) *Applied {
	if requested.Kind == "" {
		requested.Kind = "full"
	}
	a := &Applied{Requested: requested, Effective: requested, rules: map[Rule]bool{}, matched: map[string]int{}}
	spent := 0
	for _, p := range s.Exclude {
		if c, why := compilePattern(p); why == "" && spent+c.cost <= MaxPatternCost {
			a.exclude = append(a.exclude, c)
			spent += c.cost
		}
	}
	if eff, ok := intersect(requested, s.Include); ok && len(s.Include) > 0 {
		a.Effective, a.include = eff, true
	}
	for _, r := range s.DisableRules {
		a.rules[r] = true
	}
	return a
}

// Resolve validates settings s against a run (requested scope, snapshot
// manifest m): an include that shares nothing with the requested scope is
// refused, and an include and exclude that together would leave no file
// of the requested scope are both refused, so a file can never make a run
// analyse nothing. It returns the settings to record.
func Resolve(s Settings, requested domain.Scope, m source.Manifest) Settings {
	out := Settings{Exclude: slices.Clone(s.Exclude), Include: slices.Clone(s.Include), DisableRules: slices.Clone(s.DisableRules), Rejected: slices.Clone(s.Rejected)}
	if out.Exclude == nil {
		out.Exclude = []string{}
	}
	if out.Include == nil {
		out.Include = []string{}
	}
	if out.DisableRules == nil {
		out.DisableRules = []Rule{}
	}
	if out.Rejected == nil {
		out.Rejected = []Rejection{}
	}
	if requested.Kind == "" {
		requested.Kind = "full"
	}
	if len(out.Include) > 0 {
		if _, ok := intersect(requested, out.Include); !ok {
			out.Rejected = appendRejection(out.Rejected, Rejection{Entry: KeyInclude, Index: -1, Reason: ReasonIncludeOutsideScope})
			out.Include = []string{}
		}
	}
	if len(out.Include) == 0 && len(out.Exclude) == 0 {
		return out
	}
	before, after := 0, 0
	a := Build(out, requested)
	for _, e := range m.Entries {
		if !analysable(e) || e.Path == FileName || !inScope(e.Path, requested) {
			continue
		}
		before++
		if a.Exclusion(e.Path) == NotExcluded {
			after++
		}
	}
	if before > 0 && after == 0 {
		out.Rejected = appendRejection(out.Rejected, Rejection{Entry: KeyExclude, Index: -1, Reason: ReasonExcludesEverything})
		out.Exclude, out.Include = []string{}, []string{}
	}
	return out
}

func appendRejection(list []Rejection, x Rejection) []Rejection {
	if len(list) >= MaxRejected {
		return list
	}
	return append(list, x)
}

// analysable reports a manifest entry the analysis reads: an included file
// (or LFS pointer) of the snapshot.
func analysable(e source.Entry) bool {
	return (e.Kind == "file" || e.Kind == "lfs_pointer") && e.ExcludedReason == ""
}

// Active reports an effect that changes anything for the run: an include
// that narrows the scope, an exclude pattern or a rule turned off.
func (a *Applied) Active() bool {
	return a != nil && (a.include || len(a.exclude) > 0 || len(a.rules) > 0)
}

// Exclusion is why the settings exclude path: the index of the first
// exclude pattern that matches it, OutsideInclude for a path outside the
// effective scope that the requested scope held, or NotExcluded. The
// settings file itself is never excluded.
func (a *Applied) Exclusion(path string) int {
	if a == nil || path == FileName {
		return NotExcluded
	}
	if a.include && inScope(path, a.Requested) && !inScope(path, a.Effective) {
		return OutsideInclude
	}
	if len(a.exclude) == 0 {
		return NotExcluded
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if i, ok := a.matched[path]; ok {
		return i
	}
	i := NotExcluded
	comps := strings.Split(path, "/")
	for k, p := range a.exclude {
		if p.matchesParts(comps, &a.steps) {
			i = k
			break
		}
	}
	if a.matched == nil {
		a.matched = map[string]int{}
	}
	a.matched[path] = i
	return i
}

// MatchSteps is the matching work done so far (glob.go): a measure that
// does not depend on the machine.
func (a *Applied) MatchSteps() int64 {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.steps
}

// Excludes reports a path the settings exclude.
func (a *Applied) Excludes(path string) bool { return a.Exclusion(path) != NotExcluded }

// RuleDisabled reports a rule the settings turn off for analyzer.
func (a *Applied) RuleDisabled(analyzer, rule string) bool {
	return a != nil && a.rules[Rule{Analyzer: analyzer, Rule: rule}]
}

// Patterns are the exclude patterns in file order.
func (a *Applied) Patterns() []string {
	out := make([]string, len(a.exclude))
	for i, p := range a.exclude {
		out[i] = p.text
	}
	return out
}

// View is manifest m as the review sees it: every analysable file an
// exclude pattern names is excluded with ViewExcluded. Files outside the
// include are left as they are (the effective scope already leaves them
// out). m itself is not changed.
func (a *Applied) View(m source.Manifest) source.Manifest {
	if a == nil || len(a.exclude) == 0 {
		return m
	}
	out := m
	out.Entries = slices.Clone(m.Entries)
	for i, e := range out.Entries {
		if analysable(e) && a.Exclusion(e.Path) >= 0 {
			out.Entries[i].ExcludedReason = ViewExcluded
		}
	}
	return out
}

// CountExcluded is the number of analysable files of m the settings exclude.
func (a *Applied) CountExcluded(m source.Manifest) int {
	n := 0
	for _, e := range m.Entries {
		if analysable(e) && a.Excludes(e.Path) {
			n++
		}
	}
	return n
}

// inScope is pack.PathInScope: a "full" scope holds every path, a "paths"
// scope the paths equal to or below one of its paths.
func inScope(p string, s domain.Scope) bool {
	if s.Kind != "paths" {
		return true
	}
	for _, root := range s.Paths {
		if within(p, root) {
			return true
		}
	}
	return false
}

func within(p, root string) bool {
	root = strings.TrimSuffix(strings.TrimPrefix(root, "./"), "/")
	return root == "" || root == "." || p == root || strings.HasPrefix(p, root+"/")
}

// intersect is the scope a run with requested scope analyses when the
// settings include paths: the include paths for a full run, and the
// overlap of the two path lists for a paths run. The settings file stays
// in scope when the requested scope holds it. ok=false: nothing overlaps.
func intersect(requested domain.Scope, include []string) (domain.Scope, bool) {
	if len(include) == 0 {
		return requested, true
	}
	var paths []string
	if requested.Kind != "paths" {
		paths = slices.Clone(include)
	} else {
		for _, r := range requested.Paths {
			for _, i := range include {
				switch {
				case within(r, i):
					paths = append(paths, r)
				case within(i, r):
					paths = append(paths, i)
				}
			}
		}
	}
	paths = reduce(paths)
	if len(paths) == 0 {
		return requested, false
	}
	if inScope(FileName, requested) && !slices.Contains(paths, FileName) {
		paths = reduce(append(paths, FileName))
	}
	return domain.Scope{Kind: "paths", Paths: paths, ReviewCoverage: requested.ReviewCoverage}, true
}

// reduce sorts paths and drops duplicates and paths below another one.
func reduce(paths []string) []string {
	slices.Sort(paths)
	paths = slices.Compact(paths)
	var out []string
	for _, p := range paths {
		covered := false
		for _, q := range out {
			if within(p, q) {
				covered = true
				break
			}
		}
		if !covered {
			out = append(out, p)
		}
	}
	return out
}

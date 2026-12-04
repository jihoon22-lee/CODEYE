// Package reposettings reads a project's own settings file, .codeye.yml at
// the repository root, and applies it (docs/DECISIONS.md A114). The file
// can only narrow the analysis of its own project: paths to exclude, the
// part of the tree to analyse and analyzer rules to turn off. It never
// reaches permissions, credentials, tools, commands, models, budgets, time
// limits or the secrets analyzer. Every effect is structured data: the
// Record the worker writes into the result manifest and the counts the
// report builder recomputes from it.
package reposettings

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
)

// FileName is the settings file, at the repository root only.
const FileName = ".codeye.yml"

// Version is the only settings file version.
const Version = "1"

// Top-level keys.
const (
	KeyVersion      = "version"
	KeyExclude      = "exclude"
	KeyInclude      = "include"
	KeyDisableRules = "disable_rules"
)

// Reasons an entry of the file is refused (Rejection.Reason).
const (
	ReasonUnknownKey          = "unknown_key"
	ReasonNotAList            = "not_a_list"
	ReasonNotAMap             = "not_a_map"
	ReasonNotAString          = "not_a_string"
	ReasonInvalidPath         = "invalid_path"
	ReasonTooManyItems        = "too_many_items"
	ReasonDuplicate           = "duplicate"
	ReasonUnknownAnalyzer     = "unknown_analyzer"
	ReasonSecretsNotDisabled  = "secrets_not_disableable"
	ReasonInvalidRule         = "invalid_rule"
	ReasonIncludeOutsideScope = "include_outside_run_scope"
	ReasonExcludesEverything  = "excludes_everything"
)

// Entry bounds.
const (
	MaxPatterns     = 100
	MaxIncludePaths = 100
	MaxRules        = 200
	MaxRejected     = 300
	MaxIgnoredFiles = 20
	maxValueBytes   = 128
)

var (
	analyzerPattern = regexp.MustCompile(`^[a-z][a-z0-9_.]{0,63}$`)
	rulePattern     = regexp.MustCompile(`^[A-Za-z0-9@][A-Za-z0-9._:/@-]{0,127}$`)
	keyPattern      = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,64}$`)
)

// Rule is one rule turned off: the analyzer ID of the observations
// (go.vet, python.ruff) and the tool's rule ID.
type Rule struct {
	Analyzer string `json:"analyzer"`
	Rule     string `json:"rule"`
}

// Rejection is one entry of the file that is not applied, and why. Entry
// names the key ("exclude", "include", "disable_rules", "version" or
// "key" for an unknown key); Index is the item's position in its list, -1
// for none. Value is the refused text only when it is short, printable
// text without control or bidirectional formatting characters.
type Rejection struct {
	Entry string `json:"entry"`
	// Analyzer is the disable_rules analyzer a refused rule belongs to.
	Analyzer string `json:"analyzer,omitempty"`
	Index    int    `json:"index"`
	Value    string `json:"value,omitempty"`
	Reason   string `json:"reason"`
}

// Settings is what a file asks for after validation.
type Settings struct {
	Exclude      []string
	Include      []string
	DisableRules []Rule
	Rejected     []Rejection
}

// Catalog names the analyzers of the build: analyzer ID → purpose ("" for
// diagnostics, "metrics", "secrets"). A nil catalog accepts every
// syntactically valid analyzer ID and knows no secrets analyzer.
type Catalog map[string]string

// PurposeSecrets is the secrets analyzer purpose (obsdoc.PurposeSecrets).
const PurposeSecrets = "secrets"

// SafeValue returns s when it may be shown back to a reader, or "".
func SafeValue(s string) string {
	if s == "" || len(s) > maxValueBytes || !utf8.ValidString(s) {
		return ""
	}
	for _, r := range s {
		if unicode.IsControl(r) || bidiControl(r) || r == '`' || r == '<' || r == '>' {
			return ""
		}
	}
	return s
}

// Parse reads raw. A non-empty reason refuses the whole file; otherwise
// Settings holds the valid entries and the refused ones.
func Parse(raw []byte, catalog Catalog) (Settings, string) {
	root, reason := parseYAML(raw)
	if reason != "" {
		return Settings{}, reason
	}
	if root.kind != mappingNode {
		return Settings{}, ReasonNotAMapping
	}
	v, ok := root.values[KeyVersion]
	switch {
	case !ok:
		return Settings{}, ReasonVersionMissing
	case v.kind != scalarNode || v.scalar != Version:
		return Settings{}, ReasonVersionUnknown
	}
	s := Settings{Exclude: []string{}, Include: []string{}, DisableRules: []Rule{}, Rejected: []Rejection{}}
	reject := func(x Rejection) {
		if len(s.Rejected) < MaxRejected {
			x.Value = SafeValue(x.Value)
			s.Rejected = append(s.Rejected, x)
		}
	}
	for _, key := range root.keys {
		n := root.values[key]
		switch key {
		case KeyVersion:
		case KeyExclude:
			spent := 0
			s.Exclude = stringList(n, KeyExclude, MaxPatterns, reject, func(p string) string {
				c, why := compilePattern(p)
				if why == "" && spent+c.cost > MaxPatternCost {
					return ReasonPatternBudget
				}
				spent += c.cost
				return why
			})
		case KeyInclude:
			s.Include = stringList(n, KeyInclude, MaxIncludePaths, reject, includeReason)
			for i, p := range s.Include {
				s.Include[i] = strings.TrimSuffix(p, "/")
			}
		case KeyDisableRules:
			s.DisableRules = rules(n, catalog, reject)
		default:
			x := Rejection{Entry: "key", Index: -1, Reason: ReasonUnknownKey}
			if keyPattern.MatchString(key) {
				x.Value = key
			}
			reject(x)
		}
	}
	return s, ""
}

// includeReason says why an include path is refused ("" when it is a
// relative path under the root, like a run scope path).
func includeReason(p string) string {
	if domain.ValidateEvidencePath(strings.TrimSuffix(p, "/")) == nil {
		return ""
	}
	switch {
	case strings.HasPrefix(p, "/"):
		return ReasonAbsolutePath
	case slices.Contains(strings.Split(p, "/"), ".."):
		return ReasonParentPath
	}
	return ReasonInvalidPath
}

// stringList reads a list of strings; check returns why an item is refused.
func stringList(n *node, entry string, max int, reject func(Rejection), check func(string) string) []string {
	out := []string{}
	if n.kind == scalarNode && n.scalar == "" {
		return out // "key:" with no value: an empty list
	}
	if n.kind != sequenceNode {
		reject(Rejection{Entry: entry, Index: -1, Reason: ReasonNotAList})
		return out
	}
	seen := map[string]bool{}
	for i, item := range n.items {
		v := item.scalar
		why := ""
		switch {
		case i >= max:
			why = ReasonTooManyItems
		case seen[v]:
			why = ReasonDuplicate
		default:
			why = check(v)
		}
		if why != "" {
			reject(Rejection{Entry: entry, Index: i, Value: v, Reason: why})
			continue
		}
		seen[v] = true
		out = append(out, v)
	}
	return out
}

// rules reads disable_rules: analyzer ID → list of rule IDs.
func rules(n *node, catalog Catalog, reject func(Rejection)) []Rule {
	out := []Rule{}
	if n.kind == scalarNode && n.scalar == "" {
		return out
	}
	if n.kind != mappingNode {
		reject(Rejection{Entry: KeyDisableRules, Index: -1, Reason: ReasonNotAMap})
		return out
	}
	seen := map[Rule]bool{}
	for _, analyzer := range n.keys {
		list := n.values[analyzer]
		purpose, known := catalog[analyzer]
		why := ""
		switch {
		case !analyzerPattern.MatchString(analyzer) || (catalog != nil && !known):
			why = ReasonUnknownAnalyzer
		case purpose == PurposeSecrets:
			why = ReasonSecretsNotDisabled
		case list.kind != sequenceNode:
			why = ReasonNotAList
		}
		if why != "" {
			reject(Rejection{Entry: KeyDisableRules, Index: -1, Value: analyzer, Reason: why})
			continue
		}
		for i, item := range list.items {
			r := Rule{Analyzer: analyzer, Rule: item.scalar}
			switch {
			case len(out) >= MaxRules:
				why = ReasonTooManyItems
			case !rulePattern.MatchString(item.scalar):
				why = ReasonInvalidRule
			case seen[r]:
				why = ReasonDuplicate
			default:
				why = ""
			}
			if why != "" {
				reject(Rejection{Entry: KeyDisableRules, Analyzer: analyzer, Index: i, Value: item.scalar, Reason: why})
				continue
			}
			seen[r] = true
			out = append(out, r)
		}
	}
	return out
}

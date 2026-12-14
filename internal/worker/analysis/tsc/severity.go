package tsc

import (
	"slices"

	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/severity"
)

// Severity is the default-severity table of tsc (docs/ANALYZERS.md#기본-심각도).
// Possibly-undefined access codes are null dereferences, unused-declaration
// codes (6133–6205) unused code, implicit-any codes (7005–7053) style and
// missing modules or types a type error that may be an analysis gap.
var Severity = severity.Table{
	Analyzer: AnalyzerID, RulePack: RulePackID, RulePackVersions: []string{RulePackVersion}, Version: "1",
	Rules: []severity.Rule{
		{Pattern: "TS2531", Family: "null_dereference"}, {Pattern: "TS2532", Family: "null_dereference"},
		{Pattern: "TS2533", Family: "null_dereference"}, {Pattern: "TS18047", Family: "null_dereference"},
		{Pattern: "TS18048", Family: "null_dereference"}, {Pattern: "TS18049", Family: "null_dereference"},
		{Pattern: "TS2801", Family: "concurrency"}, {Pattern: "TS1308", Family: "concurrency"},
		{Pattern: "TS6133", Family: "unused_code"}, {Pattern: "TS6138", Family: "unused_code"},
		{Pattern: "TS6192", Family: "unused_code"}, {Pattern: "TS6196", Family: "unused_code"},
		{Pattern: "TS6198", Family: "unused_code"}, {Pattern: "TS6205", Family: "unused_code"},
		{Pattern: "TS7027", Family: "unused_code"}, {Pattern: "TS7028", Family: "unused_code"},
		{Pattern: "TS2578", Family: "style"}, {Pattern: "TS70*", Family: "style"},
		{Pattern: "TS6385", Family: "deprecated_api"}, {Pattern: "TS6387", Family: "deprecated_api"},
		{Pattern: "TS*", Family: "type_error"},
	},
}

// unusedLocalCodes are tsc's diagnostics of unused local names, parameters
// and imports (noUnusedLocals, noUnusedParameters): TS6133 declared but never
// read, TS6192 all imports unused, TS6196 declared but never used, TS6198
// all destructured elements unused, TS6199 all variables unused, TS6205 all
// type parameters unused. TS6138 (a property never read) is unused code and
// is not one of them.
var unusedLocalCodes = []string{"TS6133", "TS6192", "TS6196", "TS6198", "TS6199", "TS6205"}

// Tidy reports a tsc diagnostic about how code is written rather than a
// defect (docs/ANALYZERS.md#결함과-코드-정리).
func Tidy(rule string) bool { return slices.Contains(unusedLocalCodes, rule) }

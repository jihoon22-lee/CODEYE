package eslint

import "slices"

// RuleTypes is ESLint's own category (rule meta.type) of every rule the
// managed selections turn on: "problem" (code that is wrong or will cause
// confusion), "suggestion" (a better way to write it) or "layout"
// (whitespace and formatting). It is copied from the rule definitions of
// RuleTypesSource, the releases the selections were measured with, and
// TestRealESLintRuleTypes checks it against the installed rules. The report
// reads it to tell a defect-indicating result from a tidy-up one
// (docs/ANALYZERS.md#결함과-코드-정리, docs/DECISIONS.md A161).
var RuleTypes = map[string]string{
	"@typescript-eslint/await-thenable":                      ruleProblem,
	"@typescript-eslint/ban-ts-comment":                      ruleProblem,
	"@typescript-eslint/no-array-constructor":                ruleSuggestion,
	"@typescript-eslint/no-array-delete":                     ruleProblem,
	"@typescript-eslint/no-base-to-string":                   ruleSuggestion,
	"@typescript-eslint/no-duplicate-enum-values":            ruleProblem,
	"@typescript-eslint/no-duplicate-type-constituents":      ruleSuggestion,
	"@typescript-eslint/no-empty-object-type":                ruleSuggestion,
	"@typescript-eslint/no-explicit-any":                     ruleSuggestion,
	"@typescript-eslint/no-extra-non-null-assertion":         ruleProblem,
	"@typescript-eslint/no-floating-promises":                ruleProblem,
	"@typescript-eslint/no-for-in-array":                     ruleProblem,
	"@typescript-eslint/no-implied-eval":                     ruleSuggestion,
	"@typescript-eslint/no-misused-new":                      ruleProblem,
	"@typescript-eslint/no-misused-promises":                 ruleProblem,
	"@typescript-eslint/no-namespace":                        ruleSuggestion,
	"@typescript-eslint/no-non-null-asserted-optional-chain": ruleProblem,
	"@typescript-eslint/no-redundant-type-constituents":      ruleSuggestion,
	"@typescript-eslint/no-require-imports":                  ruleProblem,
	"@typescript-eslint/no-this-alias":                       ruleSuggestion,
	"@typescript-eslint/no-unnecessary-type-assertion":       ruleSuggestion,
	"@typescript-eslint/no-unnecessary-type-constraint":      ruleSuggestion,
	"@typescript-eslint/no-unsafe-argument":                  ruleProblem,
	"@typescript-eslint/no-unsafe-assignment":                ruleProblem,
	"@typescript-eslint/no-unsafe-call":                      ruleProblem,
	"@typescript-eslint/no-unsafe-declaration-merging":       ruleProblem,
	"@typescript-eslint/no-unsafe-enum-comparison":           ruleSuggestion,
	"@typescript-eslint/no-unsafe-function-type":             ruleProblem,
	"@typescript-eslint/no-unsafe-member-access":             ruleProblem,
	"@typescript-eslint/no-unsafe-return":                    ruleProblem,
	"@typescript-eslint/no-unsafe-unary-minus":               ruleProblem,
	"@typescript-eslint/no-unused-expressions":               ruleSuggestion,
	"@typescript-eslint/no-unused-vars":                      ruleProblem,
	"@typescript-eslint/no-wrapper-object-types":             ruleProblem,
	"@typescript-eslint/only-throw-error":                    ruleProblem,
	"@typescript-eslint/prefer-as-const":                     ruleSuggestion,
	"@typescript-eslint/prefer-namespace-keyword":            ruleSuggestion,
	"@typescript-eslint/prefer-promise-reject-errors":        ruleSuggestion,
	"@typescript-eslint/require-await":                       ruleSuggestion,
	"@typescript-eslint/restrict-plus-operands":              ruleProblem,
	"@typescript-eslint/restrict-template-expressions":       ruleProblem,
	"@typescript-eslint/triple-slash-reference":              ruleSuggestion,
	"@typescript-eslint/unbound-method":                      ruleProblem,
	"for-direction":                                          ruleProblem,
	"no-async-promise-executor":                              ruleProblem,
	"no-case-declarations":                                   ruleSuggestion,
	"no-compare-neg-zero":                                    ruleProblem,
	"no-cond-assign":                                         ruleProblem,
	"no-constant-binary-expression":                          ruleProblem,
	"no-constant-condition":                                  ruleProblem,
	"no-control-regex":                                       ruleProblem,
	"no-debugger":                                            ruleProblem,
	"no-delete-var":                                          ruleSuggestion,
	"no-dupe-else-if":                                        ruleProblem,
	"no-duplicate-case":                                      ruleProblem,
	"no-empty":                                               ruleSuggestion,
	"no-empty-character-class":                               ruleProblem,
	"no-empty-pattern":                                       ruleProblem,
	"no-empty-static-block":                                  ruleSuggestion,
	"no-ex-assign":                                           ruleProblem,
	"no-extra-boolean-cast":                                  ruleSuggestion,
	"no-fallthrough":                                         ruleProblem,
	"no-global-assign":                                       ruleSuggestion,
	"no-invalid-regexp":                                      ruleProblem,
	"no-irregular-whitespace":                                ruleProblem,
	"no-loss-of-precision":                                   ruleProblem,
	"no-misleading-character-class":                          ruleProblem,
	"no-nonoctal-decimal-escape":                             ruleSuggestion,
	"no-octal":                                               ruleSuggestion,
	"no-prototype-builtins":                                  ruleProblem,
	"no-regex-spaces":                                        ruleSuggestion,
	"no-self-assign":                                         ruleProblem,
	"no-shadow-restricted-names":                             ruleSuggestion,
	"no-sparse-arrays":                                       ruleProblem,
	"no-unassigned-vars":                                     ruleProblem,
	"no-unexpected-multiline":                                ruleProblem,
	"no-unsafe-finally":                                      ruleProblem,
	"no-unsafe-optional-chaining":                            ruleProblem,
	"no-unused-labels":                                       ruleSuggestion,
	"no-unused-private-class-members":                        ruleProblem,
	"no-useless-assignment":                                  ruleProblem,
	"no-useless-backreference":                               ruleProblem,
	"no-useless-catch":                                       ruleSuggestion,
	"no-useless-escape":                                      ruleSuggestion,
	"no-var":                                                 ruleSuggestion,
	"prefer-const":                                           ruleSuggestion,
	"prefer-promise-reject-errors":                           ruleSuggestion,
	"prefer-rest-params":                                     ruleSuggestion,
	"prefer-spread":                                          ruleSuggestion,
	"preserve-caught-error":                                  ruleSuggestion,
	"require-yield":                                          ruleSuggestion,
	"use-isnan":                                              ruleProblem,
	"valid-typeof":                                           ruleProblem,
}

// RuleTypesSource names the rule definitions RuleTypes was read from.
const RuleTypesSource = "@eslint/js 10.0.1, typescript-eslint 8.73.0"

const (
	ruleProblem    = "problem"
	ruleSuggestion = "suggestion"
	ruleLayout     = "layout"
)

// unusedVariableRules report unused local variables, parameters and
// imports. ESLint files them as problems; like every tool's unused locals
// they are tidy-up. ESLint does not tell an unused function from an unused
// variable, so an unused function declaration is tidy-up too.
var unusedVariableRules = []string{"no-unused-vars", "@typescript-eslint/no-unused-vars"}

// TidyRule reports a rule about how code is written rather than a defect
// (docs/ANALYZERS.md#결함과-코드-정리): one ESLint itself files as a
// suggestion or as layout, or an unused-variable rule. A rule the table does
// not name (the CODEYE program diagnostics, a parse error, a rule of another
// release) is not.
func TidyRule(rule string) bool {
	t := RuleTypes[rule]
	return t == ruleSuggestion || t == ruleLayout || slices.Contains(unusedVariableRules, rule)
}

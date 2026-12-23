package report

import (
	"cmp"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/jihoon22-lee/CODEYE/internal/toolsettings"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/builtin"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/eslint"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/gofmtcheck"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/jscpd"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/obsdoc"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/opengrep"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/python"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/rustpack"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/severity"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/staticcheck"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/tsc"
	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
	"github.com/jihoon22-lee/CODEYE/internal/worker/source"
)

// The default list and reference (docs/REPORT.md#기본-목록과-참고,
// docs/DECISIONS.md A143, A144). From ResultGradeSince every tool result
// and every AI code review item is either on the default list, which the
// first screen counts by area, or reference ("참고"), one fold away with
// the reason. Nothing is dropped: a reference result keeps its finding, its
// observation and its place in every section. The grade is decided here,
// once, from structured data (paths, analyzer and rule IDs, the tool's own
// grade, the repository's configuration record, triage classifications and
// validations), stored on the observation and the finding, and read by
// every renderer.

// ResultGradeSince is the first builder that grades the results, counts
// the default list by area (summary.areas), shows test and example code by
// record.ResultPathClass and keeps info-severity items and test code out of
// the items to check first.
const ResultGradeSince = 36

// TidyUpSince is the first builder that puts the static analysis results
// about how code is written rather than a defect on reference as tidy-up
// (RefTidyUp, docs/DECISIONS.md A161). Earlier revisions keep their grades.
const TidyUpSince = 37

// ToolchainVersionsSince is the first builder that stores the Go versions of a
// toolchain gap (Gap.Toolchain, A166).
const ToolchainVersionsSince = 38

// ComplexityDefaultTop is how many of the most complex product functions
// of a run stay on the default list; the rest of the complexity results are
// reference. The independent judgement of the owner's six projects found
// the five most complex functions of each worth splitting in 24 of 30 and
// none of the 18 just over the threshold; ten keeps a list a maintainer can
// act on and leaves room above that measured five.
const ComplexityDefaultTop = 10

// Reference reasons (Observation.Reference, Finding.Reference). Each has a
// short label in the code catalog (reference.<code>).
const (
	// RefTestCode: the result is in test or example code (tests, test
	// data, fixtures, examples, benchmarks, generated or vendored files,
	// record.ResultPathClass), or an AI item the review held back for that.
	RefTestCode = "test_or_example_code"
	// RefExtraCheck: a check the repository does not run itself: a type
	// checker or typed lint it does not configure, errcheck without a
	// golangci-lint configuration, a clippy lint CODEYE adds that the
	// repository's lint table does not turn on, a ruff rule outside ruff's
	// own default selection in a repository without a ruff configuration.
	RefExtraCheck = "extra_check"
	// RefLowSeverity: the tool itself grades the result low: bandit LOW
	// severity, or LOW confidence (raw_confidence).
	RefLowSeverity = "tool_low_severity"
	// RefDeprecated: a notice that the code uses a deprecated API (the
	// severity family deprecated_api: Staticcheck SA1019, pyright
	// reportDeprecated, mypy deprecated, typed ESLint no-deprecated, tsc
	// TS6385, rustc deprecated). Worth knowing, rarely what to fix first.
	RefDeprecated = "deprecated_api"
	// RefNoisyRule: a rule on the short list of rules that are wrong by
	// design far more often than right on the default list (NoisyRules).
	RefNoisyRule = "noisy_rule"
	// RefRepositoryOff: the repository's own configuration turns the rule
	// off or exempts the place (ruff ignore or a selection without it, a
	// clippy lint at allow, a gitleaks allowlist path or ignore entry).
	RefRepositoryOff = "repository_turned_off"
	// RefLessComplex: a complexity result outside the ComplexityDefaultTop
	// most complex product functions.
	RefLessComplex = "less_complex"
	// RefNotAProblem: an AI item the verification refuted, or a tool
	// diagnostic whose triage group was classified harmless or refuted.
	RefNotAProblem = "not_a_problem"
	// RefMerged: a tool diagnostic whose triage group became an AI item that
	// is on the default list; that item stands for it.
	RefMerged = "merged_into_ai_item"
	// RefUnreviewed: an AI candidate no verification reached.
	RefUnreviewed = "unreviewed"
	// RefTidyUp: a static analysis result the tool's own category files as
	// about how code is written rather than a defect: formatting, style,
	// documentation, a simpler form, an unused local name or import
	// (tidyUp). Unused code (functions, types) is not tidy-up. From builder
	// TidyUpSince.
	RefTidyUp = "tidy_up"
	// RefCompilerVersion: a diagnostic of a type-checking task (tsc,
	// type-aware ESLint) run with a TypeScript release whose major.minor is
	// not the one the repository pins (jsts.LimCompilerVersionDiffers, A163):
	// the repository's own compiler may not report it. From builder
	// TidyUpSince.
	RefCompilerVersion = "compiler_version_differs"
	// RefRecheckFixed: a problem an earlier analysis found and the recheck
	// found fixed, or a tool result judged to be one. From builder
	// SeldomFoldedSince.
	RefRecheckFixed = "recheck_fixed"
)

// ReferenceReasons are the reference codes in the order a reader sees them.
var ReferenceReasons = []string{RefTestCode, RefCompilerVersion, RefRepositoryOff, RefExtraCheck, RefTidyUp, RefLowSeverity, RefDeprecated, RefNoisyRule, RefLessComplex, RefNotAProblem, RefMerged, RefUnreviewed,
	RefRecheckRefuted, RefRecheckFixed, RefRecheckInconclusive, RefRecheckNotDone}

// NoisyRule is one rule of the noise list: a rule whose results on the
// default list were measured wrong far more often than right, for a reason
// in the rule's design, not in one project. The list is short, every entry
// names its measurement (docs/EVALUATION-RESULTS.md), and it is reviewed
// with each measurement of the default list. An empty Rule stands for every
// rule of the listed tools, including rules added to their packs later.
type NoisyRule struct {
	Tools []string
	Rule  string
}

// NoisyRules is the noise list (A143).
//   - ESLint no-control-regex: it reports every control character in a
//     regular expression, and code that matches control characters does so
//     on purpose (input filters, terminal output). 7 of 7 judged results on
//     the default list were wrong.
//   - Every rule of the Opengrep pattern and taint pack (A192). The pack
//     finds request-input flows inside one file. On 27 real applications it
//     gave 10 diagnostics and no real flow; on the owner's projects all 10
//     of its rows on the default list were contradicted by the code (a
//     fixed data: URL, bound query parameters, a fixed API host, a name
//     checked first, paths from git output or validated settings): 0 right
//     out of 20 on real code.
var NoisyRules = []NoisyRule{
	{Tools: []string{eslint.AnalyzerID, eslint.TypedAnalyzerID}, Rule: "no-control-regex"},
	{Tools: []string{opengrep.AnalyzerID}},
}

func noisy(o Observation) bool {
	return slices.ContainsFunc(NoisyRules, func(n NoisyRule) bool {
		return (n.Rule == "" || n.Rule == o.RuleID) && slices.Contains(n.Tools, o.Tool)
	})
}

// Areas of the first screen (summary.areas).
const (
	AreaStatic      = "static_analysis"
	AreaStructure   = "structure"
	AreaDuplication = "duplication"
	AreaSecrets     = "secrets"
	AreaCodeReview  = "code_review"
)

// Areas in the order of the first screen.
var Areas = []string{AreaStatic, AreaStructure, AreaDuplication, AreaSecrets, AreaCodeReview}

// AreaCounts are the default list by area and the reference results, of the
// findings without a hiding disposition and of the structure measurements.
// The screen, the exports, the pull request comment and the summary show
// these numbers; nobody recounts them.
type AreaCounts struct {
	StaticAnalysis int `json:"static_analysis"`
	Structure      int `json:"structure"`
	Duplication    int `json:"duplication"`
	Secrets        int `json:"secrets"`
	CodeReview     int `json:"code_review"`
	Reference      int `json:"reference"`
	// ByReason splits Reference by reference code (codes with none are
	// left out), so the folded "참고" line lists its reasons without a
	// recount.
	ByReason map[string]int `json:"reference_by_reason,omitempty"`
	// ByArea splits Reference by area (areas with none are left out), so
	// each section shows its own "참고" count beside its default list.
	ByArea map[string]int `json:"reference_by_area,omitempty"`
	// Gaps is the one number of analysis gaps every output shows: every
	// gap but those that only say the AI review did not run (aiOnlyGap),
	// which the AI review's own line stands for.
	Gaps int `json:"gaps"`
}

// AIReviewRan reports an AI review that ran, whole or in part.
func AIReviewRan(r Report) bool {
	s := r.Coverage.AIReview.Status
	return s == AIReviewPerformed || s == AIReviewPartial
}

// aiOnlyGap reports a gap that only says the AI review did not run: a gap
// of the code review section, a model reading not performed or an overlap
// it did not assess, when the run's AI review did not run at all.
func aiOnlyGap(r Report, g Gap) bool {
	return !AIReviewRan(r) && (g.Section == SectionCodeReview || g.Code == "model_not_performed" || g.Code == "overlap_not_assessed")
}

// CountedGaps are the gaps AreaCounts.Gaps counts, in order, and the gaps
// that only say the AI review did not run.
func CountedGaps(r Report) (counted, aiOnly []Gap) {
	for _, g := range r.Gaps {
		if aiOnlyGap(r, g) {
			aiOnly = append(aiOnly, g)
		} else {
			counted = append(counted, g)
		}
	}
	return counted, aiOnly
}

// Of is the count of one area.
func (a AreaCounts) Of(area string) int {
	switch area {
	case AreaStatic:
		return a.StaticAnalysis
	case AreaStructure:
		return a.Structure
	case AreaDuplication:
		return a.Duplication
	case AreaSecrets:
		return a.Secrets
	case AreaCodeReview:
		return a.CodeReview
	}
	return 0
}

func (a *AreaCounts) reference(area, code string) {
	a.Reference++
	if a.ByReason == nil {
		a.ByReason, a.ByArea = map[string]int{}, map[string]int{}
	}
	a.ByReason[code]++
	a.ByArea[area]++
}

func (a *AreaCounts) add(area string) {
	switch area {
	case AreaStatic:
		a.StaticAnalysis++
	case AreaStructure:
		a.Structure++
	case AreaDuplication:
		a.Duplication++
	case AreaSecrets:
		a.Secrets++
	case AreaCodeReview:
		a.CodeReview++
	}
}

// structureTools are the analyzers whose rules check the code's structure
// (import boundaries and cycles); their diagnostics count under structure.
var structureTools = []string{"javascript.dependency_cruiser", "python.import_linter"}

// ObservationArea is the first-screen area of a tool observation.
func ObservationArea(o Observation) string {
	switch {
	case o.Metric != nil && o.Metric.Name == jscpd.MetricDuplicate:
		return AreaDuplication
	case o.Metric != nil:
		return AreaStructure
	case obsdoc.IsSecretTask(o.TaskKey):
		return AreaSecrets
	case slices.Contains(structureTools, o.Tool):
		return AreaStructure
	}
	return AreaStatic
}

// aiFindings are the AI code review items: the code review section's
// findings (every other finding is a tool finding, sections_build.go). The
// code-free export keeps the list, unlike the fingerprint basis.
func aiFindings(r Report) map[string]bool {
	out := map[string]bool{}
	if r.CodeReview != nil {
		for _, id := range r.CodeReview.FindingIDs {
			out[id] = true
		}
	}
	return out
}

// findingArea is the area of a tool finding: the area of its first
// observation.
func findingArea(f Finding, obs map[string]Observation) string {
	for _, id := range f.ObservationIDs {
		if o, ok := obs[id]; ok {
			return ObservationArea(o)
		}
	}
	return AreaStatic
}

// computeAreas counts the graded results: findings without a hiding
// disposition (each in its area, or reference) and the structure
// measurements (never findings).
func computeAreas(r Report) *AreaCounts {
	a := &AreaCounts{}
	byID := make(map[string]Observation, len(r.Observations))
	ai := aiFindings(r)
	for _, o := range r.Observations {
		byID[o.ID] = o
		if o.Metric == nil || o.Suppressed {
			continue
		}
		if o.Reference != "" {
			a.reference(ObservationArea(o), o.Reference)
		} else {
			a.add(ObservationArea(o))
		}
	}
	for _, f := range r.Findings {
		switch {
		case hiddenDisposition[f.Disposition]:
		case f.Reference != "" && ai[f.ID]:
			a.reference(AreaCodeReview, f.Reference)
		case f.Reference != "":
			a.reference(findingArea(f, byID), f.Reference)
		case ai[f.ID]:
			a.CodeReview++
		default:
			a.add(findingArea(f, byID))
		}
	}
	// A report in a file withheld for its name has no observation or
	// finding; it is a secret detection on the default list.
	if s := r.Secrets; s != nil {
		a.Secrets += len(s.WithheldDetections)
	}
	counted, _ := CountedGaps(r)
	a.Gaps = len(counted)
	return a
}

// mypyFile is what the repository's mypy configuration says for one file
// (toolsettings.Setting.MypyFor), kept per path while grading.
type mypyFile struct {
	found, untyped, ignored bool
	off                     []string
}

// gradeContext is what grading reads besides the observation itself.
type gradeContext struct {
	// mypy holds the answer of the mypy configuration per file path.
	mypy map[string]mypyFile
	// tools is the repository's configuration record; nil when the run has
	// none (a worker or job without it): the rules that need it do not
	// apply and the results stay on the default list.
	tools *toolsettings.Record
	// triage is the reference reason a triage classification gives an
	// observation (not a problem, merged into an AI item).
	triage map[string]string
	// top are the complexity observations on the default list.
	top map[string]bool
	// compiler are the task keys whose tool row records that the task
	// checked with another TypeScript release than the repository pins.
	compiler map[string]bool
	// security are the observations of tool findings in the security
	// category.
	security map[string]bool
	// problems are the findings the stages' problems became, by ID.
	problems map[string]Finding
}

// gradeResults stores the grade of every observation and finding. It runs
// on the finished sections (the triage groups and the AI items' validations
// are known) and changes no count, status or verdict of earlier builders.
func gradeResults(r *Report, tools *toolsettings.Record) {
	byID := make(map[string]*Finding, len(r.Findings))
	for i := range r.Findings {
		byID[r.Findings[i].ID] = &r.Findings[i]
	}
	c := gradeContext{tools: tools, mypy: map[string]mypyFile{}, triage: map[string]string{}, top: complexityTop(r.Observations), compiler: map[string]bool{}, security: map[string]bool{},
		problems: stageProblems(*r)}
	// The diagnostics of a task are folded for its compiler version only
	// when the report shows both versions on that task's gap line: the same
	// condition decides the line and the grade.
	for _, g := range r.Gaps {
		if key, _, ok := strings.Cut(deref(g.Subject), " · TypeScript "); ok && g.Code == GapCompilerVersionDiffers {
			c.compiler[key] = true
		}
	}
	// Tool findings in the security category: their observations are never
	// tidy-up.
	for _, f := range r.Findings {
		if f.Category == "security" {
			for _, id := range f.ObservationIDs {
				c.security[id] = true
			}
		}
	}
	if r.CodeReview != nil && r.CodeReview.DiagnosticTriage != nil {
		for _, g := range r.CodeReview.DiagnosticTriage.Groups {
			code := ""
			switch {
			case g.Bucket == TriageHarmless || g.Bucket == TriageRefuted:
				code = RefNotAProblem
			case g.Classification == record.TriageProblem && g.FindingID != nil:
				if f := byID[*g.FindingID]; f != nil && aiReference(*f) == "" {
					code = RefMerged
				}
			}
			if code != "" {
				for _, id := range g.ObservationIDs {
					c.triage[id] = code
				}
			}
		}
	}
	ai := aiFindings(*r)
	obsByID := make(map[string]Observation, len(r.Observations))
	for i := range r.Observations {
		o := &r.Observations[i]
		if !o.Suppressed {
			o.Reference = c.judged(*o, c.observation(*o))
		}
		obsByID[o.ID] = *o
	}
	// A static analysis row its recheck refuted or left unconfirmed goes to
	// reference (StaticRecheckSince; only a run with static rechecks has a
	// tool finding with a recheck).
	placeStatic(r, ai)
	for _, o := range r.Observations {
		obsByID[o.ID] = o
	}
	for i := range r.Findings {
		f := &r.Findings[i]
		if ai[f.ID] {
			f.Reference = aiReference(*f)
			continue
		}
		f.Reference = toolFindingReference(*f, obsByID)
	}
}

// toolFindingReference: a tool finding is on the default list when one of
// its observations is; else it takes its first observation's reason.
func toolFindingReference(f Finding, obs map[string]Observation) string {
	ref := ""
	for i, id := range f.ObservationIDs {
		o, ok := obs[id]
		if !ok {
			continue
		}
		if o.Reference == "" {
			return ""
		}
		if i == 0 || ref == "" {
			ref = o.Reference
		}
	}
	return ref
}

// aiReference grades an AI code review item: refuted is not a problem,
// unreviewed is reference, an item the review held back or whose evidence is
// all test or example code is test code; the rest (reproduced, supported,
// inconclusive) is the AI code review area's default list.
func aiReference(f Finding) string {
	if x := f.Problem; x != nil {
		// A problem the stages recorded: only one the recheck found wrong or
		// fixed is folded (A202). One in test code stays: the stage read the
		// code and says what to do about it.
		return problemReference(x.Verdict)
	}
	if x := f.Recheck; x != nil {
		// A direct review finding: a supported recheck is on the default
		// list (DirectReviewSince), and so is one the recheck did not answer
		// (UnrecheckedListedSince): no answer refuted it.
		switch {
		case x.Outcome == RecheckOutcomeRefuted:
			return RefRecheckRefuted
		case findingTestCode(f):
			return RefTestCode
		case x.Outcome == RecheckOutcomeInconclusive:
			return RefRecheckInconclusive
		}
		return ""
	}
	switch {
	case f.Validation == ValidationRefuted:
		return RefNotAProblem
	case findingTestCode(f):
		return RefTestCode
	case f.Validation == ValidationUnreviewed:
		return RefUnreviewed
	}
	return ""
}

// problemReference is why a problem with that verdict is not on the default
// list, "" for one that stands.
func problemReference(verdict string) string {
	switch verdict {
	case VerdictWrong:
		return RefRecheckRefuted
	case VerdictFixed:
		return RefRecheckFixed
	}
	return ""
}

// findingTestCode reports a finding the review held back or whose located
// source evidence (else its locations) is all test or example code by
// record.ResultPathClass.
func findingTestCode(f Finding) bool {
	if findingHeldBack(f) {
		return true
	}
	var paths []string
	for _, e := range f.Evidence {
		if loc := e.Location; (e.Kind == "code" || e.Kind == "test") && loc != nil && loc.Path != "" {
			paths = append(paths, loc.Path)
		}
	}
	if len(paths) == 0 {
		for _, l := range f.Locations {
			paths = append(paths, l.Path)
		}
	}
	return len(paths) > 0 && !slices.ContainsFunc(paths, func(p string) bool { return record.ResultPathClass(p) == "" })
}

// complexityTop are the ComplexityDefaultTop most complex product
// functions of each structure measurement, by value, then path and line.
func complexityTop(obs []Observation) map[string]bool {
	byMetric := map[string][]Observation{}
	for _, o := range obs {
		if o.Metric == nil || o.Suppressed || ObservationArea(o) != AreaStructure || o.Location == nil || record.ResultPathClass(o.Location.Path) != "" {
			continue
		}
		byMetric[o.Metric.Name] = append(byMetric[o.Metric.Name], o)
	}
	top := map[string]bool{}
	for _, list := range byMetric {
		slices.SortStableFunc(list, func(a, b Observation) int {
			return cmp.Or(cmp.Compare(b.Metric.Value, a.Metric.Value), cmp.Compare(a.Location.Path, b.Location.Path),
				cmp.Compare(a.Location.StartLine, b.Location.StartLine), cmp.Compare(a.ID, b.ID))
		})
		for i := 0; i < len(list) && i < ComplexityDefaultTop; i++ {
			top[list[i].ID] = true
		}
	}
	return top
}

// providerSecret reports a secrets detection by a rule for one provider's
// credential format (a code-host token, a cloud or payment key, a private
// key): such a value is a real credential wherever it sits, so a test path
// does not put it in reference. Only the generic rules take the test-code
// grade, as test fixtures fill them with made-up values: the generic-*
// entropy and keyword rules and the rules for a format no provider issues
// (genericSecretRules).
func providerSecret(o Observation) bool {
	return obsdoc.IsSecretTask(o.TaskKey) && !strings.HasPrefix(o.RuleID, "generic-") && !slices.Contains(genericSecretRules, o.RuleID)
}

// genericSecretRules are the gitleaks rules without the generic- prefix
// that match a format rather than one provider's credential: a password in
// a curl command line or header, and a JSON Web Token of any issuer.
var genericSecretRules = []string{"curl-auth-header", "curl-auth-user", "jwt", "jwt-base64"}

// observation grades one unsuppressed observation; the first rule that
// applies gives the reason.
func (c gradeContext) observation(o Observation) string {
	path := ""
	if o.Location != nil {
		path = o.Location.Path
	}
	if path != "" && record.ResultPathClass(path) != "" && !providerSecret(o) {
		return RefTestCode
	}
	if o.Metric != nil {
		if cp := o.Metric.Counterpart; cp != nil && record.ResultPathClass(cp.Path) != "" {
			return RefTestCode
		}
		if ObservationArea(o) == AreaStructure && !c.top[o.ID] {
			return RefLessComplex
		}
		return ""
	}
	if c.compiler[o.TaskKey] {
		return RefCompilerVersion
	}
	if code := c.triage[o.ID]; code != "" {
		return code
	}
	if code := c.repository(o, path); code != "" {
		return code
	}
	if severity.RuleFamily(builtin.SeverityTables(), o.Tool, o.RuleID) == severity.FamilyDeprecated {
		return RefDeprecated
	}
	if noisy(o) {
		return RefNoisyRule
	}
	if o.Tool == python.BanditID && (o.RawSeverity != nil && strings.EqualFold(*o.RawSeverity, "low") || o.RawConfidence != nil && strings.EqualFold(*o.RawConfidence, "low")) {
		return RefLowSeverity
	}
	if !c.security[o.ID] && tidyUp(o) {
		return RefTidyUp
	}
	return ""
}

// tidyUp reports a static analysis result about how code is written rather
// than a defect (A161). Two layers decide it, both structured data:
//   - the tool's own category of the rule: ESLint's rule type (suggestion,
//     layout), clippy's lint group (style, complexity, pedantic), rustc's
//     nonstandard-style lints, Staticcheck's S, ST and QF checks,
//     pycodestyle's E and W rules (not E9), gofmt and rustdoc as a whole;
//   - the unused local variables, parameters and imports of every tool
//     (ESLint no-unused-vars, ruff F401/F841, rustc unused_variables,
//     unused_imports and unused_mut, tsc TS6133 and its kin, pyright
//     reportUnusedImport/reportUnusedVariable). Unused code (Staticcheck
//     U1000, rustc dead_code, tsc TS6138, ESLint no-unreachable) is not.
//
// The tool's own category decides: CODEYE's severity table does not outrank
// it (as for bandit's grade, A143), with one narrow guard. Tidy-up is
// hygiene, and a security rule is not hygiene whatever the tool calls it: a
// rule the analyzer's severity table puts in a security family (injection,
// security weakness), or a finding in the security category (the caller
// checks that), is never tidy-up. A rule the tables do not name is not
// tidy-up.
func tidyUp(o Observation) bool {
	tidy := false
	switch o.Tool {
	case eslint.AnalyzerID, eslint.TypedAnalyzerID:
		tidy = eslint.TidyRule(o.RuleID)
	case rustpack.ClippyAnalyzerID, rustpack.CheckAnalyzerID:
		tidy = rustpack.TidyLint(o.RuleID)
	case rustpack.DocAnalyzerID, gofmtcheck.AnalyzerID:
		tidy = true
	case staticcheck.AnalyzerID:
		tidy = staticcheck.Tidy(o.RuleID)
	case python.RuffID:
		tidy = python.RuffTidy(o.RuleID)
	case python.PyrightID:
		tidy = python.PyrightTidy(o.RuleID)
	case tsc.AnalyzerID:
		tidy = tsc.Tidy(o.RuleID)
	}
	return tidy && !slices.Contains(securityFamilies, severity.RuleFamily(builtin.SeverityTables(), o.Tool, o.RuleID))
}

// securityFamilies are the severity families of security rules (A161).
var securityFamilies = []string{"injection", "security_weakness"}

// ruffDefault is ruff's own default rule selection (ruff 0.x: E4, E7, E9, F).
var ruffDefault = []string{"E4", "E7", "E9", "F"}

// repository applies the repository's configuration record: what it turns
// off, and the checks it does not run itself. Without a record nothing
// applies. A result without a place is read against the settings at the
// root (and the repository-wide bandit setting).
func (c gradeContext) repository(o Observation, path string) string {
	t := c.tools
	if t == nil {
		return ""
	}
	uses := func(tool string) bool { return len(t.Applies(tool, path)) > 0 }
	// An options edition record also says which checks the repository's
	// configuration turns on and off (A177); an earlier record says only
	// that the checker is set up.
	options := t.Edition == toolsettings.OptionsEdition
	switch o.Tool {
	case eslint.TypedAnalyzerID:
		// Type-checked rules run only where the repository's ESLint setup
		// turns them on; a configuration without that sign runs none.
		settings := t.Applies(toolsettings.ESLint, path)
		if len(settings) == 0 || options && !slices.ContainsFunc(settings, func(s toolsettings.Setting) bool {
			return slices.Contains(s.Options, toolsettings.OptionTypeChecked)
		}) {
			return RefExtraCheck
		}
	case python.PyrightID:
		s, ok := t.Pyright(path)
		if !ok {
			return RefExtraCheck
		}
		if options && slices.Contains(s.Off, o.RuleID) {
			return RefRepositoryOff
		}
	case python.MypyID:
		if !uses(toolsettings.Mypy) {
			return RefExtraCheck
		}
		if !options {
			break
		}
		m, ok := c.mypy[path]
		if !ok {
			// Once per file: the configuration and its module sections
			// are the same for every result of the file.
			s, dir, found := t.Mypy(path)
			m = mypyFile{found: found}
			if found {
				// A file the configuration's module sections cannot be
				// matched for is treated like one whose configuration
				// could not be read.
				m.off, m.untyped, m.ignored, m.found = s.MypyFor(path, dir)
			}
			if c.mypy != nil {
				c.mypy[path] = m
			}
		}
		if !m.found {
			return RefExtraCheck
		}
		if m.ignored || slices.Contains(m.off, o.RuleID) {
			return RefRepositoryOff
		}
		if o.extraOption == obsdoc.ExtraOptionCheckUntypedDefs && !m.untyped {
			return RefExtraCheck
		}
	case "go.errcheck":
		if !uses(toolsettings.Golangci) {
			return RefExtraCheck
		}
	case python.BanditID:
		// A repository that does not run bandit (no bandit configuration,
		// hook or CI step) did not ask for its results.
		if !runsBandit(t) {
			return RefExtraCheck
		}
	case rustpack.ClippyAnalyzerID:
		settings := t.Applies(toolsettings.Clippy, path)
		on := false
		for _, s := range settings {
			if slices.Contains(s.Off, o.RuleID) {
				return RefRepositoryOff
			}
			on = on || slices.Contains(s.On, o.RuleID)
		}
		if !on && slices.Contains(rustpack.ClippyReviewLints, o.RuleID) {
			return RefExtraCheck
		}
	case python.RuffID:
		settings := t.Applies(toolsettings.Ruff, path)
		if len(settings) == 0 {
			if !ruffSelects(ruffDefault, o.RuleID) {
				return RefExtraCheck
			}
			return ""
		}
		s := settings[0] // ruff reads the nearest configuration only
		selected := slices.Clone(s.On)
		if !s.Replaces {
			selected = append(selected, ruffDefault...)
		}
		if ruffSelects(s.Off, o.RuleID) || !ruffSelects(selected, o.RuleID) {
			return RefRepositoryOff
		}
	default:
		if obsdoc.IsSecretTask(o.TaskKey) && gitleaksExempts(t.Applies(toolsettings.Gitleaks, path), o, path) {
			return RefRepositoryOff
		}
	}
	return ""
}

// runsBandit reports a repository that runs bandit: a bandit setting in a
// file outside test, example and fixture code. A bandit configuration
// among the fixtures of a test configures no run of the repository.
func runsBandit(t *toolsettings.Record) bool {
	for _, f := range t.Files {
		if record.ResultPathClass(f.Path) != "" {
			continue
		}
		if slices.ContainsFunc(f.Settings, func(s toolsettings.Setting) bool { return s.Tool == toolsettings.Bandit }) {
			return true
		}
	}
	return false
}

// ruffSelects reports a rule code matched by one of ruff's selectors: ALL,
// a linter prefix (B is flake8-bugbear and does not take BLE001) or a code
// prefix of one linter (E4 takes E401).
func ruffSelects(selectors []string, rule string) bool {
	return slices.ContainsFunc(selectors, func(s string) bool {
		return s == "ALL" || strings.HasPrefix(rule, s) && leadingLetters(s) == leadingLetters(rule)
	})
}

// leadingLetters is the linter prefix of a ruff code or selector.
func leadingLetters(s string) string {
	for i, r := range s {
		if r >= '0' && r <= '9' {
			return s[:i]
		}
	}
	return s
}

// gitleaksExempts reports a detection whose place the repository's
// allowlist or ignore file exempts. It decides display only: the secrets
// screening of model input never reads the repository's lists.
func gitleaksExempts(settings []toolsettings.Setting, o Observation, path string) bool {
	line := 0
	if o.Location != nil {
		line = o.Location.StartLine
	}
	for _, s := range settings {
		if slices.Contains(s.Ignored, path+":"+o.RuleID+":"+strconv.Itoa(line)) {
			return true
		}
		for _, a := range s.Allow {
			if len(a.Rules) > 0 && !slices.Contains(a.Rules, o.RuleID) {
				continue
			}
			for _, p := range a.Paths {
				if re, err := regexp.Compile(p); err == nil && re.MatchString(path) {
					return true
				}
			}
		}
	}
	return false
}

// secretNamedFiles are the snapshot entries left out for a secret-like name
// (source.go: secret_file_policy, credential_directory), sorted; nil when
// there are none.
func secretNamedFiles(m source.Manifest) []string {
	var out []string
	for _, e := range m.Entries {
		if e.ExcludedReason == "secret_file_policy" || e.ExcludedReason == "credential_directory" {
			out = append(out, e.Path)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// secretsToCheck is the number of secret detections the overview's
// attention counts: every detection before ResultGradeSince, from it the
// detections whose observation is on the default list (a detection in test
// code or one the repository exempts stays in the secrets section, folded).
// It reads the stored grades only.
func secretsToCheck(r Report) int {
	s := r.Secrets
	if s == nil {
		return 0
	}
	if !builderAtLeast(r.Builder.Version, ResultGradeSince) {
		return len(s.Detections)
	}
	ref := make(map[string]bool, len(r.Observations))
	for _, o := range r.Observations {
		if o.Reference != "" {
			ref[o.ID] = true
		}
	}
	n := len(s.WithheldDetections)
	for _, d := range s.Detections {
		if !ref[d.ObservationID] {
			n++
		}
	}
	return n
}

// secretCounts are a secrets section's detections and their files: the
// snapshot detections and the reports in files withheld for their name.
func secretCounts(s *SecretsSection) (detections, files int) {
	if s == nil {
		return 0, 0
	}
	paths := map[string]bool{}
	for _, d := range s.Detections {
		if d.Path != nil {
			paths[*d.Path] = true
		}
	}
	for _, d := range s.WithheldDetections {
		paths[d.Path] = true
	}
	return len(s.Detections) + len(s.WithheldDetections), len(paths)
}

// withheldRulePattern is a secrets analyzer rule ID (generic-api-key,
// aws-access-token): a short word, never free text.
var withheldRulePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/-]{0,127}$`)

// secretNamedResults reads the secrets analyzers' lists of the files the
// snapshot withholds for a secret-like name (A159): every report in a
// flagged file is a withheld detection (rule and lines), every file the scan
// did not read is not scanned. When no secrets task carried a list (an
// earlier worker, a failed task, a snapshot scanned by nothing), every
// withheld path of the manifest is not scanned. Clean files are neither.
func secretNamedResults(keys []string, states map[string]*taskState, m source.Manifest) ([]WithheldSecretDetection, []string) {
	var found []WithheldSecretDetection
	var notScanned []string
	listed := false
	for _, k := range keys {
		st := states[k]
		if st == nil || st.secretNamed == nil {
			continue
		}
		listed = true
		for _, f := range st.secretNamed {
			switch f.State {
			case source.BaseFlagged:
				for _, x := range f.Findings {
					found = append(found, WithheldSecretDetection{TaskKey: k, Path: f.Path, RuleID: x.Rule, StartLine: x.StartLine, EndLine: x.EndLine})
				}
			case source.BaseNotScanned:
				notScanned = append(notScanned, f.Path)
			}
		}
	}
	if !listed {
		return nil, secretNamedFiles(m)
	}
	slices.Sort(notScanned)
	notScanned = slices.Compact(notScanned)
	if len(notScanned) == 0 {
		notScanned = nil
	}
	return found, notScanned
}

// Package history compares two published report revisions of one project
// and overlays human dispositions (docs/REPORT.md). It is pure: the caller
// loads the immutable report bodies, the run facts and the review rows. Every
// state and count is derived from those structured records; no model text is
// read.
package history

import (
	"bytes"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/report"
	"github.com/jihoon22-lee/CODEYE/internal/reposettings"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/obsdoc"
	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
)

// Comparison states (docs/ARCHITECTURE.md#이전-결과-비교).
const (
	StateNew              = "new"
	StatePersisting       = "persisting"
	StateChanged          = "changed"
	StateAbsentUnverified = "absent_unverified"
	StateResolvedObserved = "resolved_observed"
)

// States lists the comparison states in display order.
var States = []string{StateNew, StatePersisting, StateChanged, StateAbsentUnverified, StateResolvedObserved}

// Reason codes. On a vanished entry they say why it is not
// resolved_observed; on a new entry, why the baseline could not have seen it.
const (
	ReasonSourceVariant      = "source_variant_differs"
	ReasonScopeReduced       = "scope_reduced"
	ReasonCheckNotRun        = "check_not_run"
	ReasonCheckFailed        = "check_failed"
	ReasonRulesChanged       = "rules_changed"
	ReasonRulesUnknown       = "rules_unknown"
	ReasonLocationNotChecked = "location_not_inspected"
	ReasonModelNotPerformed  = "model_review_not_performed"
	ReasonModelPartial       = "model_review_partial"
	// ReasonModelNotRequested: the observed run did not ask for an AI
	// review (report.AIReviewNotRequested): a narrower scope, neither a
	// resolved finding nor a failed review.
	ReasonModelNotRequested = "model_review_not_requested"
	// A model that does not raise a candidate again has not observed that
	// it was fixed: only the check of a saved checklist item that is made
	// again and passes has (itemPassed).
	ReasonModelAbsence = "model_absence_not_observation"
	// Rule context (docs/ANALYZERS.md#규칙-문맥과-소스-안-억제, docs/REPORT.md#항목-상태). A tool finding is
	// resolved only when its rule pack and selection and the handling of
	// repository configuration and in-source suppressions are known and
	// equal on both sides.
	ReasonRuleContextUnknown = "rule_context_unknown"
	ReasonRuleContextChanged = "rule_context_changed"
	// The observing side reported this diagnostic as suppressed in source:
	// it was hidden, not fixed (on a new entry: the baseline had hidden it).
	ReasonSuppressedInSource = "suppressed_in_source"
	// The same diagnostic still has an active raw observation even though
	// the report no longer lists a finding for it.
	ReasonActiveObservation = "active_observation_remains"
	// The current side applies in-source suppressions of this rule without
	// reporting them (all rules under honored, or the pack's
	// unreported_suppression_rules), so a vanished diagnostic may have been
	// suppressed, not fixed.
	ReasonSuppressionsHidden = "source_suppressions_hidden"
	// The observing side's repository settings file excluded the finding's
	// file or turned its rule off (docs/DECISIONS.md A114): it was not
	// analysed, not fixed (on a new entry: the baseline did not analyse it).
	ReasonExcludedBySettings     = "excluded_by_repository_settings"
	ReasonRuleDisabledBySettings = "rule_disabled_by_repository_settings"
)

// Not-comparable reasons of a whole comparison.
const (
	NotComparableNoBaseline = "no_baseline"
	NotComparableScheme     = "fingerprint_scheme_differs"
)

// What a comparison covers.
const (
	ComparedAll = "all_results"
	// ComparedTools: one side has the analysis of thirteen stages and the
	// other the earlier form, so only what the tools reported is compared
	// (docs/DECISIONS.md A207).
	ComparedTools = "tool_results"
)

// Side is one published report revision with the run facts it was made for.
type Side struct {
	RunID     string
	Revision  int
	CreatedAt time.Time
	Profile   string
	Scope     domain.Scope
	// Source is the canonical source declaration of the run's project
	// revision: the source variant (Git repository+branch, or root+path).
	Source json.RawMessage
	Report report.Report
	// settings is the side's settings effect (settingsApplied), set by
	// Compare.
	settings *reposettings.Applied
}

// Occurrence is one finding of an entry, without its text.
type Occurrence struct {
	FindingID   string `json:"finding_id"`
	Path        string `json:"path"`
	StartLine   int    `json:"start_line"`
	EndLine     int    `json:"end_line"`
	Severity    string `json:"severity"`
	Validation  string `json:"validation"`
	Category    string `json:"category"`
	Disposition string `json:"disposition"`
}

// Entry is one fingerprint across both revisions. A fingerprint may cover
// several findings on a side (ambiguous); then the occurrences are not
// paired one to one. A problem the current analysis went on with has an entry
// of its own beside those of its fingerprint: it is known by its name.
type Entry struct {
	Fingerprint    string       `json:"fingerprint"`
	State          string       `json:"state"`
	Reason         *string      `json:"reason"`
	Ambiguous      bool         `json:"ambiguous"`
	Producer       string       `json:"producer"`
	Analyzer       string       `json:"analyzer"`
	Rule           string       `json:"rule"`
	Paths          []string     `json:"paths"`
	Current        []Occurrence `json:"current"`
	Baseline       []Occurrence `json:"baseline"`
	Changes        []string     `json:"changes"`
	MoveCandidates []string     `json:"move_candidates"`
	Review         *ReviewView  `json:"review"`

	basis   report.FingerprintBasis
	moveKey string
	// stage recorded the problem the entry stands for; "" for any other
	// finding.
	stage string
	// problem is the finding ID of the problem that went on, "" for an entry
	// of a fingerprint.
	problem string
}

// StagePair is one analysis stage's status on both sides; nil on a side
// whose analysis does not have the stage.
type StagePair struct {
	ID       string  `json:"id"`
	Title    string  `json:"title"`
	Baseline *string `json:"baseline"`
	Current  *string `json:"current"`
}

// Difference is one environment, rule, pack or scope difference.
type Difference struct {
	Key      string  `json:"key"`
	Baseline *string `json:"baseline"`
	Current  *string `json:"current"`
}

// Comparison of a current revision against a baseline revision.
type Comparison struct {
	Comparable          bool         `json:"comparable"`
	NotComparableReason *string      `json:"not_comparable_reason"`
	Compared            string       `json:"compared"`
	Differences         []Difference `json:"differences"`
	// Stages are the stages of two analyses side by side; empty unless both
	// sides have one.
	Stages  []StagePair    `json:"stages"`
	Counts  map[string]int `json:"counts"`
	Entries []Entry        `json:"entries"`
	// Unidentified counts findings without an fp2 basis (not compared).
	Unidentified struct {
		Current  int `json:"current"`
		Baseline int `json:"baseline"`
	} `json:"unidentified"`
}

func ptr(s string) *string { return &s }

// fp2 reports a revision written with the fp2 fingerprint scheme.
func fp2(r report.Report) bool {
	n, err := strconv.Atoi(r.Builder.Version)
	return err == nil && n >= report.FingerprintSince
}

// NoBaseline is the comparison when no baseline revision exists.
func NoBaseline() Comparison {
	c := Comparison{NotComparableReason: ptr(NotComparableNoBaseline), Compared: ComparedAll, Differences: []Difference{}, Stages: []StagePair{}, Counts: zeroCounts(), Entries: []Entry{}}
	return c
}

func zeroCounts() map[string]int {
	m := map[string]int{}
	for _, s := range States {
		m[s] = 0
	}
	return m
}

// Compare derives the comparison of cur against base.
func Compare(cur, base Side) Comparison {
	c := Comparison{Compared: ComparedAll, Differences: differences(cur, base), Stages: stagePairs(cur, base), Counts: zeroCounts(), Entries: []Entry{}}
	if (cur.Report.Analysis == nil) != (base.Report.Analysis == nil) {
		c.Compared = ComparedTools
	}
	if !fp2(cur.Report) || !fp2(base.Report) {
		c.NotComparableReason = ptr(NotComparableScheme)
		return c
	}
	c.Comparable = true
	// Each side's settings are compiled once and match each path once.
	cur.settings, base.settings = settingsApplied(cur), settingsApplied(base)
	went := wentOn(cur.Report, base.Report)
	handed := cur.Report.Analysis != nil && cur.Report.Analysis.Earlier != nil
	byFP := map[string]*Entry{} // by entryKey
	var order []string
	var add func(f report.Finding, current bool)
	add = func(f report.Finding, current bool) {
		if c.Compared == ComparedTools && f.FingerprintBasis != nil && f.FingerprintBasis.Producer == report.ProducerModel {
			return
		}
		// A finding folded into f (builder 32 on) is still an occurrence of
		// its own fingerprint: a defect two review scopes reported keeps its
		// entries whichever of them the report shows.
		for _, m := range f.MergedFindings {
			if m.FingerprintBasis != nil && report.ValidFingerprint(m.Fingerprint) {
				add(mergedOccurrence(f, m), current)
			}
		}
		if f.FingerprintBasis == nil || !report.ValidFingerprint(f.Fingerprint) {
			if current {
				c.Unidentified.Current++
			} else {
				c.Unidentified.Baseline++
			}
			return
		}
		if x := f.Problem; x != nil && (x.Verdict == report.VerdictFixed || x.Verdict == report.VerdictWrong && !current && handed) {
			// A fixed problem is none of that side's source. One the baseline
			// found wrong is none this analysis lost: it was handed those that
			// stood.
			return
		}
		problem := ""
		if went[f.ID] == f.Fingerprint {
			problem = f.ID
		}
		key := entryKey(f.Fingerprint, problem)
		e := byFP[key]
		if e == nil {
			b := *f.FingerprintBasis
			e = &Entry{Fingerprint: f.Fingerprint, Producer: b.Producer, Analyzer: b.Analyzer, Rule: b.Rule, Paths: append([]string{}, b.Paths...),
				Current: []Occurrence{}, Baseline: []Occurrence{}, Changes: []string{}, MoveCandidates: []string{}, basis: b, moveKey: b.MoveKey, problem: problem}
			if f.Problem != nil {
				e.stage = f.Problem.Stage
			}
			byFP[key] = e
			order = append(order, key)
		}
		o := occurrence(f)
		if current {
			e.Current = append(e.Current, o)
		} else {
			e.Baseline = append(e.Baseline, o)
		}
	}
	for _, f := range cur.Report.Findings {
		add(f, true)
	}
	for _, f := range base.Report.Findings {
		add(f, false)
	}
	slices.Sort(order)
	var activeObservations map[string]bool
	for _, key := range order {
		e := byFP[key]
		e.Ambiguous = len(e.Current) > 1 || len(e.Baseline) > 1
		switch {
		case len(e.Baseline) == 0:
			e.State = StateNew
			if r := unverified(e.Fingerprint, e, base, cur, false, nil); r != "" {
				e.Reason = ptr(r)
			}
		case len(e.Current) == 0 && e.problem != "":
			// The recheck found it fixed: both sides list it.
			e.State = StateResolvedObserved
		case len(e.Current) == 0:
			if activeObservations == nil && e.Producer == report.ProducerTool {
				activeObservations = activeObservationFingerprints(cur.Report)
			}
			if r := unverified(e.Fingerprint, e, cur, base, true, activeObservations); r != "" {
				e.State, e.Reason = StateAbsentUnverified, ptr(r)
			} else {
				e.State = StateResolvedObserved
			}
		default:
			e.Changes = changes(e.Current, e.Baseline)
			// A tool finding's default severity comes from its analyzer's
			// severity table: when the two sides applied different tables
			// (a builder before the tables, or another table version), a
			// severity difference is that table difference, which the
			// comparison reports once as tool context
			// (tool:<analyzer>:severity_table), not a change of the finding.
			if e.Producer == report.ProducerTool && !slices.Equal(severityTables(cur.Report, e.Analyzer), severityTables(base.Report, e.Analyzer)) {
				e.Changes = slices.DeleteFunc(e.Changes, func(ch string) bool { return ch == "severity" })
			}
			e.State = StatePersisting
			for _, ch := range e.Changes {
				if ch != "lines" {
					e.State = StateChanged
				}
			}
		}
	}
	// A new entry and a vanished one with the same move key and other paths
	// may be one finding that moved; they are linked, never merged.
	for _, key := range order {
		e := byFP[key]
		if e.moveKey == "" || (e.State != StateNew && e.State != StateAbsentUnverified && e.State != StateResolvedObserved) {
			continue
		}
		for _, other := range order {
			o := byFP[other]
			if other == key || o.moveKey != e.moveKey || slices.Equal(o.Paths, e.Paths) || (e.State == StateNew) == (o.State == StateNew) ||
				(o.State != StateNew && o.State != StateAbsentUnverified && o.State != StateResolvedObserved) || slices.Contains(e.MoveCandidates, o.Fingerprint) {
				continue
			}
			e.MoveCandidates = append(e.MoveCandidates, o.Fingerprint)
		}
	}
	for _, key := range order {
		e := byFP[key]
		c.Counts[e.State]++
		c.Entries = append(c.Entries, *e)
	}
	return c
}

// wentOn are the problems the current analysis goes on with that the baseline
// lists too, by finding ID with their fingerprint. Problems of one declaration
// share a fingerprint; these keep their names as well.
func wentOn(cur, base report.Report) map[string]string {
	listed, out := map[string]string{}, map[string]string{}
	for _, f := range base.Findings {
		if f.Problem != nil {
			listed[f.ID] = f.Fingerprint
		}
	}
	for _, f := range cur.Findings {
		if f.Problem != nil && f.Problem.Earlier != nil && listed[f.ID] == f.Fingerprint {
			out[f.ID] = f.Fingerprint
		}
	}
	return out
}

// entryKey names the entry of a fingerprint, or of a problem that went on.
func entryKey(fingerprint, problem string) string { return fingerprint + problem }

// mergedOccurrence is the finding a folded one stands for: the finding that
// shows it (its ID, validation, category and disposition, which folding
// requires to be equal), the folded one's severity and identity, and the
// place of the first evidence it carried.
func mergedOccurrence(f report.Finding, m report.MergedFinding) report.Finding {
	g := report.Finding{ID: f.ID, Severity: m.Severity, Validation: f.Validation, Category: f.Category, Disposition: f.Disposition,
		Fingerprint: m.Fingerprint, FingerprintBasis: m.FingerprintBasis}
	for _, e := range m.Evidence {
		if e.Location != nil {
			g.Locations = []report.Location{*e.Location}
			break
		}
	}
	return g
}

func occurrence(f report.Finding) Occurrence {
	o := Occurrence{FindingID: f.ID, Severity: f.Severity, Validation: f.Validation, Category: f.Category, Disposition: f.Disposition}
	if len(f.Locations) > 0 {
		l := f.Locations[0]
		o.Path, o.StartLine, o.EndLine = l.Path, l.StartLine, l.EndLine
	}
	return o
}

// changes lists what differs between the two occurrence multisets. Only
// "lines" (a move inside the file) keeps the entry persisting.
func changes(cur, base []Occurrence) []string {
	out := []string{}
	if len(cur) != len(base) {
		out = append(out, "count")
	}
	field := func(name string, get func(Occurrence) string) {
		a, b := make([]string, 0, len(cur)), make([]string, 0, len(base))
		for _, o := range cur {
			a = append(a, get(o))
		}
		for _, o := range base {
			b = append(b, get(o))
		}
		slices.Sort(a)
		slices.Sort(b)
		if !slices.Equal(a, b) {
			out = append(out, name)
		}
	}
	field("severity", func(o Occurrence) string { return o.Severity })
	field("validation", func(o Occurrence) string { return o.Validation })
	field("category", func(o Occurrence) string { return o.Category })
	field("lines", func(o Occurrence) string {
		return o.Path + ":" + strconv.Itoa(o.StartLine) + "-" + strconv.Itoa(o.EndLine)
	})
	return out
}

// covers reports that a run scope includes every path.
func covers(s domain.Scope, paths []string) bool {
	if s.Kind == "full" {
		return true
	}
	if s.Kind != "paths" {
		return false
	}
	for _, p := range paths {
		ok := false
		for _, root := range s.Paths {
			r := strings.TrimSuffix(strings.TrimPrefix(root, "./"), "/")
			if r == "" || r == "." || p == r || strings.HasPrefix(p, r+"/") {
				ok = true
			}
		}
		if !ok {
			return false
		}
	}
	return true
}

func succeededTool(r report.Report, tc report.ToolCoverage) bool {
	status := ""
	for _, t := range r.Tasks {
		if t.Key == tc.TaskKey {
			status = t.Status
		}
	}
	return status == "succeeded" && tc.ProcessedFiles != nil && !tc.PartialParse &&
		(tc.ExitClass == "success_with_findings" || tc.ExitClass == "success_without_findings") &&
		!slices.Contains(r.Limitations, report.LimArtifactRejected+":"+tc.TaskKey)
}

func toolsOf(r report.Report, analyzer string) []report.ToolCoverage {
	var out []report.ToolCoverage
	for _, tc := range r.Coverage.Tools {
		if tc.Analyzer == analyzer {
			out = append(out, tc)
		}
	}
	return out
}

// severityTables are the severity tables an analyzer's rows applied ("none"
// for a row without one), sorted and distinct.
func severityTables(r report.Report, analyzer string) []string {
	var out []string
	for _, tc := range toolsOf(r, analyzer) {
		out = append(out, cmpOr(tc.SeverityTable, "none"))
	}
	slices.Sort(out)
	return slices.Compact(out)
}

func cmpOr(s, fallback string) string {
	if s == "" {
		return fallback
	}
	return s
}

func versions(tcs []report.ToolCoverage) ([]string, bool) {
	var out []string
	for _, tc := range tcs {
		if tc.ToolVersion == nil || *tc.ToolVersion == "" {
			return nil, false
		}
		out = append(out, *tc.ToolVersion)
	}
	slices.Sort(out)
	return slices.Compact(out), true
}

// ruleContexts returns the selected rows' context keys and whether all are
// known. report.RuleContextOf synthesizes go vet's context even for revisions
// that recorded none.
func ruleContexts(tcs []report.ToolCoverage) (keys []string, known bool) {
	known = true
	for _, tc := range tcs {
		c := report.RuleContextOf(tc)
		if c == nil || !c.Known() {
			known = false
			continue
		}
		keys = append(keys, c.Key())
	}
	slices.Sort(keys)
	return slices.Compact(keys), known
}

// suppressionsHidden reports a selected row that ran and may hide an
// in-source suppression of rule without reporting it: suppressions honored,
// or reported except for this rule (staticcheck U1000).
func suppressionsHidden(tcs []report.ToolCoverage, rule string) bool {
	for _, tc := range tcs {
		if c := report.RuleContextOf(tc); tc.ExitClass != "not_run" && c != nil && c.HidesSuppressionsOf(rule) {
			return true
		}
	}
	return false
}

// toolsAtPath selects successful rows that processed the file. It also keeps
// rows with incomplete path lists because they might have covered the file.
// reported distinguishes explicit coverage from those possible rows.
func toolsAtPath(r report.Report, tcs []report.ToolCoverage, path string) (rows []report.ToolCoverage, reported bool) {
	for _, tc := range tcs {
		if !succeededTool(r, tc) {
			continue
		}
		atPath := slices.Contains(tc.ProcessedPaths, path)
		if atPath || len(tc.ProcessedPaths) < *tc.ProcessedFiles {
			rows = append(rows, tc)
		}
		reported = reported || atPath
	}
	return rows, reported
}

// An accepted active observation may survive without its own finding, for
// example when the report shows one of two equivalent diagnostics. A missing
// finding in that case does not demonstrate that the diagnostic was fixed.
func activeObservationFingerprints(r report.Report) map[string]bool {
	accepted := map[string]string{}
	for _, tc := range r.Coverage.Tools {
		if succeededTool(r, tc) {
			accepted[tc.TaskKey] = tc.Analyzer
		}
	}
	out := map[string]bool{}
	for _, o := range r.Observations {
		analyzer, ok := accepted[o.TaskKey]
		if o.Suppressed || o.Metric != nil || o.Location == nil || o.RawMessage == nil ||
			o.EvidenceState != report.EvidenceVerified || !ok || o.Tool != analyzer {
			continue
		}
		fp, _ := report.ToolFingerprint(o.Tool, o.RuleID, o.Location.Path, "", *o.RawMessage)
		out[fp] = true
	}
	return out
}

// reviewRules is the role/model/pack identity of the review that may produce
// findings. The optional contract comparison only updates document results.
func reviewRules(r report.Report) []string {
	var out []string
	for _, c := range r.Coverage.ReviewCalls {
		if c.Role == record.StageContract {
			continue
		}
		out = append(out, c.Role+"\x00"+c.Model+"\x00"+c.PackDigest)
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// unverified returns why observed did not run the check that produced (or
// would produce) this basis over its location with the rules of other, or
// "" when it did. For a vanished entry observed is the current side; for a
// new entry it is the baseline.
func unverified(fp string, e *Entry, observed, other Side, vanished bool, activeObservations map[string]bool) string {
	b := e.basis
	if !bytes.Equal(observed.Source, other.Source) {
		return ReasonSourceVariant
	}
	if r := settingsReason(observed, other, b); r != "" {
		return r
	}
	if !covers(observed.Scope, b.Paths) {
		return ReasonScopeReduced
	}
	if e.stage != "" {
		if vanished && itemPassed(b, observed, other) {
			return ""
		}
		if r := stageReason(e.stage, observed, other); r != "" || !vanished {
			return r
		}
		return ReasonModelAbsence
	}
	if b.Producer == report.ProducerModel {
		switch observed.Report.Coverage.AIReview.Status {
		case report.AIReviewPerformed:
		case report.AIReviewPartial:
			return ReasonModelPartial
		case report.AIReviewNotRequested:
			return ReasonModelNotRequested
		default:
			return ReasonModelNotPerformed
		}
		if !slices.Equal(reviewRules(observed.Report), reviewRules(other.Report)) {
			return ReasonRulesChanged
		}
		if !vanished {
			return ""
		}
		return ReasonModelAbsence
	}
	tcs := toolsOf(observed.Report, b.Analyzer)
	otherTools := toolsOf(other.Report, b.Analyzer)
	if len(tcs) == 0 {
		for _, tc := range otherTools {
			for _, t := range observed.Report.Tasks {
				if t.Key == tc.TaskKey {
					// Planned, but no accepted result (failed task, rejected
					// artifact or a document no parser understood).
					return ReasonCheckFailed
				}
			}
		}
		return ReasonCheckNotRun
	}
	failed := false
	for _, tc := range tcs {
		if !succeededTool(observed.Report, tc) {
			failed = true
		}
	}
	inspected := true
	for _, p := range b.Paths {
		seen := false
		for _, tc := range tcs {
			if succeededTool(observed.Report, tc) && slices.Contains(tc.ProcessedPaths, p) {
				seen = true
			}
		}
		inspected = inspected && seen
	}
	// Tool fingerprints carry one source path. Scope both sets only when
	// both reports identify the tasks that processed it. Otherwise retain
	// the analyzer-wide comparison used for older reports.
	if inspected && len(b.Paths) == 1 {
		own, _ := toolsAtPath(observed.Report, tcs, b.Paths[0])
		if peer, ok := toolsAtPath(other.Report, otherTools, b.Paths[0]); ok {
			tcs, otherTools = own, peer
		}
	}
	a, okA := versions(tcs)
	o, okO := versions(otherTools)
	ca, knownA := ruleContexts(tcs)
	co, knownO := ruleContexts(otherTools)
	// Precedence (docs/REPORT.md#항목-상태): the location was not inspected; the
	// observing side reported a suppressed or still-active diagnostic; the
	// tool version; the rule context; unreported suppressions on the current side.
	switch {
	case !inspected && failed:
		return ReasonCheckFailed
	case !inspected:
		return ReasonLocationNotChecked
	case report.SuppressedFingerprints(observed.Report, b.Analyzer)[fp]:
		return ReasonSuppressedInSource
	case activeObservations[fp]:
		return ReasonActiveObservation
	case !okA || (!okO && len(otherTools) > 0):
		return ReasonRulesUnknown
	case okO && len(o) > 0 && !slices.Equal(a, o):
		return ReasonRulesChanged
	case !knownA || (!knownO && len(otherTools) > 0):
		return ReasonRuleContextUnknown
	case knownO && len(co) > 0 && !slices.Equal(ca, co):
		return ReasonRuleContextChanged
	case vanished && suppressionsHidden(tcs, b.Rule):
		return ReasonSuppressionsHidden
	}
	return ""
}

// stageOf is a side's analysis stage; nil without one.
func stageOf(s Side, id string) *report.AnalysisStage {
	if s.Report.Analysis == nil {
		return nil
	}
	i := slices.IndexFunc(s.Report.Analysis.Stages, func(x report.AnalysisStage) bool { return x.ID == id })
	if i < 0 {
		return nil
	}
	return &s.Report.Analysis.Stages[i]
}

// stageReason is why the observing side's stage could not have found what
// the other side's found: it did not end done, or another model or another
// guide did it; "" otherwise.
func stageReason(id string, observed, other Side) string {
	a, b := stageOf(observed, id), stageOf(other, id)
	switch {
	case a == nil || a.Status == report.StageNotDone || a.Status == report.StageNotApplicable:
		return ReasonModelNotPerformed
	case a.Status == report.StagePartial:
		return ReasonModelPartial
	case b != nil && !sameMethod(a, b):
		return ReasonRulesChanged
	}
	return ""
}

// itemPassed reports that the observing analysis saw a problem without a
// place in the code gone: the checklist item that identifies it is in the
// saved checklist, and the check that had failed for it passed now, with the
// same model and guide. This is an observation, not a model's silence.
func itemPassed(b report.FingerprintBasis, observed, other Side) bool {
	if b.Producer != report.ProducerModel || b.MoveKey == "" || len(b.Paths) > 0 || len(b.Symbols) != 1 || observed.Report.Analysis == nil {
		return false
	}
	id := b.Symbols[0]
	i := slices.IndexFunc(observed.Report.Analysis.Checklist, func(c report.AnalysisChecked) bool { return c.ID == id && c.Saved })
	if i < 0 {
		return false
	}
	item := observed.Report.Analysis.Checklist[i]
	stage, passed := "", false
	switch b.Rule {
	case "check:test.fail":
		stage, passed = "test", item.Test.Result == "pass"
	case "check:app.fail":
		stage, passed = "app", item.App.Result == "pass"
	case "check:load.broken":
		stage = "load"
		if s := stageOf(observed, stage); s != nil {
			for _, e := range s.Records["concurrent_checks"] {
				if e["checklist_id"] == id && e["result"] != "not_tried" {
					if passed = e["result"] == "correct"; !passed {
						return false
					}
				}
			}
		}
	}
	return passed && sameMethod(stageOf(observed, stage), stageOf(other, stage))
}

// sameMethod reports that the same models worked by the same guide.
func sameMethod(a, b *report.AnalysisStage) bool {
	return a != nil && b != nil && a.GuideSHA256 == b.GuideSHA256 && slices.Equal(a.Models, b.Models)
}

// stagePairs are the stages of both analyses, the current side's first in
// its order, then those only the baseline has.
func stagePairs(cur, base Side) []StagePair {
	out := []StagePair{}
	if cur.Report.Analysis == nil || base.Report.Analysis == nil {
		return out
	}
	for _, s := range cur.Report.Analysis.Stages {
		p := StagePair{ID: s.ID, Title: s.Title, Current: ptr(s.Status)}
		if b := stageOf(base, s.ID); b != nil {
			p.Baseline = ptr(b.Status)
		}
		out = append(out, p)
	}
	for _, s := range base.Report.Analysis.Stages {
		if stageOf(cur, s.ID) == nil {
			out = append(out, StagePair{ID: s.ID, Title: s.Title, Baseline: ptr(s.Status)})
		}
	}
	return out
}

// analysisLabels name the models and the guides a side's stages worked with;
// nil for a report without an analysis.
func analysisLabels(s Side) (models, guides *string) {
	if s.Report.Analysis == nil {
		return nil, nil
	}
	var m, g []string
	for _, stage := range s.Report.Analysis.Stages {
		for _, x := range stage.Models {
			label := x.Model
			if x.Effort != "" {
				label += " / effort " + x.Effort
			}
			m = append(m, label)
		}
		if stage.GuideSHA256 != "" {
			g = append(g, stage.GuideSHA256[:min(12, len(stage.GuideSHA256))])
		}
	}
	slices.Sort(m)
	slices.Sort(g)
	return ptr(strings.Join(slices.Compact(m), ", ")), ptr(strings.Join(slices.Compact(g), ", "))
}

// settingsReason is why the observing side's repository settings kept it
// from seeing basis b: a path it excluded, or a rule it turned off; ""
// otherwise. A secrets analyzer's finding is never affected: the secrets
// scan ignores the settings, so its absence on either side is observed.
func settingsReason(observed, other Side, b report.FingerprintBasis) string {
	a := observed.settings
	if a == nil || b.Producer == report.ProducerTool && (secretsAnalyzer(observed.Report, b.Analyzer) || secretsAnalyzer(other.Report, b.Analyzer)) {
		return ""
	}
	for _, p := range b.Paths {
		if a.Excludes(p) {
			return ReasonExcludedBySettings
		}
	}
	if b.Producer == report.ProducerTool && a.RuleDisabled(b.Analyzer, b.Rule) {
		return ReasonRuleDisabledBySettings
	}
	return ""
}

// secretsAnalyzer reports an analyzer whose tasks in r are secrets tasks
// (the task-key predicate the report and the worker share).
func secretsAnalyzer(r report.Report, analyzer string) bool {
	for _, tc := range r.Coverage.Tools {
		if tc.Analyzer == analyzer && obsdoc.IsSecretTask(tc.TaskKey) {
			return true
		}
	}
	for _, o := range r.Observations {
		if o.Tool == analyzer && obsdoc.IsSecretTask(o.TaskKey) {
			return true
		}
	}
	return false
}

// settingsApplied rebuilds a side's settings effect from its report
// section; nil when the side applied none.
func settingsApplied(s Side) *reposettings.Applied {
	return report.SettingsEffect(s.Report.RepositorySettings, s.Scope)
}

// settingsLabel names a side's settings for the differences: the state and
// the file digest; nil for a report without the section.
func settingsLabel(s Side) *string {
	rs := s.Report.RepositorySettings
	if rs == nil {
		return nil
	}
	label := rs.State
	if rs.SHA256 != "" {
		label += " " + rs.SHA256[:12]
	}
	return &label
}

func sourceLabel(raw json.RawMessage) *string {
	var s domain.Source
	if len(raw) == 0 || json.Unmarshal(raw, &s) != nil {
		return nil
	}
	if s.Kind == domain.SourceGit {
		return ptr("git " + s.RepositoryURL + " @" + s.Branch)
	}
	return ptr("local " + s.SourceRootID + ":" + s.RelativePath)
}

func scopeLabel(s domain.Scope) string {
	if s.Kind == "paths" {
		return "paths: " + strings.Join(s.Paths, ", ")
	}
	return s.Kind
}

func differences(cur, base Side) []Difference {
	out := []Difference{}
	diff := func(key string, b, c *string) {
		if (b == nil) != (c == nil) || (b != nil && *b != *c) {
			out = append(out, Difference{Key: key, Baseline: b, Current: c})
		}
	}
	if !bytes.Equal(cur.Source, base.Source) {
		diff("source_variant", sourceLabel(base.Source), sourceLabel(cur.Source))
	}
	revision := func(s Side) *string {
		if s.Report.Inputs.CommitSHA != nil {
			return ptr(*s.Report.Inputs.CommitSHA)
		}
		return ptr(s.Report.Inputs.ManifestSHA256)
	}
	diff("source_revision", revision(base), revision(cur))
	diff("profile", ptr(base.Profile), ptr(cur.Profile))
	diff("scope", ptr(scopeLabel(base.Scope)), ptr(scopeLabel(cur.Scope)))
	diff("builder_version", ptr(base.Report.Builder.Version), ptr(cur.Report.Builder.Version))
	diff("repository_settings", settingsLabel(base), settingsLabel(cur))
	analyzers := map[string]bool{}
	for _, s := range []Side{base, cur} {
		for _, tc := range s.Report.Coverage.Tools {
			analyzers[tc.Analyzer] = true
		}
	}
	names := make([]string, 0, len(analyzers))
	for a := range analyzers {
		names = append(names, a)
	}
	slices.Sort(names)
	for _, a := range names {
		label := func(s Side, what string) *string {
			tcs := toolsOf(s.Report, a)
			if len(tcs) == 0 {
				return nil
			}
			var parts []string
			for _, tc := range tcs {
				switch what {
				case "rule_context":
					v := "unknown"
					if c := report.RuleContextOf(tc); c != nil {
						v = c.Label()
					}
					parts = append(parts, v)
				case "version":
					v := "unknown"
					if tc.ToolVersion != nil {
						v = *tc.ToolVersion
					}
					parts = append(parts, v)
				case "result":
					state := "failed"
					if succeededTool(s.Report, tc) {
						state = "succeeded"
					}
					parts = append(parts, tc.TaskKey+"="+state+"/"+tc.ExitClass)
				case "severity_table":
					parts = append(parts, cmpOr(tc.SeverityTable, "none"))
				case "processed_files":
					n := "unknown"
					if tc.ProcessedFiles != nil {
						n = strconv.Itoa(*tc.ProcessedFiles)
					}
					parts = append(parts, tc.TaskKey+"="+n+"/"+strconv.Itoa(tc.FilesInScope))
				}
			}
			slices.Sort(parts)
			return ptr(strings.Join(slices.Compact(parts), ", "))
		}
		for _, what := range []string{"version", "rule_context", "severity_table", "result", "processed_files"} {
			diff("tool:"+a+":"+what, label(base, what), label(cur, what))
		}
	}
	baseModels, baseGuides := analysisLabels(base)
	curModels, curGuides := analysisLabels(cur)
	diff("analysis_model", baseModels, curModels)
	diff("analysis_guide", baseGuides, curGuides)
	diff("ai_review", ptr(base.Report.Coverage.AIReview.Status), ptr(cur.Report.Coverage.AIReview.Status))
	roles := map[string][2]*string{}
	for i, s := range []Side{base, cur} {
		for _, call := range s.Report.Coverage.ReviewCalls {
			v := roles[call.Role]
			label := call.Model + " / " + call.PackDigest
			if call.Effort != "" {
				label += " / effort " + call.Effort // a run without effort keeps its earlier label
			}
			v[i] = ptr(label)
			roles[call.Role] = v
		}
	}
	keys := make([]string, 0, len(roles))
	for k := range roles {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		diff("review:"+k, roles[k][0], roles[k][1])
	}
	return out
}

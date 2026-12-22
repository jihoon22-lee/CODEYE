package report

import (
	"sort"
	"strings"

	"github.com/jihoon22-lee/CODEYE/internal/reposettings"
	"github.com/jihoon22-lee/CODEYE/internal/toolsettings"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/builtin"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/govet"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/obsdoc"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/opengrep"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/severity"
	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
	"github.com/jihoon22-lee/CODEYE/internal/worker/source"
)

// The rows of the static analysis area the report shows first, for the
// worker's recheck of static analysis results (docs/REVIEW.md#정적-분석-결과-다시-확인,
// A188). A row is one tool finding as the decoders build it (the
// observations of one rule, place and message with a verified location);
// it is shown first when the report's grade puts it on the default list
// (gradeContext.observation, toolFindingReference) and its area is static
// analysis. The worker calls these functions with the documents it reads
// so that it rechecks exactly the rows the report would show first.

// StaticRecheckRow is one static analysis row the report shows first.
// ObservationID is the first observation of its finding, the one a recheck
// record names (record.RecheckTarget.ObservationID); Severity is the
// finding's default severity.
type StaticRecheckRow struct {
	ObservationID      string
	Tool, RuleID       string
	Message            string
	Path               string
	StartLine, EndLine int
	Severity           string
}

// StaticRecheckInput is what the default-list rule reads besides the
// document: the task, the snapshot's file digests, whether the task
// succeeded (the controller's acceptance, as the worker knows it), the
// repository's analyzer configuration (StaticToolConfig; the zero value
// when the run records none) and the repository settings file's effect
// (nil without one). Reference asks for the rows the grade puts on the
// reference list for that reason instead of the rows shown first (empty):
// a stage that reads the code can judge the rows of a noisy rule, which no
// single rule can (A192).
type StaticRecheckInput struct {
	TaskKey   string
	Lookup    func(path string) (sha string, ok bool)
	Succeeded bool
	Tools     StaticToolConfig
	Settings  *reposettings.Applied
	Reference string
}

// How many tool results the static analysis stage is handed at most: rows
// shown first, rows of the pattern scan, and found secrets.
const (
	HandedFindings = 300
	HandedPatterns = 40
	HandedSecrets  = 100
)

// handedResults counts the tool results of a finished report the static
// analysis stage had to judge, for a stage that left no record of them: the
// rows the worker hands over, by the same grade.
func handedResults(r *Report) int {
	byID := make(map[string]Observation, len(r.Observations))
	var findings, patterns, secrets int
	for _, o := range r.Observations {
		byID[o.ID] = o
		secrets += count(o.Location != nil && !o.Suppressed && ObservationArea(o) == AreaSecrets)
	}
	for _, f := range r.Findings {
		if f.Problem != nil || len(f.ObservationIDs) == 0 || findingArea(f, byID) != AreaStatic {
			continue
		}
		findings += count(f.Reference == "")
		patterns += count(f.Reference == RefNoisyRule && byID[f.ObservationIDs[0]].Tool == opengrep.AnalyzerID)
	}
	return min(findings, HandedFindings) + min(patterns, HandedPatterns) + min(secrets, HandedSecrets)
}

// StaticToolConfig is the repository's analyzer configuration record as the
// grade reads it. Only the report reads the record (TC-1247): the worker
// holds this value without looking into it and hands it back to the
// report's rule.
type StaticToolConfig struct{ rec *toolsettings.Record }

// ReadStaticToolConfig makes the record of snapshot as the run that records
// it does (toolsettings.Make; options for the options edition).
func ReadStaticToolConfig(snapshot source.Snapshot, options bool) StaticToolConfig {
	rec := toolsettings.Make(snapshot, options)
	return StaticToolConfig{rec: &rec}
}

// staticGroup is the observations of one would-be tool finding.
type staticGroup struct {
	obs      []Observation
	messages []string
	category string
	severity string
}

// StaticRowsShownFirst returns the rows of one analyzer document that the
// report shows first in the static analysis area, in the decoder's finding
// order. A secrets document has none.
func StaticRowsShownFirst(d obsdoc.Document, in StaticRecheckInput) []StaticRecheckRow {
	if obsdoc.IsSecretTask(in.TaskKey) {
		return nil
	}
	groups := map[string]*staticGroup{}
	var order []string
	for _, o := range d.Observations {
		if o.Suppressed || o.Metric != nil || o.Location == nil {
			continue
		}
		l := o.Location
		if settingsDrop(in.Settings, d.Analyzer.ID, o.RuleID, l.Path) {
			continue
		}
		if sha, ok := lookupOf(in)(l.Path); !ok || sha != l.BlobSHA256 {
			continue
		}
		sev := o.RawSeverity
		if sev != nil && !rawSeverityPattern.MatchString(*sev) {
			sev = nil
		}
		var conf *string
		if c := o.RawConfidence; c != nil && rawSeverityPattern.MatchString(*c) {
			conf = strPtr(*c)
		}
		startCol := l.StartCol
		if l.ColumnUnit != "byte" {
			startCol = 0
		}
		obs := Observation{ID: o.ID, TaskKey: in.TaskKey, Tool: d.Analyzer.ID, RuleID: o.RuleID, RawSeverity: sev, RawConfidence: conf, extraOption: o.ExtraOption,
			Location: &ObservationLocation{Path: l.Path, StartLine: l.StartLine, EndLine: l.EndLine}, PathClass: record.PathClass(l.Path)}
		k := strings.Join([]string{o.RuleID, l.Path, itoa(l.StartLine), itoa(startCol), o.RawMessage}, "\x00")
		g := groups[k]
		if g == nil {
			g = &staticGroup{}
			groups[k] = g
			order = append(order, k)
		}
		g.obs = append(g.obs, obs)
		g.messages = append(g.messages, o.RawMessage)
		g.category = o.Category
	}
	sort.Strings(order)
	for _, k := range order {
		g := groups[k]
		var def severity.Result
		for i, o := range g.obs {
			grade := ""
			if o.RawSeverity != nil {
				grade = *o.RawSeverity
			}
			if x := builtin.DefaultSeverity(d.Analyzer.ID, d.RulePack.ID, d.RulePack.Version, o.RuleID, grade, o.PathClass); i == 0 || severity.Rank(x.Severity) > severity.Rank(def.Severity) {
				def = x
			}
		}
		g.severity = def.Severity
	}
	compiler := in.Succeeded && compilerVersions(d) != nil
	return shownFirst(groups, order, in, compiler)
}

// GoVetRowsShownFirst is StaticRowsShownFirst for a go vet 0.1 document
// (GoVetDecoder's grouping: rule, place and message).
func GoVetRowsShownFirst(d govet.Document, in StaticRecheckInput) []StaticRecheckRow {
	groups := map[string]*staticGroup{}
	var order []string
	for _, o := range d.Observations {
		if o.Location == nil || o.Tool != govet.AnalyzerID || o.RuleID == "" {
			continue
		}
		l := o.Location
		if settingsDrop(in.Settings, o.Tool, o.RuleID, l.Path) {
			continue
		}
		if sha, ok := lookupOf(in)(l.Path); !ok || sha != l.BlobSHA256 {
			continue
		}
		obs := Observation{ID: o.ID, TaskKey: in.TaskKey, Tool: o.Tool, RuleID: o.RuleID,
			Location: &ObservationLocation{Path: l.Path, StartLine: l.StartLine, EndLine: l.EndLine}, PathClass: record.PathClass(l.Path)}
		k := strings.Join([]string{o.RuleID, l.Path, itoa(l.StartLine), o.RawMessage}, "\x00")
		g := groups[k]
		if g == nil {
			category := goVetCategory[o.RuleID]
			if category == "" {
				category = "correctness"
			}
			g = &staticGroup{category: category, severity: builtin.DefaultSeverity(govet.AnalyzerID, GoVetRulePack, GoVetRulePackVersion, o.RuleID, "", obs.PathClass).Severity}
			groups[k] = g
			order = append(order, k)
		}
		g.obs = append(g.obs, obs)
		g.messages = append(g.messages, o.RawMessage)
	}
	sort.Strings(order)
	return shownFirst(groups, order, in, false)
}

// shownFirst grades each group as gradeResults does and keeps the groups of
// the static analysis area on the default list, or the groups set aside for
// in.Reference.
func shownFirst(groups map[string]*staticGroup, order []string, in StaticRecheckInput, compiler bool) []StaticRecheckRow {
	var out []StaticRecheckRow
	for _, k := range order {
		g := groups[k]
		first := g.obs[0]
		if ObservationArea(first) != AreaStatic {
			continue
		}
		c := gradeContext{tools: in.Tools.rec, mypy: map[string]mypyFile{}, triage: map[string]string{}, top: map[string]bool{}, compiler: map[string]bool{}, security: map[string]bool{}}
		if compiler {
			c.compiler[in.TaskKey] = true
		}
		if g.category == "security" {
			for _, o := range g.obs {
				c.security[o.ID] = true
			}
		}
		shown := false
		for _, o := range g.obs {
			if c.observation(o) == "" {
				shown = true
				break
			}
		}
		if in.Reference == "" && !shown || in.Reference != "" && (shown || c.observation(first) != in.Reference) {
			continue
		}
		l := first.Location
		out = append(out, StaticRecheckRow{ObservationID: first.ID, Tool: first.Tool, RuleID: first.RuleID, Message: g.messages[0], Path: l.Path,
			StartLine: l.StartLine, EndLine: l.EndLine, Severity: g.severity})
	}
	return out
}

// settingsDrop reports an observation the repository settings leave out of
// the report (settingsFilter).
func settingsDrop(a *reposettings.Applied, tool, rule, path string) bool {
	return a != nil && (path != "" && a.Excludes(path) || a.RuleDisabled(tool, rule))
}

func lookupOf(in StaticRecheckInput) func(string) (string, bool) {
	if in.Lookup == nil {
		return func(string) (string, bool) { return "", false }
	}
	return in.Lookup
}

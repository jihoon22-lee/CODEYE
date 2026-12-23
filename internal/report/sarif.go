package report

import (
	"bytes"
	"encoding/json"
	"net/url"
	"sort"
	"strings"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
)

// FormatSARIF is the SARIF 2.1.0 export (docs/REPORT.md#sarif-내보내기). It is
// rendered from the same projection as the other formats: the code-free
// projection keeps no tool message, model prose, symbol or fingerprint, so
// neither does its SARIF.
const FormatSARIF = "sarif"

// SARIF constants. The schema is vendored under schemas/third_party for the
// tests; the URI written into the document is the official one.
const (
	SARIFVersion   = "2.1.0"
	SARIFSchemaURI = "https://docs.oasis-open.org/sarif/sarif/v2.1.0/errata01/os/schemas/sarif-schema-2.1.0.json"
	// SARIFFingerprintKey names CODEYE's finding identity in
	// result.partialFingerprints. The value is the stored fingerprint
	// (scheme prefix included), so it is stable across runs exactly as the
	// comparison is.
	SARIFFingerprintKey = "codeyeFindingFingerprint/v1"
	// sarifSourceRoot is the uriBaseId every path is relative to: the root
	// of the analysed snapshot.
	sarifSourceRoot = "SRCROOT"
	// sarifReviewRulePrefix names the rules of AI code review findings,
	// "codeye.review/<category>"; tool findings use "<analyzer>/<rule>".
	sarifReviewRulePrefix = "codeye.review/"
)

// SARIF origin values of a result's properties: the tool diagnostic and the
// AI code review candidate are different records (docs/REPORT.md#검증-상태).
const (
	SARIFOriginTool  = "tool_diagnostic"
	SARIFOriginModel = "ai_code_review"
)

// FindingOrigin tells a tool diagnostic from an AI code review candidate. It
// reads the recorded producer and, where the projection removed it (code-free
// exports, builder 2 and older), the finding ID: AI code review findings are
// "review_…", tool findings are built from observations.
func FindingOrigin(f Finding) string {
	if b := f.FingerprintBasis; b != nil {
		if b.Producer == "model" {
			return SARIFOriginModel
		}
		if b.Producer == "tool" {
			return SARIFOriginTool
		}
	}
	if strings.HasPrefix(f.ID, "review_") {
		return SARIFOriginModel
	}
	return SARIFOriginTool
}

// sarifLevel maps the product severity to a SARIF level: critical and high
// are errors, medium a warning, low and info notes.
func sarifLevel(severity string) string {
	switch severity {
	case "critical", "high":
		return "error"
	case "medium":
		return "warning"
	default:
		return "note"
	}
}

// sarifKind is the SARIF result kind of a finding. A refuted finding was
// checked and found not to hold, or to be fixed ("pass"). An AI code review
// candidate that was not verified, or whose verification was inconclusive,
// asks for a human ("review"). Tool diagnostics and supported or reproduced
// findings are rule failures ("fail"). SARIF requires level "none" for every
// kind but "fail".
func sarifKind(f Finding, origin string) string {
	switch {
	case f.Validation == ValidationRefuted:
		return "pass"
	case origin == SARIFOriginModel && (f.Validation == ValidationUnreviewed || f.Validation == ValidationInconclusive):
		return "review"
	}
	return "fail"
}

type sarifLog struct {
	Schema  string     `json:"$schema"`
	Version string     `json:"version"`
	Runs    []sarifRun `json:"runs"`
}

type sarifRun struct {
	Tool                     sarifTool                    `json:"tool"`
	Invocations              []sarifInvocation            `json:"invocations"`
	AutomationDetails        sarifAutomation              `json:"automationDetails"`
	VersionControlProvenance []sarifVersionControl        `json:"versionControlProvenance,omitempty"`
	OriginalURIBaseIDs       map[string]sarifArtifactBase `json:"originalUriBaseIds"`
	Language                 string                       `json:"language"`
	Results                  []sarifResult                `json:"results"`
	Properties               map[string]any               `json:"properties"`
}

type sarifTool struct {
	Driver sarifDriver `json:"driver"`
}

type sarifDriver struct {
	Name           string         `json:"name"`
	Version        string         `json:"version"`
	InformationURI string         `json:"informationUri,omitempty"`
	Rules          []sarifRule    `json:"rules"`
	Notifications  []sarifRule    `json:"notifications,omitempty"`
	Properties     map[string]any `json:"properties,omitempty"`
}

type sarifText struct {
	Text string `json:"text"`
}

type sarifRule struct {
	ID                   string          `json:"id"`
	Name                 string          `json:"name,omitempty"`
	ShortDescription     *sarifText      `json:"shortDescription,omitempty"`
	DefaultConfiguration *sarifRuleLevel `json:"defaultConfiguration,omitempty"`
	Properties           map[string]any  `json:"properties,omitempty"`
}

type sarifRuleLevel struct {
	Level string `json:"level"`
}

type sarifInvocation struct {
	ExecutionSuccessful        bool                `json:"executionSuccessful"`
	ToolExecutionNotifications []sarifNotification `json:"toolExecutionNotifications"`
	Properties                 map[string]any      `json:"properties"`
}

type sarifNotification struct {
	Descriptor sarifDescriptorRef `json:"descriptor"`
	Level      string             `json:"level"`
	Message    sarifText          `json:"message"`
	Properties map[string]any     `json:"properties"`
}

type sarifDescriptorRef struct {
	ID    string `json:"id"`
	Index int    `json:"index"`
}

type sarifAutomation struct {
	ID string `json:"id"`
}

type sarifVersionControl struct {
	RepositoryURI string `json:"repositoryUri"`
	RevisionID    string `json:"revisionId,omitempty"`
}

type sarifArtifactBase struct {
	Description sarifText `json:"description"`
}

type sarifResult struct {
	RuleID              string            `json:"ruleId"`
	RuleIndex           int               `json:"ruleIndex"`
	Kind                string            `json:"kind"`
	Level               string            `json:"level"`
	Message             sarifText         `json:"message"`
	Locations           []sarifLocation   `json:"locations,omitempty"`
	RelatedLocations    []sarifLocation   `json:"relatedLocations,omitempty"`
	PartialFingerprints map[string]string `json:"partialFingerprints,omitempty"`
	Suppressions        []sarifSuppressed `json:"suppressions,omitempty"`
	Properties          map[string]any    `json:"properties"`
}

type sarifLocation struct {
	ID               *int                  `json:"id,omitempty"`
	PhysicalLocation sarifPhysicalLocation `json:"physicalLocation"`
	Message          *sarifText            `json:"message,omitempty"`
	Properties       map[string]any        `json:"properties,omitempty"`
}

type sarifPhysicalLocation struct {
	ArtifactLocation sarifArtifactLocation `json:"artifactLocation"`
	Region           *sarifRegion          `json:"region,omitempty"`
}

type sarifArtifactLocation struct {
	URI       string `json:"uri"`
	URIBaseID string `json:"uriBaseId"`
}

type sarifRegion struct {
	StartLine int `json:"startLine"`
	EndLine   int `json:"endLine"`
}

type sarifSuppressed struct {
	Kind          string `json:"kind"`
	Status        string `json:"status"`
	Justification string `json:"justification"`
}

// sarifURI is the relative URI of a snapshot path: every segment
// percent-encoded, "/" kept.
func sarifURI(path string) string {
	segments := strings.Split(path, "/")
	for i, s := range segments {
		segments[i] = url.PathEscape(s)
	}
	return strings.Join(segments, "/")
}

func sarifPhysical(path string, start, end int) sarifPhysicalLocation {
	p := sarifPhysicalLocation{ArtifactLocation: sarifArtifactLocation{URI: sarifURI(path), URIBaseID: sarifSourceRoot}}
	// A missing or invalid line range leaves the region out: the result then
	// names the whole file, never a guessed line.
	if start >= 1 && end >= start {
		p.Region = &sarifRegion{StartLine: start, EndLine: end}
	}
	return p
}

// RenderSARIF renders the projected report r as one SARIF 2.1.0 log. digest
// is the SHA-256 of the projection's JSON document, recorded so the SARIF can
// be matched to the JSON export. Every status, count and level comes from the
// structured report: findings become results, task and AI review states
// become tool execution notifications.
func RenderSARIF(r Report, digest string, l Locale) ([]byte, error) {
	obs := make(map[string]Observation, len(r.Observations))
	for _, o := range r.Observations {
		obs[o.ID] = o
	}
	rules := []sarifRule{}
	ruleIndex := map[string]int{}
	results := make([]sarifResult, 0, len(r.Findings))
	for _, f := range r.Findings {
		origin := FindingOrigin(f)
		ruleID, rule := sarifFindingRule(l, f, origin, obs)
		i, ok := ruleIndex[ruleID]
		if !ok {
			i = len(rules)
			ruleIndex[ruleID] = i
			rules = append(rules, rule)
		}
		results = append(results, sarifFindingResult(r, f, origin, ruleID, i, obs))
	}

	notes, descriptors := sarifNotifications(r, l)
	props := map[string]any{
		"codeye": map[string]any{
			"reportId":       r.ID,
			"runId":          r.RunID,
			"revision":       r.Revision,
			"reportSha256":   digest,
			"includeCode":    r.Export.IncludeCode,
			"status":         r.Status,
			"qualityVerdict": r.QualityVerdict,
			"builder":        r.Builder.ID + "/" + r.Builder.Version,
			"snapshotId":     r.Inputs.SnapshotID,
			"profile":        r.Inputs.Profile,
			"aiReview":       r.Coverage.AIReview.Status,
			"summary":        r.Summary,
			"limitations":    nonNilStrings(r.Limitations),
		},
	}
	run := sarifRun{
		Tool: sarifTool{Driver: sarifDriver{
			Name: "CODEYE", Version: r.Builder.Version, Rules: rules, Notifications: descriptors,
			Properties: map[string]any{"builder": r.Builder.ID},
		}},
		Invocations: []sarifInvocation{{
			// The analysis succeeded only when the report is completed: a
			// partial, failed or cancelled report says some part did not run.
			ExecutionSuccessful:        r.Status == StatusCompleted,
			ToolExecutionNotifications: notes,
			Properties:                 map[string]any{"reportStatus": r.Status},
		}},
		AutomationDetails: sarifAutomation{ID: "codeye/" + r.Inputs.Profile + "/"},
		OriginalURIBaseIDs: map[string]sarifArtifactBase{
			sarifSourceRoot: {Description: sarifText{Text: l.Label("sarif.source_root")}},
		},
		Language:   "ko",
		Results:    results,
		Properties: props,
	}
	if vc, ok := sarifProvenance(r); ok {
		run.VersionControlProvenance = []sarifVersionControl{vc}
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(sarifLog{Schema: SARIFSchemaURI, Version: SARIFVersion, Runs: []sarifRun{run}}); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func nonNilStrings(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// sarifProvenance names the analysed Git repository and commit. A local or
// NFS folder has no repository URI and is left out.
func sarifProvenance(r Report) (sarifVersionControl, bool) {
	if r.Project == nil || r.Inputs.SourceKind != string(domain.SourceGit) {
		return sarifVersionControl{}, false
	}
	if _, err := domain.RepositoryHost(r.Project.Source); err != nil {
		return sarifVersionControl{}, false
	}
	vc := sarifVersionControl{RepositoryURI: r.Project.Source}
	if c := r.Inputs.CommitSHA; c != nil && domain.ValidObjectID(*c) {
		vc.RevisionID = *c
	}
	return vc, true
}

// sarifFindingRule is the stable rule of a finding: "<analyzer>/<rule>" of
// its first observation for a tool diagnostic, "codeye.review/<category>"
// for an AI code review finding. Rule IDs do not depend on the projection.
func sarifFindingRule(l Locale, f Finding, origin string, obs map[string]Observation) (string, sarifRule) {
	if origin == SARIFOriginTool && len(f.ObservationIDs) > 0 {
		if o, ok := obs[f.ObservationIDs[0]]; ok && o.Tool != "" && o.RuleID != "" {
			id := o.Tool + "/" + o.RuleID
			rule := sarifRule{ID: id, Name: o.RuleID, Properties: map[string]any{"analyzer": o.Tool, "origin": SARIFOriginTool}}
			if d := l.ruleDescription(o.Tool, o.RuleID, ""); d != "" {
				rule.ShortDescription = &sarifText{Text: firstSentence(d)}
			}
			return id, rule
		}
	}
	category := f.Category
	if category == "" {
		category = "unclassified"
	}
	if origin == SARIFOriginTool {
		id := "codeye.tool/" + category
		return id, sarifRule{ID: id, Name: category, Properties: map[string]any{"origin": SARIFOriginTool, "category": category}}
	}
	id := sarifReviewRulePrefix + category
	return id, sarifRule{ID: id, Name: category, ShortDescription: &sarifText{Text: l.Label("sarif.review_rule") + ": " + category},
		Properties: map[string]any{"origin": SARIFOriginModel, "category": category}}
}

func sarifFindingResult(r Report, f Finding, origin, ruleID string, ruleIndex int, obs map[string]Observation) sarifResult {
	kind := sarifKind(f, origin)
	level := "none"
	if kind == "fail" {
		level = sarifLevel(f.Severity)
	}
	title := strings.TrimSpace(f.Title)
	if title == "" {
		title = ruleID
	}
	res := sarifResult{RuleID: ruleID, RuleIndex: ruleIndex, Kind: kind, Level: level, Message: sarifText{Text: title}}
	for _, loc := range f.Locations {
		if domain.ValidateEvidencePath(loc.Path) != nil {
			continue
		}
		res.Locations = append(res.Locations, sarifLocation{PhysicalLocation: sarifPhysical(loc.Path, loc.StartLine, loc.EndLine)})
	}
	counter := map[string]bool{}
	for _, id := range f.CounterevidenceIDs {
		counter[id] = true
	}
	next := 1
	addRelated := func(path string, start, end int, text string, props map[string]any) {
		if domain.ValidateEvidencePath(path) != nil {
			return
		}
		id := next
		next++
		loc := sarifLocation{ID: &id, PhysicalLocation: sarifPhysical(path, start, end), Properties: props}
		if text != "" {
			loc.Message = &sarifText{Text: text}
		}
		res.RelatedLocations = append(res.RelatedLocations, loc)
	}
	for _, e := range f.Evidence {
		if e.Location == nil {
			continue
		}
		role := "evidence"
		if counter[e.ID] {
			role = "counterevidence"
		}
		addRelated(e.Location.Path, e.Location.StartLine, e.Location.EndLine, e.Description, map[string]any{"role": role, "evidenceId": e.ID, "evidenceKind": e.Kind})
	}
	for _, id := range f.ObservationIDs {
		o, ok := obs[id]
		if !ok {
			continue
		}
		for _, rel := range o.Related {
			if rel.Location == nil {
				continue
			}
			text := ""
			if rel.RawMessage != nil {
				text = *rel.RawMessage
			}
			addRelated(rel.Location.Path, rel.Location.StartLine, rel.Location.EndLine, text, map[string]any{"role": "tool_related", "kind": rel.Kind, "observationId": o.ID})
		}
	}
	// The identity is the stored fingerprint and only the export with code
	// carries one: the code-free projection removes it (an unkeyed digest
	// over code-derived inputs would confirm guessed code).
	if r.Export.IncludeCode && f.Fingerprint != "" {
		res.PartialFingerprints = map[string]string{SARIFFingerprintKey: f.Fingerprint}
	}
	// A human decision recorded at publication that hides the finding is a
	// SARIF suppression; a model's refutation is not (it is kind "pass").
	if HiddenDisposition(f.Disposition) {
		res.Suppressions = []sarifSuppressed{{Kind: "external", Status: "accepted", Justification: "codeye disposition: " + f.Disposition}}
	}
	props := map[string]any{
		"findingId":   f.ID,
		"origin":      origin,
		"validation":  f.Validation,
		"severity":    f.Severity,
		"category":    f.Category,
		"disposition": f.Disposition,
		"tags":        []string{origin, f.Category, "validation:" + f.Validation},
	}
	if len(f.ObservationIDs) > 0 {
		props["observationIds"] = f.ObservationIDs
	}
	res.Properties = props
	return res
}

// sarifNotifications turns every task that did not succeed and an AI review
// that was not performed into tool execution notifications, so an analyzer
// that did not run is visible, never silently absent. The descriptors are
// the reason or status codes, listed in driver.notifications.
func sarifNotifications(r Report, l Locale) ([]sarifNotification, []sarifRule) {
	notes := []sarifNotification{}
	descriptors := []sarifRule{}
	index := map[string]int{}
	add := func(code, level, text string, props map[string]any) {
		i, ok := index[code]
		if !ok {
			i = len(descriptors)
			index[code] = i
			descriptors = append(descriptors, sarifRule{ID: code, ShortDescription: &sarifText{Text: l.Code(code)}})
		}
		notes = append(notes, sarifNotification{Descriptor: sarifDescriptorRef{ID: code, Index: i}, Level: level, Message: sarifText{Text: text}, Properties: props})
	}
	tasks := append([]Task(nil), r.Tasks...)
	sort.SliceStable(tasks, func(i, j int) bool { return tasks[i].Key < tasks[j].Key })
	for _, t := range tasks {
		if t.Status == string(domain.TaskSucceeded) {
			continue
		}
		code := "task_" + t.Status
		if t.Reason != nil && *t.Reason != "" {
			code = *t.Reason
		}
		text := t.Key + ": " + l.Label("task_status."+t.Status)
		if t.Reason != nil && *t.Reason != "" {
			text += " — " + l.Code(*t.Reason)
		}
		add(code, sarifTaskLevel(t), text, map[string]any{"taskKey": t.Key, "taskStatus": t.Status, "requiredForVerdict": t.RequiredForVerdict})
	}
	for _, tc := range r.Coverage.Tools {
		if strings.HasPrefix(tc.ExitClass, "success") {
			continue
		}
		code := "tool_" + tc.ExitClass
		add(code, "warning", tc.Analyzer+" ("+tc.TaskKey+"): "+tc.ExitClass, map[string]any{"taskKey": tc.TaskKey, "analyzer": tc.Analyzer, "exitClass": tc.ExitClass})
	}
	if a := r.Coverage.AIReview; a.Status != AIReviewPerformed {
		code := "ai_review_" + a.Status
		text := l.Label("sarif.ai_review") + ": " + l.Label("sarif.ai_review_status."+a.Status)
		props := map[string]any{"aiReview": a.Status}
		if a.Reason != nil && *a.Reason != "" {
			code = *a.Reason
			text += " — " + l.Code(*a.Reason)
			props["reason"] = *a.Reason
		}
		// An AI review the run did not ask for is information, not a
		// warning (A181).
		level := "warning"
		if a.Status == AIReviewNotRequested {
			level = "note"
		}
		add(code, level, text, props)
	}
	return notes, descriptors
}

// sarifTaskLevel: a required task that failed is an error; anything else
// that did not succeed (an optional task, a policy skip, an unsupported
// toolchain) is a warning, and a policy skip of an optional task a note.
func sarifTaskLevel(t Task) string {
	switch {
	case t.Status == string(domain.TaskSkippedPolicy) && !t.RequiredForVerdict:
		return "note"
	case t.RequiredForVerdict && t.Status != string(domain.TaskSkippedPolicy):
		return "error"
	}
	return "warning"
}

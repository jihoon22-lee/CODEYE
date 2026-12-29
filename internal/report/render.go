package report

import (
	"html/template"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Formats the API can export. JSON is the stored canonical document (or its
// code-free projection); Markdown and HTML are rendered from the same Report
// value, so every format shows the same Summary.
const (
	FormatJSON     = "json"
	FormatMarkdown = "markdown"
	FormatHTML     = "html"
)

// Formats lists the supported export formats.
var Formats = []string{FormatJSON, FormatMarkdown, FormatHTML, FormatSARIF}

// view is the shared, already-translated model of both text formats.
type view struct {
	R             Report
	L             Locale
	Digest        string
	DigestShort   string
	ManifestShort string
	Banner        string
	Counts        []countRow
	Limitations   []string
	Notes         []string
	Processed     string
	Message       map[string]string // observation id -> message or omission label
	FindingTitle  map[string]string
	// Read-only indexes for this projection only. Both layouts reuse the
	// translated titles and the section tables' source records.
	observations map[string]Observation
	findings     map[string]Finding
	cases        map[string]AssessmentCase
	counterpart  map[string]string
	brief        bool // assessment summary, with evidence beside each decision
}

type countRow struct{ Name, Label, Value string }

func newView(r Report, digest string, l Locale) view {
	v := view{R: r, L: l, Digest: digest, DigestShort: short(digest), ManifestShort: short(r.Inputs.ManifestSHA256), Message: make(map[string]string, len(r.Observations))}
	if r.Analysis != nil && r.Analysis.Assessment != nil {
		v.cases = make(map[string]AssessmentCase, len(r.Analysis.Assessment.Cases))
		for _, c := range r.Analysis.Assessment.Cases {
			v.cases[c.FindingID] = c
			if id := c.RelatedFindingID; id != "" {
				if v.counterpart == nil {
					v.counterpart = map[string]string{}
				}
				v.counterpart[id], v.counterpart[c.FindingID] = c.FindingID, id
			}
		}
	}
	switch r.Status {
	case StatusPartial:
		v.Banner = l.Label("banner_partial")
	case StatusFailed:
		v.Banner = l.Label("banner_failed")
	case StatusCancelled:
		v.Banner = l.Label("banner_cancelled")
	default:
		v.Banner = l.Label("banner_completed")
	}
	s := r.Summary
	v.Counts = []countRow{
		{"raw_observations", l.Label("count.tool_reported"), strconv.Itoa(s.RawObservations)},
		{"unresolved_observations", l.Label("count.tool_location_unverified"), strconv.Itoa(s.UnresolvedObservations)},
		{"total_findings", l.Label("count.total_findings"), strconv.Itoa(s.TotalFindings)},
		{"actionable_findings", l.Label("count.actionable_findings"), strconv.Itoa(s.ActionableFindings)},
		{"pending_candidates", l.Label("count.pending_candidates"), strconv.Itoa(s.PendingCandidates)},
		{"refuted_findings", l.Label("count.refuted_findings"), strconv.Itoa(s.RefutedFindings)},
	}
	countFixedToo(l, r, v.Counts)
	if s.MetricObservations > 0 {
		// Structure metrics (docs/ANALYZERS.md) are a subset of the raw
		// observations, shown apart and never as defects.
		v.Counts = append(v.Counts, countRow{"metric_observations", l.Label("metric_observations"), strconv.Itoa(s.MetricObservations)})
	}
	for _, c := range r.Limitations {
		v.Limitations = append(v.Limitations, l.Code(c))
	}
	for _, c := range r.Coverage.Notes {
		v.Notes = append(v.Notes, l.Code(c))
	}
	v.Processed = l.Label("unknown")
	if r.Coverage.ToolProcessedFiles != nil {
		v.Processed = strconv.Itoa(*r.Coverage.ToolProcessedFiles)
	}
	observations := make(map[string]Observation, len(r.Observations))
	for _, o := range r.Observations {
		observations[o.ID] = o
		if o.RawMessage != nil {
			v.Message[o.ID] = *o.RawMessage
		} else {
			v.Message[o.ID] = l.Label("message_omitted")
		}
		if m := o.Metric; m != nil {
			v.Message[o.ID] = "[" + l.Label("metric_marker") + ": " + m.Name + " " + strconv.Itoa(m.Value) + " >= " + strconv.Itoa(m.Threshold) + " " + m.Unit + "] " + v.Message[o.ID]
		}
	}
	if r.hasSections() {
		v.observations = observations
		v.findings = make(map[string]Finding, len(r.Findings))
	}
	v.FindingTitle = make(map[string]string, len(r.Findings))
	for _, f := range r.Findings {
		if v.findings != nil {
			v.findings[f.ID] = f
		}
		if len(f.ObservationIDs) > 0 {
			v.FindingTitle[f.ID] = diagnosticFindingTitle(l, f, observations[f.ObservationIDs[0]])
		} else {
			v.FindingTitle[f.ID] = f.Title
		}
	}
	return v
}

func short(s string) string {
	if len(s) > 12 {
		return s[:12]
	}
	return s
}

// --- Markdown ----------------------------------------------------------------

// RenderMarkdown renders r. Every dynamic value is either escaped plain text
// or a code span, so tool text cannot create links, images, HTML or table
// structure.
func RenderMarkdown(r Report, digest string, l Locale) []byte {
	return RenderMarkdownAt(r, digest, l, DetailFull)
}

func renderLegacyMarkdown(p func(...string), v view) {
	r, digest, l := v.R, v.Digest, v.L
	mdHeader(p, r, v, l)
	mdPart(p, v.ReadingGuide(), l)
	p("## ", mdText(l.Label("summary")))
	p()
	p("| ", mdText(l.Label("raw_to_findings")), " | 수 |")
	p("|---|---|")
	for _, c := range v.Counts {
		p("| ", mdText(c.Label), " | ", c.Value, " |")
	}
	p()
	if len(r.Summary.Priorities) > 0 {
		p(mdText(l.Label("overview.remaining")))
		for _, id := range r.Summary.Priorities {
			p("- ", mdText(v.FindingTitle[id]))
		}
		p()
	}
	mdAIReview(p, r, l, "## ")
	mdCoverage(p, r, v, l, "## ")
	mdTasks(p, r, l, "## ")
	p("## ", mdText(l.Label("findings")))
	p()
	p(mdText(l.Label("code_excerpt_none")))
	p()
	if len(r.Findings) == 0 {
		p(mdText(noneText(l, "no_findings", AnalysisCoverage(r))))
		p()
	}
	for _, f := range r.Findings {
		f.Title = v.FindingTitle[f.ID]
		mdFinding(p, l, f, citedTextNote(l, r, f), nil, "### ", false)
	}
	p("## ", mdText(l.Label("observations")))
	p()
	if len(r.Observations) == 0 {
		p(mdText(noneText(l, "no_observations", AnalysisCoverage(r))))
	} else {
		p("| id | task | rule | 위치 | 상태 | 근거 | 메시지 |")
		p("|---|---|---|---|---|---|---|")
		for _, o := range r.Observations {
			loc := l.Label("none")
			if o.Location != nil {
				loc = o.Location.Path + ":" + strconv.Itoa(o.Location.StartLine) + ":" + strconv.Itoa(o.Location.StartCol)
			}
			p("| ", mdCode(o.ID), " | ", mdCode(o.TaskKey), " | ", mdCode(o.RuleID), " | ", mdCode(loc), " | ", mdCode(o.LocationState), " | ", mdCode(o.EvidenceState), " | ", mdCode(v.Message[o.ID]), " |")
		}
	}
	p()
	mdAppendix(p, r, v, l, "## ")
	mdTechnical(p, r, v, l)
	p("digest sha256: ", mdCode(digest))
}

// mdHeader is the identity table and status banner both layouts start with.
func mdHeader(p func(...string), r Report, v view, l Locale) {
	p("# ", mdText(l.Label("title")))
	p()
	p("| 항목 | 값 |")
	p("|---|---|")
	row := func(k, val string) { p("| ", mdText(k), " | ", val, " |") }
	for _, field := range v.Identity() {
		row(field.Label, mdText(field.Value))
	}
	p()
	p("> ", mdText(v.Banner))
	p()
}

// SourceCredentialText names the credential of the snapshot's Git fetch
// and its host ("" when the report does not record one).
func (v view) SourceCredentialText() string {
	c := v.R.Inputs.SourceCredential
	if c == nil {
		return ""
	}
	return v.L.Label("credential."+c.Kind) + " · " + c.Host
}

// Identity shows only recorded facts. Older revisions have a publication time
// but no worker interval or project metadata.
func (v view) Identity() []countRow {
	var fields []countRow
	add := func(key, value string) {
		if value != "" {
			fields = append(fields, countRow{Name: key, Label: v.L.Label(key), Value: value})
		}
	}
	if p := v.R.Project; p != nil {
		add("identity.project", p.Name)
		add("identity.source", p.Source)
		add("identity.start", p.StartedAt)
		add("identity.finish", p.FinishedAt)
	}
	if v.R.Inputs.CommitSHA != nil {
		add("identity.commit", *v.R.Inputs.CommitSHA)
	}
	add("identity.credential", v.SourceCredentialText())
	add("identity.status", v.L.Label("status."+v.R.Status))
	add("identity.verdict", v.L.Label("verdict."+v.R.QualityVerdict))
	if v.R.Project == nil || v.R.Project.FinishedAt == "" {
		add("identity.published", v.R.CreatedAt)
	}
	return fields
}

func mdTechnical(p func(...string), r Report, v view, l Locale) {
	mdPart(p, v.FindingReferences(), l)
	p("### ", mdText(l.Label("identity.technical")))
	p()
	p("| 항목 | 값 |")
	p("|---|---|")
	row := func(k, val string) { p("| ", mdText(k), " | ", val, " |") }
	row("report", mdCode(r.ID)+" rev "+mdCode(strconv.Itoa(r.Revision)))
	row("digest", mdCode(v.DigestShort))
	row("status", mdCode(r.Status))
	row("quality_verdict", mdCode(r.QualityVerdict))
	row("run", mdCode(r.RunID))
	row("attempt", mdCode(r.Attempt.ID)+" #"+mdCode(strconv.FormatInt(r.Attempt.Number, 10))+" epoch "+mdCode(strconv.FormatInt(r.Attempt.LeaseEpoch, 10)))
	row("snapshot", mdCode(r.Inputs.SnapshotID)+" manifest "+mdCode(v.ManifestShort))
	if r.Inputs.CommitSHA != nil {
		row("commit", mdCode(*r.Inputs.CommitSHA))
	}
	if c := r.Inputs.SourceCredential; c != nil {
		row("source_credential", mdCode(c.Kind)+" "+mdCode(c.Host))
	}
	row("profile", mdCode(r.Inputs.Profile))
	row("created_at", mdCode(r.CreatedAt))
	if r.Export.IncludeCode {
		row("export", mdText(l.Label("export_full")))
	} else {
		row("export", mdText(l.Label("export_codefree")))
	}
	p()
}

// FindingReferences keeps the stored keys for readers cross-checking the JSON.
func (v view) FindingReferences() secPart {
	if v.brief || len(v.R.Findings) == 0 {
		return secPart{}
	}
	table := &secTable{Head: []string{v.L.Label("col.finding"), v.L.Label("col.title"), v.L.Label("finding.evidence"), v.L.Label("finding.observations")}}
	for _, f := range v.R.Findings {
		var ids []string
		for _, e := range f.Evidence {
			ids = append(ids, e.ID)
		}
		table.Rows = append(table.Rows, []secCell{code(f.ID), txt(v.FindingTitle[f.ID]), code(joinOr(ids, "-")), code(joinOr(f.ObservationIDs, "-"))})
	}
	return secPart{Fold: v.L.Label("finding.references"), Table: table}
}

func mdAIReview(p func(...string), r Report, l Locale, h string) {
	p(h, mdText(l.Label("ai_review")))
	p()
	ai := r.Coverage.AIReview
	reason := ""
	if ai.Reason != nil {
		reason = " " + mdReason(l, *ai.Reason)
	}
	p("상태: ", mdCode(ai.Status), reason)
	p()
	for _, a := range r.ProviderAnswers() {
		status := "HTTP 상태 없음"
		if a.Status != 0 {
			status = "HTTP " + mdCode(strconv.Itoa(a.Status))
		}
		if a.Error != "" {
			status += " " + mdCode(a.Error)
		}
		line := "모델 공급자 응답: " + status + " · 이 응답으로 끝난 호출 " + strconv.Itoa(a.Ended) + "개"
		if a.NotSent > 0 {
			line += " · 그 때문에 보내지 않은 호출 " + strconv.Itoa(a.NotSent) + "개"
		}
		p(line)
		p()
	}
	p("| task | 상태 | 결과 |")
	p("|---|---|---|")
	for _, t := range ai.RequiredTasks {
		st := l.Label("none")
		if t.TaskStatus != nil {
			st = *t.TaskStatus
		}
		reason := ""
		if t.Reason != nil {
			reason = " " + mdReason(l, *t.Reason)
		}
		p("| ", mdCode(t.Key), " | ", mdCode(st), " | ", mdCode(t.Result), reason, " |")
	}
	p()
	if len(ai.OptionalTasks) > 0 {
		p(mdText(l.Label("ai_review_optional")))
		p()
		p("| task | 상태 | 결과 |")
		p("|---|---|---|")
		for _, t := range ai.OptionalTasks {
			st, reason := l.Label("none"), ""
			if t.TaskStatus != nil {
				st = *t.TaskStatus
			}
			if t.Reason != nil {
				reason = " " + mdReason(l, *t.Reason)
			}
			p("| ", mdCode(t.Key), " | ", mdCode(st), " | ", mdCode(t.Result), reason, " |")
		}
		p()
	}
	for _, c := range r.Coverage.ReviewCalls {
		pack := ""
		if c.PackID != "" {
			pack = " " + mdCode(c.PackID+"@"+c.PackVersion)
		}
		role := mdCode(c.Role)
		if c.Purpose != "" {
			role += " (" + mdText(l.Label("call."+c.Purpose)) + ")"
		}
		model := mdCode(c.Model)
		if c.Effort != "" {
			model += " · effort " + mdCode(c.Effort)
		}
		if c.OutputCap > 0 {
			model += " · 출력 상한 " + mdCode(strconv.Itoa(c.OutputCap)) + " 소진"
		}
		if c.ProviderStatus != 0 {
			model += " · 공급자 HTTP " + mdCode(strconv.Itoa(c.ProviderStatus))
		}
		if c.ProviderError != "" {
			model += " · 공급자 오류 " + mdCode(c.ProviderError)
		}
		if c.ProviderEarlier {
			model += " · 앞선 호출의 공급자 실패로 보내지 않음"
		}
		p("- ", mdText(view{R: r, L: l}.CallLabel(c)), " ", role, " · ", model, " · OpenCode ", mdCode(c.Version), " · ", mdCode(c.Outcome), " · 지침", pack, " ", mdCode(c.PackDigest))
	}
	p()
}

func mdCoverage(p func(...string), r Report, v view, l Locale, h string) {
	p(h, mdText(l.Label("coverage")))
	p()
	p("- scope: ", mdCode(r.Coverage.ScopeMode))
	p("- inventory_files: ", strconv.Itoa(r.Coverage.InventoryFiles))
	p("- tool_processed_files: ", mdText(v.Processed))
	llm := l.Label("unknown")
	if r.Coverage.LLMExposedFiles != nil {
		llm = strconv.Itoa(*r.Coverage.LLMExposedFiles)
	}
	p("- llm_exposed_files: ", mdText(llm))
	p("- test_status: ", mdCode(r.Coverage.TestStatus))
	for _, n := range v.Notes {
		p("- ", mdText(n))
	}
	p()
	if len(r.Coverage.Tools) > 0 {
		p("| task | 도구 | 버전 | exit class | 범위 파일 | 처리 파일 | 제외 | 미목록 | 단위 상태 | 한계 |")
		p("|---|---|---|---|---|---|---|---|---|---|")
		for _, t := range r.Coverage.Tools {
			ver := l.Label("unknown")
			if t.ToolVersion != nil {
				ver = *t.ToolVersion
			}
			proc := l.Label("unknown")
			if t.ProcessedFiles != nil {
				proc = strconv.Itoa(*t.ProcessedFiles)
			}
			p("| ", mdCode(t.TaskKey), " | ", mdCode(t.Analyzer), " | ", mdCode(ver), " | ", mdCode(t.ExitClass), " | ", strconv.Itoa(t.FilesInScope), " | ", mdText(proc), " | ",
				strconv.Itoa(t.IgnoredFiles), " | ", strconv.Itoa(t.UnlistedFiles), " | ", mdUnits(l, t.Packages), " | ", mdLimits(l, t.Limitations), " |")
		}
		p()
	}
}

func mdTasks(p func(...string), r Report, l Locale, h string) {
	p(h, mdText(l.Label("tasks")))
	p()
	p("| task | 필수 | 상태 | 사유 |")
	p("|---|---|---|---|")
	for _, t := range r.Tasks {
		reason := mdText(l.Label("none"))
		if t.Reason != nil {
			reason = mdReason(l, *t.Reason)
		}
		p("| ", mdCode(t.Key), " | ", strconv.FormatBool(t.RequiredForVerdict), " | ", mdCode(t.Status), " | ", reason, " |")
	}
	p()
}

// mdFinding renders one finding under heading level h.
func mdFinding(p func(...string), l Locale, f Finding, note string, notes []secItem, h string, sectioned bool) {
	if sectioned {
		mdReadingAnchor(p, f.ID)
	}
	p(h, mdText(f.Title))
	p()
	p("- ", mdText(lab(l, "category", f.Category)), " · ", mdText(tf(l, "actions.severity", lab(l, "severity", f.Severity))), " — ", mdText(f.SeverityReason))
	p("- ", mdText(l.Label("col.validation")), " · ", mdText(withNote(findingState(l, f), note)), " · ", mdText(l.Label("opening.disposition")), " · ", mdText(lab(l, "disposition", f.Disposition)))
	if x := recheckText(l, f); x != "" {
		p("- ", mdText(x))
		for _, q := range recheckQuestions(f) {
			p("  - ", mdText(l.Label("finding.recheck_questions")), " · ", mdText(q))
		}
	}
	for _, x := range notes {
		mdItem(p, x)
	}
	if x := f.LeadRefinement; x != nil {
		p("- ", mdText(l.Label("finding.lead_refinement")), " · ", mdText(x.OriginalTitle))
	}
	if len(f.MergedFindings) > 0 {
		p("- ", mdText(l.Label("finding.merged")), " · ", mdText(mergedText(l, f)))
		for _, m := range f.MergedFindings {
			p("  - ", mdText(m.Title))
			for _, line := range mergedDetails(l, m) {
				p("    - ", mdText(line))
			}
		}
	}

	if f.ChangeRelation != "" {
		p("- ", mdText(l.Label("finding.change_relation")), " · ", mdText(relationText(l, f)))
	}
	for _, e := range f.Evidence {
		if e.Excerpt != nil && e.Location != nil {
			mdCitations(p, []sourceCitation{citeSource(e.Location.Path, e.Location.StartLine, e.Location.EndLine, e.Excerpt)})
		}
	}
	for _, loc := range f.Locations {
		p("- ", mdText(l.Label("col.location")), " · ", mdCode(loc.Path+":"+strconv.Itoa(loc.StartLine)+"-"+strconv.Itoa(loc.EndLine)))
	}
	for _, cond := range f.Conditions {
		p("- ", mdText(lab(l, "opening.condition", cond.Status)), " · ", mdText(cond.Statement))
	}
	p("- ", mdText(l.Label("opening.impact")), " · ", mdText(f.Impact))
	for _, c := range f.Claims {
		p("- ", mdText(lab(l, "opening.claim", c.Kind)), " · ", mdText(c.Assertion))
	}

	for _, e := range f.Evidence {
		ref := e.ArtifactID
		if e.Location != nil {
			loc := e.Location
			ref = loc.Path + ":" + strconv.Itoa(loc.StartLine)
			if sectioned {
				ref = sourceRange(loc.Path, loc.StartLine, loc.EndLine)
			}
			ref += " sha256 " + short(e.BlobSHA256)
		} else if x := e.Removed; x != nil {
			ref = "merge base " + sourceRange(x.Path, x.StartLine, x.EndLine)
		} else if e.JSONPointer != nil {
			ref += " " + *e.JSONPointer
		}
		p("- ", mdText(evidenceText(l, f, e)), " · ", mdText(e.Description), " ", mdCode(ref))
	}
	p("- ", mdText(l.Label("opening.recommendation")), " · ", mdText(f.Recommendation.Summary))
	for _, x := range f.Verification {
		p("- ", mdText(l.Label("opening.verification")), " · ", mdText(x))
	}
	for _, x := range f.Limitations {
		p("- ", mdText(l.Label("limitations")), " · ", mdText(l.Code(x)))
	}
	p()
}

// mdAppendix is the executions, artifacts and limitations of both layouts.
func mdAppendix(p func(...string), r Report, v view, l Locale, h string) {
	p(h, mdText(l.Label("executions")))
	p()
	p("| 실행 | 상태 | exit | 정리 | argv | cwd | stdout | stderr |")
	p("|---|---|---|---|---|---|---|---|")
	for _, e := range r.Executions {
		exit := l.Label("none")
		if e.ExitCode != nil {
			exit = strconv.Itoa(*e.ExitCode)
		}
		p("| ", mdCode(e.ID), " | ", mdCode(e.Status), " | ", mdCode(exit), " | ", mdCode(e.Cleanup), " | ", mdCode(strings.Join(e.Argv, " ")), " | ", mdCode(e.Cwd), " | ",
			mdCode(artRef(e.StdoutArtifactID, e.StdoutTruncated)), " | ", mdCode(artRef(e.StderrArtifactID, e.StderrTruncated)), " |")
	}
	p()
	p(h, mdText(l.Label("artifacts")))
	p()
	p("| id | task | role | media | sha256 | bytes | decoder |")
	p("|---|---|---|---|---|---|---|")
	for _, a := range r.Artifacts {
		task, dec := "-", "-"
		if a.TaskKey != nil {
			task = *a.TaskKey
		}
		if a.Decoder != nil {
			dec = *a.Decoder
		}
		p("| ", mdCode(a.ID), " | ", mdCode(task), " | ", mdCode(a.Role), " | ", mdCode(a.MediaType), " | ", mdCode(a.SHA256), " | ", strconv.FormatInt(a.SizeBytes, 10), " | ", mdCode(dec), " |")
	}
	p()
	p(h, mdText(l.Label("limitations")))
	p()
	for _, x := range v.Limitations {
		p("- ", mdText(x))
	}
	p()
}

func artRef(id *string, truncated bool) string {
	if id == nil {
		return "-"
	}
	if truncated {
		return *id + " (truncated)"
	}
	return *id
}

// mdReason is a reason or limitation code in words, with the code itself in a
// code span for an operator. A code with no text is the code span alone.
func mdReason(l Locale, c string) string {
	if t, ok := l.CodeLabel(c); ok {
		return mdText(t) + " " + mdCode(c)
	}
	return mdCode(c)
}

// mdLimitation is a finding's limitation: a code in words with the code in a
// code span, or the stored sentence as it is.
func mdLimitation(l Locale, x string) string {
	if _, ok := l.CodeLabel(x); ok {
		return mdReason(l, x)
	}
	return mdText(x)
}

// limitationHTML is a finding's limitation: a code in words with the code in a
// title, or the stored sentence as it is.
func limitationHTML(l Locale, x string) template.HTML {
	if _, ok := l.CodeLabel(x); ok {
		return reasonHTML(l, x)
	}
	return template.HTML(template.HTMLEscapeString(x))
}

// mdUnits lists a tool row's coverage counters in words, each with its key.
func mdUnits(l Locale, units map[string]int) string {
	keys := sortedKeys(units)
	if len(keys) == 0 {
		return "-"
	}
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, mdText(l.Unit(k)+": "+strconv.Itoa(units[k]))+" "+mdCode(k))
	}
	return strings.Join(parts, "; ")
}

// mdLimits lists a tool row's limitation codes in words.
func mdLimits(l Locale, codes []string) string {
	if len(codes) == 0 {
		return "-"
	}
	parts := make([]string, 0, len(codes))
	for _, c := range codes {
		parts = append(parts, mdReason(l, c))
	}
	return strings.Join(parts, "; ")
}

func sortedKeys(m map[string]int) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sortStrings(keys)
	return keys
}

// reasonHTML is a reason or limitation code in words with the code in a title
// attribute; a code with no text is shown as the code itself.
func reasonHTML(l Locale, c string) template.HTML {
	if t, ok := l.CodeLabel(c); ok {
		return template.HTML(`<span title="` + template.HTMLEscapeString(c) + `">` + template.HTMLEscapeString(t) + `</span>`)
	}
	return template.HTML(`<code>` + template.HTMLEscapeString(c) + `</code>`)
}

// unitsHTML lists a tool row's coverage counters in words, one per line.
func unitsHTML(l Locale, units map[string]int) template.HTML {
	keys := sortedKeys(units)
	if len(keys) == 0 {
		return "-"
	}
	var b strings.Builder
	for i, k := range keys {
		if i > 0 {
			b.WriteString("<br>")
		}
		b.WriteString(`<span title="` + template.HTMLEscapeString(k) + `">` + template.HTMLEscapeString(l.Unit(k)+": "+strconv.Itoa(units[k])) + `</span>`)
	}
	return template.HTML(b.String())
}

// limitsHTML lists a tool row's limitation codes in words, one per line.
func limitsHTML(l Locale, codes []string) template.HTML {
	if len(codes) == 0 {
		return "-"
	}
	var b strings.Builder
	for i, c := range codes {
		if i > 0 {
			b.WriteString("<br>")
		}
		b.WriteString(string(reasonHTML(l, c)))
	}
	return template.HTML(b.String())
}

// reasonCellHTML is a task's optional reason code for a table cell.
func reasonCellHTML(l Locale, p *string, def string) template.HTML {
	if p == nil {
		return template.HTML(template.HTMLEscapeString(def))
	}
	return reasonHTML(l, *p)
}

func sortStrings(s []string) {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j] < s[j-1]; j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
}

func oneLine(s string) string { return plainText(s, false) }

// mdText escapes plain text for Markdown, including table pipes.
func mdText(s string) string { return plainText(s, true) }

// Copy whole spans and allocate only when the text actually changes.
// CRLF becomes one space. Invalid UTF-8 follows range's replacement rule.
func plainText(s string, markdown bool) string {
	var b strings.Builder
	start := 0
	for i := 0; i < len(s); {
		c := s[i]
		n := 1
		var replace string
		switch {
		case c < 0x20 || c == 0x7f:
			replace = " "
			if c == '\r' && i+1 < len(s) && s[i+1] == '\n' {
				n = 2
			}
		case c >= utf8.RuneSelf:
			r, size := utf8.DecodeRuneInString(s[i:])
			n = size
			if r == '\u2028' || r == '\u2029' {
				replace = " "
			} else if r == utf8.RuneError && n == 1 {
				replace = "\ufffd"
			}
		case markdown:
			switch c {
			case '&':
				replace = "&amp;"
			case '<':
				replace = "&lt;"
			case '>':
				replace = "&gt;"
			case '\\', '`', '*', '_', '{', '}', '[', ']', '(', ')', '#', '+', '-', '!', '|', '~', ':', '.', '"', '\'', '=', '$', '%', '^':
				replace = "\\"
			}
		}
		if replace != "" {
			if start == 0 {
				b.Grow(len(s))
			}
			b.WriteString(s[start:i])
			b.WriteString(replace)
			if replace == "\\" {
				b.WriteByte(c)
			}
			start = i + n
		}
		i += n
	}
	if start == 0 {
		return s
	}
	b.WriteString(s[start:])
	return b.String()
}

func longestBacktickRun(s string) int {
	longest, run := 0, 0
	for _, r := range s {
		if r == '`' {
			run++
			if run > longest {
				longest = run
			}
		} else {
			run = 0
		}
	}
	return longest
}

// mdCode renders a code span whose fence is longer than any backtick run in s.
// Pipes are escaped for table cells (GFM unescapes them inside code spans).
func mdCode(s string) string {
	return mdCodeSpan(strings.ReplaceAll(oneLine(s), "|", "\\|"))
}

func mdCodeSpan(s string) string {
	fence := strings.Repeat("`", longestBacktickRun(s)+1)
	if s == "" {
		return fence + " " + fence
	}
	pad := ""
	if strings.HasPrefix(s, "`") || strings.HasSuffix(s, "`") || strings.HasPrefix(s, " ") {
		pad = " "
	}
	return fence + pad + s + pad + fence
}

// --- HTML --------------------------------------------------------------------

// HTMLContentSecurityPolicy permits inline styles, an embedded font, and the
// fixed in-page navigation script identified by its exact contents.
var HTMLContentSecurityPolicy = savedHTMLContentSecurityPolicy + "; frame-ancestors 'none'"

const htmlResourcePolicy = "default-src 'none'; style-src 'unsafe-inline'; img-src 'none'; base-uri 'none'; form-action 'none'"

var savedHTMLContentSecurityPolicy = htmlResourcePolicy + "; font-src data:; script-src 'sha256-" + exportNavigationHash() + "'"

const legacyHTMLContentSecurityPolicy = htmlResourcePolicy + "; frame-ancestors 'none'"

const exportCSS = `body{box-sizing:border-box;margin:0 auto;max-width:76rem;padding:clamp(1rem,4vw,3rem);font-family:system-ui,sans-serif;line-height:1.65;color:#192b2a;background:#fff;overflow-wrap:anywhere}
h1{margin:0;padding:1.15rem 1.5rem;border-radius:.7rem;background:#153f39;color:#f4fbf8;font-size:clamp(1.35rem,3vw,2rem);letter-spacing:-.03em}
h2{margin-top:2.6rem;border-bottom:2px solid #25483d;padding-bottom:.55rem}h3{margin:1.5rem 0 .5rem}
table{width:100%;border-collapse:collapse;margin:.65rem 0 1.2rem;font-variant-numeric:tabular-nums}td,th{border-bottom:1px solid #d9e3df;padding:.5rem .65rem;text-align:left;vertical-align:top}th{background:#eff4f1;color:#334c43}
body>table:first-of-type th{width:8rem}.banner{border-left:3px solid #178066;padding:.65rem .95rem;background:#eff7f4}
code,pre{font-family:ui-monospace,monospace;white-space:pre-wrap;overflow-wrap:anywhere}pre{background:#172f2d;color:#eff6f1;border-radius:.6rem;padding:.95rem;tab-size:4}
a,summary{color:#116955}summary{cursor:pointer;font-weight:650}.model{color:#3e6357;font-size:.86em}.finding{border:1px solid #ceded6;padding:.4rem 1rem;margin:1rem 0;border-radius:.65rem}
.scroll{overflow-x:auto}nav ol{display:flex;flex-wrap:wrap;gap:.45rem 1.2rem;padding:.6rem 0;list-style:none;font-size:.92rem}
@media print{body{max-width:none;padding:0}h1{color:#172f2d;background:white}h2,h3,summary{break-after:avoid}pre,tr{break-inside:avoid}}
`

// htmlFuncs are the template functions of both HTML layouts.
var htmlFuncs = template.FuncMap{
	"lab": lab, "citedTextNote": citedTextNote,
	"recheckText": recheckText, "recheckQuestions": recheckQuestions, "findingState": findingState, "evidenceText": evidenceText,
	"mergedText": mergedText, "mergedIDs": mergedIDs, "mergedDetails": mergedDetails, "relationText": relationText,
	"inlineCodeParts": inlineCodeParts,
	"itoa":            strconv.Itoa,
	"i64":             func(n int64) string { return strconv.FormatInt(n, 10) },
	"deref": func(p *string, def string) string {
		if p == nil {
			return def
		}
		return *p
	},
	"derefInt": func(p *int, def string) string {
		if p == nil {
			return def
		}
		return strconv.Itoa(*p)
	},
	"join":            strings.Join,
	"short":           short,
	"code":            func(l Locale, c string) string { return l.Code(c) },
	"reasonHTML":      reasonHTML,
	"limitationHTML":  limitationHTML,
	"reasonCell":      reasonCellHTML,
	"unitsHTML":       unitsHTML,
	"limitsHTML":      limitsHTML,
	"cellText":        cellText,
	"plainCells":      plainCellsHTML,
	"plainItems":      plainItemsHTML,
	"executionCells":  executionCells,
	"artifactCells":   artifactCells,
	"pair":            newPartArgs,
	"inspectionPair":  func(l Locale, d secTableDetail) inspectionDetailArgs { return inspectionDetailArgs{L: l, D: d} },
	"tf":              tf,
	"reportIcon":      reportIcon,
	"sectionIcon":     sectionIcon,
	"displayLocation": displayLocation,
	"pathText":        pathTextHTML,
	"groupIcon":       groupIcon,
	"findingCitation": findingCitation,
	"splitGuide":      splitGuide,
}

var htmlTemplate = template.Must(template.New("report").Funcs(htmlFuncs).Parse(htmlTextCells + `<!DOCTYPE html>
<html lang="ko">
<head>
<meta charset="utf-8">
<meta http-equiv="Content-Security-Policy" content="` + legacyHTMLContentSecurityPolicy + `">
<meta name="referrer" content="no-referrer">
<title>{{with .R.Project}}{{.Name}} · {{end}}{{.L.Label "title"}}</title>
<meta name="viewport" content="width=device-width, initial-scale=1">
<style>` + exportCSS + `</style>
</head>
<body>
<h1>{{.L.Label "title"}}</h1>
<table>
{{range .Identity}}<tr><th scope="row">{{.Label}}</th><td>{{.Value}}</td></tr>{{end}}
</table>
<p class="banner" role="status">{{.Banner}}</p>
<details><summary>{{.L.Label "reading.guide"}}</summary><ul>{{range .ReadingGuide.Paras}}<li>{{.}}</li>{{end}}</ul></details>
<h2 id="summary">{{.L.Label "summary"}}</h2>
<table><tr><th>{{.L.Label "raw_to_findings"}}</th><th>수</th></tr>
{{range .Counts}}<tr><td>{{.Label}}</td><td data-count="{{.Name}}">{{.Value}}</td></tr>
{{end}}</table>
{{if .R.Summary.Priorities}}<p>{{.L.Label "overview.remaining"}}</p><ul>{{range .R.Summary.Priorities}}<li><a href="#{{.}}">{{index $.FindingTitle .}}</a></li>{{end}}</ul>{{end}}
<h2 id="ai-review">{{.L.Label "ai_review"}}</h2>
<p>상태: <code data-field="ai_review">{{.R.Coverage.AIReview.Status}}</code> {{with .R.Coverage.AIReview.Reason}}{{reasonHTML $.L .}}{{end}}</p>
{{range .R.ProviderAnswers}}<p>모델 공급자 응답: {{if .Status}}HTTP <code>{{.Status}}</code>{{else}}HTTP 상태 없음{{end}}{{if .Error}} <code>{{.Error}}</code>{{end}} · 이 응답으로 끝난 호출 {{.Ended}}개{{if .NotSent}} · 그 때문에 보내지 않은 호출 {{.NotSent}}개{{end}}</p>
{{end}}<table><tr><th>task</th><th>상태</th><th>결과</th></tr>
{{range .R.Coverage.AIReview.RequiredTasks}}<tr><td><code>{{.Key}}</code></td><td><code>{{deref .TaskStatus "없음"}}</code></td><td><code>{{.Result}}</code>{{with .Reason}} {{reasonHTML $.L .}}{{end}}</td></tr>
{{end}}</table>
{{if .R.Coverage.AIReview.OptionalTasks}}<p>{{.L.Label "ai_review_optional"}}</p>
<table><tr><th>task</th><th>상태</th><th>결과</th></tr>
{{range .R.Coverage.AIReview.OptionalTasks}}<tr><td><code>{{.Key}}</code></td><td><code>{{deref .TaskStatus "없음"}}</code></td><td><code>{{.Result}}</code>{{with .Reason}} {{reasonHTML $.L .}}{{end}}</td></tr>
{{end}}</table>{{end}}
{{if .R.Coverage.ReviewCalls}}<ul>{{range .R.Coverage.ReviewCalls}}<li>{{$.CallLabel .}} <code>{{.Role}}</code>{{if .Purpose}} ({{$.L.Label (printf "call.%s" .Purpose)}}){{end}} · <code>{{.Model}}</code>{{if .Effort}} · effort <code>{{.Effort}}</code>{{end}}{{if .OutputCap}} · 출력 상한 <code>{{.OutputCap}}</code> 소진{{end}}{{if .ProviderStatus}} · 공급자 HTTP <code>{{.ProviderStatus}}</code>{{end}}{{if .ProviderError}} · 공급자 오류 <code>{{.ProviderError}}</code>{{end}}{{if .ProviderEarlier}} · 앞선 호출의 공급자 실패로 보내지 않음{{end}} · OpenCode <code>{{.Version}}</code> · <code>{{.Outcome}}</code> · 지침{{if .PackID}} <code>{{.PackID}}@{{.PackVersion}}</code>{{end}} <code>{{.PackDigest}}</code></li>{{end}}</ul>{{end}}
<h2 id="coverage">{{.L.Label "coverage"}}</h2>
<ul>
<li>scope: <code>{{.R.Coverage.ScopeMode}}</code></li>
<li>inventory_files: <span data-count="inventory_files">{{.R.Coverage.InventoryFiles}}</span></li>
<li>tool_processed_files: <span data-count="tool_processed_files">{{.Processed}}</span></li>
<li>llm_exposed_files: {{derefInt .R.Coverage.LLMExposedFiles "미확정"}}</li>
<li>test_status: <code>{{.R.Coverage.TestStatus}}</code></li>
{{range .Notes}}<li>{{.}}</li>{{end}}
</ul>
{{if .R.Coverage.Tools}}<div class="scroll"><table><tr><th>task</th><th>도구</th><th>버전</th><th>exit class</th><th>범위 파일</th><th>처리 파일</th><th>제외</th><th>미목록</th><th>단위 상태</th><th>한계</th></tr>
{{range .R.Coverage.Tools}}<tr><td><code>{{.TaskKey}}</code></td><td><code>{{.Analyzer}}</code></td><td><code>{{deref .ToolVersion "미확정"}}</code></td><td><code>{{.ExitClass}}</code></td><td>{{.FilesInScope}}</td><td>{{derefInt .ProcessedFiles "미확정"}}</td><td>{{.IgnoredFiles}}</td><td>{{.UnlistedFiles}}</td><td>{{unitsHTML $.L .Packages}}</td><td>{{limitsHTML $.L .Limitations}}</td></tr>
{{end}}</table></div>{{end}}
<h2 id="tasks">{{.L.Label "tasks"}}</h2>
<table><tr><th>task</th><th>필수</th><th>상태</th><th>사유</th></tr>
{{range .R.Tasks}}<tr><td><code>{{.Key}}</code></td><td>{{.RequiredForVerdict}}</td><td><code>{{.Status}}</code></td><td>{{reasonCell $.L .Reason "없음"}}</td></tr>
{{end}}</table>
<h2 id="findings">{{.L.Label "findings"}}</h2>
<p>{{.L.Label "code_excerpt_none"}}</p>
{{if not .R.Findings}}<p>{{.L.Label "no_findings"}}</p>{{end}}
{{range .R.Findings}}<section class="finding" id="{{.ID}}" data-finding="{{.ID}}">
<h3>{{index $.FindingTitle .ID}}</h3>
<ul>
<li>{{lab $.L "category" .Category}} · {{tf $.L "actions.severity" (lab $.L "severity" .Severity)}} — {{.SeverityReason}}</li>
<li>{{$.L.Label "col.validation"}} · {{findingState $.L .}}{{with citedTextNote $.L $.R .}} · {{.}}{{end}} · {{$.L.Label "opening.disposition"}} · {{lab $.L "disposition" .Disposition}}</li>{{with recheckText $.L .}}
<li data-recheck>{{.}}</li>{{end}}{{range recheckQuestions .}}
<li data-recheck-question>{{$.L.Label "finding.recheck_questions"}} · {{.}}</li>{{end}}{{with .LeadRefinement}}
<li data-candidate="{{.CandidateID}}" data-task="{{.TaskKey}}" data-lead="{{.Lead}}">{{$.L.Label "finding.lead_refinement"}} · {{.OriginalTitle}}</li>{{end}}{{if .MergedFindings}}
<li data-merged="{{mergedIDs .}}"><details class="report-merged"><summary>{{$.L.Label "finding.merged"}} · {{mergedText $.L .}}</summary><ul>{{range .MergedFindings}}<li data-merged-id="{{.ID}}" data-task="{{.TaskKey}}"><strong>{{.Title}}</strong><ul>{{range mergedDetails $.L .}}<li>{{.}}</li>{{end}}</ul></li>{{end}}</ul></details></li>{{end}}{{if .ChangeRelation}}
<li data-change-relation="{{.ChangeRelation}}"{{with .ChangeRelationFrom}} data-change-relation-from="{{.}}"{{end}}>{{$.L.Label "finding.change_relation"}} · {{relationText $.L .}}</li>{{end}}
{{range .Locations}}<li>{{$.L.Label "col.location"}} · <code>{{.Path}}:{{.StartLine}}-{{.EndLine}}</code></li>{{end}}
{{range .Conditions}}<li data-evidence="{{join .EvidenceIDs ","}}">{{lab $.L "opening.condition" .Status}} · {{.Statement}}</li>{{end}}
{{$f := .}}
<li>{{$.L.Label "opening.impact"}} · {{.Impact}}</li>
{{range .Claims}}<li data-evidence="{{join .EvidenceIDs ","}}">{{lab $.L "opening.claim" .Kind}} · {{.Assertion}}</li>{{end}}
{{range .Evidence}}<li data-evidence="{{.ID}}">{{evidenceText $.L $f .}} · {{.Description}} {{with .Location}}<code>{{.Path}}:{{.StartLine}}</code>{{end}}{{with .Removed}}<code>merge base {{.Path}}:{{.StartLine}}-{{.EndLine}}</code>{{end}} {{with .ArtifactID}}<code>{{.}}</code>{{end}} {{with .JSONPointer}}<code>{{.}}</code>{{end}}</li>{{end}}
{{range .ObservationIDs}}<li><a href="#{{.}}">{{$.L.Label "finding.observations"}}</a></li>{{end}}
<li>{{$.L.Label "opening.recommendation"}} · {{.Recommendation.Summary}}</li>
{{range .Verification}}<li>{{$.L.Label "opening.verification"}} · {{.}}</li>{{end}}
{{range .Limitations}}<li>{{$.L.Label "limitations"}} · {{limitationHTML $.L .}}</li>{{end}}
</ul></section>
{{end}}
<h2 id="observations">{{.L.Label "observations"}}</h2>
{{if not .R.Observations}}<p>{{.L.Label "no_observations"}}</p>{{else}}<div class="scroll"><table><tr><th>id</th><th>task</th><th>rule</th><th>위치</th><th>상태</th><th>근거</th><th>메시지</th></tr>
{{$m := .Message}}{{range .R.Observations}}<tr id="{{.ID}}" data-observation="{{.ID}}"><td><code>{{.ID}}</code></td><td><code>{{.TaskKey}}</code></td><td><code>{{.RuleID}}</code></td><td>{{with .Location}}<code>{{.Path}}:{{.StartLine}}:{{.StartCol}}</code>{{else}}없음{{end}}</td><td><code>{{.LocationState}}</code></td><td><code>{{.EvidenceState}}</code></td><td><code>{{index $m .ID}}</code></td></tr>
{{end}}</table></div>{{end}}
<h2 id="executions">{{.L.Label "executions"}}</h2>
<div class="scroll"><table><tr><th>실행</th><th>상태</th><th>exit</th><th>정리</th><th>argv</th><th>cwd</th><th>stdout</th><th>stderr</th></tr>
{{range .R.Executions}}<tr>{{template "text-cells" (executionCells .)}}</tr>
{{end}}</table></div>
<h2 id="artifacts">{{.L.Label "artifacts"}}</h2>
<div class="scroll"><table><tr><th>id</th><th>task</th><th>role</th><th>media</th><th>sha256</th><th>bytes</th><th>decoder</th></tr>
{{range .R.Artifacts}}<tr>{{template "text-cells" (artifactCells .)}}</tr>
{{end}}</table></div>
<h2 id="limitations">{{.L.Label "limitations"}}</h2>
<ul>{{range .Limitations}}<li>{{.}}</li>{{end}}</ul>
{{with .FindingReferences}}{{if .Table}}<details><summary>{{.Fold}}</summary><div class="scroll"><table><tr>{{range .Table.Head}}<th>{{.}}</th>{{end}}</tr>{{range .Table.Rows}}<tr>{{range .}}<td>{{.Text}}</td>{{end}}</tr>{{end}}</table></div></details>{{end}}{{end}}
<details><summary>{{.L.Label "identity.technical"}}</summary>
<table>
<tr><th>report</th><td><code>{{.R.ID}}</code> rev <span data-field="revision">{{.R.Revision}}</span></td></tr>
<tr><th>digest</th><td><code data-field="digest">{{.DigestShort}}</code></td></tr>
<tr><th>status</th><td><code data-field="status">{{.R.Status}}</code></td></tr>
<tr><th>quality_verdict</th><td><code data-field="quality_verdict">{{.R.QualityVerdict}}</code></td></tr>
<tr><th>run</th><td><code>{{.R.RunID}}</code></td></tr>
<tr><th>attempt</th><td><code>{{.R.Attempt.ID}}</code> #{{i64 .R.Attempt.Number}} epoch {{i64 .R.Attempt.LeaseEpoch}}</td></tr>
<tr><th>snapshot</th><td><code>{{.R.Inputs.SnapshotID}}</code> manifest <code>{{.ManifestShort}}</code></td></tr>
{{with .R.Inputs.CommitSHA}}<tr><th>commit</th><td><code>{{.}}</code></td></tr>{{end}}
<tr><th>profile</th><td><code>{{.R.Inputs.Profile}}</code></td></tr>
<tr><th>created_at</th><td><code>{{.R.CreatedAt}}</code></td></tr>
<tr><th>export</th><td>{{if .R.Export.IncludeCode}}{{.L.Label "export_full"}}{{else}}{{.L.Label "export_codefree"}}{{end}}</td></tr>
</table>
<p>digest sha256: <code>{{.Digest}}</code></p>
</details>
</body>
</html>
`))

// RenderHTML renders a self-contained page with html/template escaping
// and navigation to in-page fragments.
func RenderHTML(r Report, digest string, l Locale) ([]byte, error) {
	return RenderHTMLAt(r, digest, l, DetailFull)
}

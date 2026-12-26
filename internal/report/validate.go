package report

import (
	"bytes"
	"encoding/json"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/obsdoc"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/severity"
	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
	"github.com/jihoon22-lee/CODEYE/internal/worker/sourceexcerpt"
)

var (
	statuses     = map[string]bool{StatusCompleted: true, StatusPartial: true, StatusFailed: true, StatusCancelled: true}
	verdicts     = map[string]bool{VerdictAttention: true, VerdictNoActionable: true, VerdictInconclusive: true}
	categories   = map[string]bool{"correctness": true, "error_handling": true, "concurrency": true, "resource_lifecycle": true, "data_integrity": true, "api_contract": true, "security": true, "maintainability": true, "performance": true, "test_gap": true}
	severities   = map[string]bool{"critical": true, "high": true, "medium": true, "low": true, "info": true}
	validations  = map[string]bool{"unreviewed": true, "supported": true, "reproduced": true, "refuted": true, "inconclusive": true}
	dispositions = map[string]bool{"open": true, "acknowledged": true, "accepted_risk": true, "false_positive": true, "fixed_by_user": true, "suppressed": true}
	aiStatuses   = map[string]bool{AIReviewNotRequested: true, AIReviewNotPerformed: true, AIReviewPartial: true, AIReviewPerformed: true}
)

// ForbiddenClaims are phrases a report must not carry in builder-generated
// text unless the AI review was performed (and even then the builder never
// writes them). Raw tool messages are data and are not scanned.
var ForbiddenClaims = []string{"AI 검토 완료", "검토를 완료", "문제 없음", "문제가 없", "결함 없음", "안전합니다", "안전함", "no issues found", "review completed"}

// ValidateBuilt is build-time validation: everything ValidateStored checks
// and, in addition, that every value the builder derived by a rule of this
// release (the summary, the verdict, the test status, the overview and its
// opening, path classes, the shipped-code markers, metric groups, triage
// counts, the ledger status) equals today's derivation and that text and
// excerpts pass today's policy (secret patterns, execution claims, credential
// file names, excerpt windows, document scopes). Build, Marshal and the tests
// call it. A stored revision is never checked this way: a later release that
// changed one of those rules would make it unreadable (docs/DECISIONS.md A107).
func ValidateBuilt(r Report) error { return validateReport(r, currentRules()) }

// ValidateStored is read-time validation of a stored revision: the shape of
// the document, the closed code lists and version gates of the builder that
// wrote it, references that resolve, ranges, the export-mode rules and the
// counts that count the revision's own lists. It recomputes nothing with a
// rule of this release, so a revision that passed ValidateBuilt when it was
// published opens with every later release (docs/DECISIONS.md A107). Every
// reader of stored reports uses it through Unmarshal.
func ValidateStored(r Report) error { return validateReport(r, nil) }

// relatedNoteBytes bounds the text of a related diagnostic note, as the
// analyzer document bounds it. Reading checks it too, so a later builder that
// lowers it must keep this bound for revisions of earlier builders
// (docs/DECISIONS.md A107).
const relatedNoteBytes = 8192

// validateReport checks r; x are the rules of build-time validation (nil for
// a stored revision).
func validateReport(r Report, x *rules) error {
	r = r.withoutLaterMarkers()
	if r.SchemaVersion != SchemaVersion || r.Demo || !domain.ValidID(r.ID) || !domain.ValidID(r.RunID) || r.Revision < 1 {
		return invalidf("report header is invalid")
	}
	if _, err := time.Parse(time.RFC3339Nano, r.CreatedAt); err != nil {
		return invalidf("created_at is invalid")
	}
	if p := r.Project; p != nil {
		if p.Name == "" {
			return invalidf("empty project name")
		}
		var start time.Time
		for _, stamp := range []string{p.StartedAt, p.FinishedAt} {
			if stamp == "" {
				continue
			}
			at, err := time.Parse(time.RFC3339Nano, stamp)
			if err != nil || at.Before(start) {
				return invalidf("invalid project interval")
			}
			start = at
		}
	}
	if !statuses[r.Status] || !verdicts[r.QualityVerdict] || r.Builder.ID != BuilderID || !hex64.MatchString(r.Builder.InputDigest) {
		return invalidf("status, verdict or builder is invalid")
	}
	if !domain.ValidID(r.Inputs.SnapshotID) || !hex64.MatchString(r.Inputs.ManifestSHA256) || !profiles[r.Inputs.Profile] {
		return invalidf("inputs are invalid")
	}
	if c := r.Inputs.SourceCredential; c != nil && (!builderAtLeast(r.Builder.Version, SourceCredentialSince) || !sourceCredentialKinds[c.Kind] ||
		r.Inputs.SourceKind != string(domain.SourceGit) || domain.ValidateHost(c.Host) != nil || c.Host != strings.ToLower(c.Host)) {
		return invalidf("inputs.source_credential is invalid")
	}
	if r.Tasks == nil || r.Executions == nil || r.Artifacts == nil || r.Observations == nil || r.Findings == nil || r.Limitations == nil || r.Coverage.Notes == nil || r.Coverage.Tools == nil || r.Summary.Priorities == nil {
		return invalidf("arrays must not be null")
	}
	if !aiStatuses[r.Coverage.AIReview.Status] || (r.Coverage.AIReview.Reason == nil) != (r.Coverage.AIReview.Status == AIReviewPerformed || r.Coverage.AIReview.Status == AIReviewNotRequested) {
		return invalidf("ai_review is inconsistent")
	}
	if err := validIncompleteVerify(r); err != nil {
		return err
	}
	// The area counts are checked with the grades (validGrades).
	if summary := r.Summary; x.built() && !reflect.DeepEqual(x.priorityProjection(r, x.summary(r.Findings, r.Observations)), func() Summary { summary.Areas = nil; return summary }()) {
		return invalidf("summary counts differ from findings/observations")
	}
	if err := validPullRequestSection(r, x); err != nil {
		return err
	}
	if err := validRepositorySettings(r); err != nil {
		return err
	}
	if err := validGrades(r, x); err != nil {
		return err
	}
	// From builder AIReviewOptionalSince not_requested is decided from the
	// review task rows, and those rows are then not required work (A181).
	notRequested := reviewNotRequestedRule(r)
	if builderAtLeast(r.Builder.Version, AIReviewOptionalSince) && notRequested != reviewNotRequested(r.Tasks, sentReviewCalls(r) > 0) &&
		(notRequested || r.Coverage.AIReview.Status == AIReviewNotPerformed) {
		return invalidf("ai_review not_requested does not follow the review tasks")
	}
	requiredMissing := false
	taskKeys := map[string]bool{}
	for _, t := range r.Tasks {
		if st := domain.TaskStatus(t.Status); !st.Terminal() {
			return invalidf("task %s is not terminal", t.Key)
		}
		taskKeys[t.Key] = true
		if t.RequiredForVerdict && t.Status != "succeeded" && !stagesTest(r, t.Key) && !(notRequested && strings.HasPrefix(t.Key, "review.")) {
			requiredMissing = true
		}
	}
	if r.Status == StatusCompleted && (requiredMissing || r.Coverage.AIReview.Status != AIReviewPerformed && !notRequested) {
		return invalidf("completed report with incomplete required work or AI review")
	}
	// A clean verdict needs a completed report (the database checks it too).
	if r.QualityVerdict == VerdictNoActionable && r.Status != StatusCompleted {
		return invalidf("clean verdict on a report that is not completed")
	}
	if x.built() && r.QualityVerdict != x.verdict(r) {
		return invalidf("quality verdict does not follow the rules")
	}
	arts := map[string]bool{}
	artifactSizes := map[string]int64{}
	workflowKey := reviewRecordKey(record.SchemaVersionWorkflow)
	readingKey := reviewRecordKey(record.SchemaVersionWorkflowReading)
	citedKey := reviewRecordKey(record.SchemaVersionCitedLines)
	triageKey := reviewRecordKey(record.SchemaVersionTriage)
	leadsKey := reviewRecordKey(record.SchemaVersionLeads)
	for _, a := range r.Artifacts {
		if !domain.ValidID(a.ID) || arts[a.ID] || !hex64.MatchString(a.SHA256) || a.SizeBytes < 0 {
			return invalidf("artifact %s is invalid", a.ID)
		}
		if a.Decoder != nil && *a.Decoder == workflowKey.String() {
			version, err := strconv.Atoi(r.Builder.Version)
			if err != nil || version < WorkflowReviewSince || strconv.Itoa(version) != r.Builder.Version ||
				deref(a.TaskKey) != "review.documents" || a.Role != "other" || a.MediaType != workflowKey.MediaType {
				return invalidf("workflow review artifact %s requires its document task and builder", a.ID)
			}
		}
		if a.Decoder != nil && *a.Decoder == citedKey.String() {
			version, err := strconv.Atoi(r.Builder.Version)
			if err != nil || version < CitedLinesSince || strconv.Itoa(version) != r.Builder.Version ||
				!strings.HasPrefix(deref(a.TaskKey), "review.") || a.Role != "other" || a.MediaType != citedKey.MediaType {
				return invalidf("review artifact %s of schema %s requires a review task and its builder", a.ID, citedKey.SchemaVersion)
			}
		}
		if a.Decoder != nil && *a.Decoder == triageKey.String() {
			version, err := strconv.Atoi(r.Builder.Version)
			if err != nil || version < TriageSince || strconv.Itoa(version) != r.Builder.Version ||
				!isTriageTask(deref(a.TaskKey)) || a.Role != "other" || a.MediaType != triageKey.MediaType {
				return invalidf("triage artifact %s requires a triage slot task and its builder", a.ID)
			}
		}
		if a.Decoder != nil && *a.Decoder == leadsKey.String() {
			task := deref(a.TaskKey)
			stage, _, slice := record.SliceTask(task)
			if !builderAtLeast(r.Builder.Version, LeadsSince) || a.Role != "other" || a.MediaType != leadsKey.MediaType ||
				(!isLeadsTask(task) && task != "review."+record.StageInvestigate && (!slice || stage != record.StageInvestigate)) {
				return invalidf("lead artifact %s requires an investigation or follow-up task and its builder", a.ID)
			}
		}
		if a.Decoder != nil && *a.Decoder == readingKey.String() {
			version, err := strconv.Atoi(r.Builder.Version)
			if err != nil || version < WorkflowReadingSince || strconv.Itoa(version) != r.Builder.Version ||
				deref(a.TaskKey) != "review.investigate" || a.Role != "other" || a.MediaType != readingKey.MediaType {
				return invalidf("workflow reading artifact %s requires its investigation task and builder", a.ID)
			}
		}
		arts[a.ID] = true
		artifactSizes[a.ID] = a.SizeBytes
	}
	execs := map[string]bool{}
	for _, e := range r.Executions {
		if execs[e.ID] || !taskKeys[e.TaskKey] {
			return invalidf("execution %s is invalid", e.ID)
		}
		execs[e.ID] = true
		if e.Cwd != "." && e.Cwd != "[REDACTED]" && domain.ValidateEvidencePath(e.Cwd) != nil {
			return invalidf("execution cwd must be workspace-relative")
		}
		for i, a := range e.Argv {
			if strings.HasPrefix(a, "/") || strings.HasPrefix(a, "\\") || (len(a) > 2 && a[1] == ':' && (a[2] == '\\' || a[2] == '/')) || (i == 0 && strings.ContainsAny(a, "/\\")) {
				return invalidf("execution argv carries an absolute path")
			}
		}
		for _, id := range []*string{e.StdoutArtifactID, e.StderrArtifactID} {
			if id != nil && !arts[*id] {
				return invalidf("execution stream artifact is unknown")
			}
		}
	}
	switch r.Coverage.TestStatus {
	case TestNotRun, TestPassed, TestFailed, TestPartial, "no_tests":
	default:
		return invalidf("test status is invalid")
	}
	if r.readsTests() {
		if r.Status == StatusCompleted && r.Coverage.TestStatus != TestPassed && !r.staged() {
			return invalidf("completed with-tests report without verified test results")
		}
		if x.built() && slices.ContainsFunc(r.Tasks, func(t Task) bool { return testTaskKey(t.Key) }) &&
			r.Coverage.TestStatus != x.testStatus(r.Tasks, testExecutions(r.Executions)) {
			return invalidf("test status differs from accepted task and execution records")
		}
	}
	if err := validateTestCases(r); err != nil {
		return err
	}
	if err := validateGoTestFailureEvidence(r, x); err != nil {
		return err
	}
	if err := validateGoGraphs(r); err != nil {
		return err
	}
	version, _ := strconv.Atoi(r.Builder.Version)
	obs, suppressed, metrics := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, o := range r.Observations {
		if obs[o.ID] || !taskKeys[o.TaskKey] || !arts[o.RawRef.ArtifactID] || (o.RawSeverity != nil && !rawSeverityPattern.MatchString(*o.RawSeverity)) {
			return invalidf("observation %s is invalid", o.ID)
		}
		if r.Export.IncludeCode == (o.RawMessage == nil) {
			return invalidf("observation message presence does not match the export mode")
		}
		if o.Location != nil && (o.Location.SnapshotID != r.Inputs.SnapshotID || domain.ValidateEvidencePath(o.Location.Path) != nil) {
			return invalidf("observation location is invalid")
		}
		if o.EvidenceState == EvidenceVerified && o.Location == nil {
			return invalidf("verified observation without location")
		}
		// A class only on a located observation of a builder that records
		// it, and a code; which class a path gets (and which classes exist)
		// is the rule of the builder that wrote the revision.
		if o.PathClass != "" && (o.Location == nil || version < PathSeveritySince || !codePattern.MatchString(o.PathClass)) {
			return invalidf("observation %s path class differs from its location", o.ID)
		}
		if x.built() {
			wantClass := ""
			if o.Location != nil && version >= PathSeveritySince {
				// Builder 23 recorded the class of the earlier, guessing rule.
				wantClass = x.legacyPathClass(o.Location.Path)
				if version >= ShippedFocusSince {
					wantClass = x.pathClass(o.Location.Path)
				}
			}
			if o.PathClass != wantClass {
				return invalidf("observation %s path class differs from its location", o.ID)
			}
		}
		if len(o.Related) > 64 || len(o.Related) > 0 && (version < AnalysisEvidenceSince || o.Metric != nil || x.built() && !x.carriesRelated(o.Tool)) {
			return invalidf("invalid related diagnostic locations")
		}
		next := o.RawRef.ByteStart
		for _, related := range o.Related {
			loc := related.Location
			if !obsdoc.ValidRelatedKind(related.Kind) || (loc != nil) != (related.LocationState == obsdoc.LocationResolved) ||
				related.RawMessage != nil && (!r.Export.IncludeCode || !obsdoc.SafeText(*related.RawMessage, relatedNoteBytes) || !x.diagnosticText(*related.RawMessage)) {
				return invalidf("invalid related diagnostic note")
			}
			if loc != nil && (loc.SnapshotID != r.Inputs.SnapshotID || domain.ValidateEvidencePath(loc.Path) != nil ||
				loc.StartLine < 1 || loc.EndLine < loc.StartLine || loc.ColumnUnit != "byte" || !hex64.MatchString(loc.BlobSHA256)) {
				return invalidf("invalid related diagnostic location")
			}
			if ex := related.Excerpt; ex != nil && (!r.Export.IncludeCode || loc == nil || !x.excerptPath(loc.Path) || !x.diagnostic(*ex, loc.StartLine)) {
				return invalidf("invalid related diagnostic excerpt")
			}
			if ref := related.RawRef; ref != nil {
				if ref.ArtifactID != o.RawRef.ArtifactID || ref.SHA256 != o.RawRef.SHA256 || ref.StreamIndex != o.RawRef.StreamIndex ||
					ref.ByteStart < next || ref.ByteEnd <= ref.ByteStart || ref.ByteEnd > o.RawRef.ByteEnd || ref.ByteEnd > artifactSizes[ref.ArtifactID] || ref.JSONPointer != "" {
					return invalidf("invalid related diagnostic raw reference")
				}
				next = ref.ByteEnd
			}
		}
		obs[o.ID] = true
		if o.Suppressed {
			suppressed[o.ID] = true
		}
		if m := o.Metric; m != nil {
			if !codePattern.MatchString(m.Name) || !slices.Contains(obsdoc.MetricUnits, m.Unit) || m.Threshold < 0 || m.Value < m.Threshold || o.Suppressed {
				return invalidf("observation %s metric is invalid", o.ID)
			}
			if l := m.Counterpart; l != nil && (m.Name != "duplicated_lines" || l.SnapshotID != r.Inputs.SnapshotID ||
				domain.ValidateEvidencePath(l.Path) != nil || l.StartLine < 1 || l.EndLine < l.StartLine || l.StartCol != 0 ||
				l.EndCol != 0 || l.ColumnUnit != "byte" || !hex64.MatchString(l.BlobSHA256)) {
				return invalidf("observation %s metric counterpart is invalid", o.ID)
			}
			for _, item := range []struct {
				loc     *ObservationLocation
				excerpt *sourceexcerpt.Excerpt
			}{{o.Location, m.Excerpt}, {m.Counterpart, m.CounterpartExcerpt}} {
				if item.excerpt != nil && (!r.Export.IncludeCode || o.EvidenceState != EvidenceVerified || item.loc == nil ||
					!x.excerptPath(item.loc.Path) || !x.diagnostic(*item.excerpt, item.loc.StartLine)) {
					return invalidf("observation %s metric excerpt is invalid", o.ID)
				}
			}
			metrics[o.ID] = true
		}
	}
	for _, tc := range r.Coverage.Tools {
		if err := validateRuleContext(tc.RuleContext, r.Export.IncludeCode); err != nil {
			return err
		}
	}
	findings := map[string]bool{}
	excerptsMissing := false
	for _, f := range r.Findings {
		if err := validateFinding(f, r.Inputs.SnapshotID, obs, arts); err != nil {
			return err
		}
		if err := validateChangeRelation(r, f); err != nil {
			return err
		}
		model := usesModelExcerpts(&r, f.ID)
		for _, e := range f.Evidence {
			if err := validateExcerptOmitted(r, e); err != nil {
				return err
			}
			if e.ExcerptOmitted != "" && model {
				excerptsMissing = true
			}
			if e.Excerpt == nil {
				continue
			}
			if !r.Export.IncludeCode || e.Location == nil || !x.excerptPath(e.Location.Path) ||
				(e.Kind != "code" && e.Kind != "document") ||
				(model && !x.citation(*e.Excerpt, e.Location.StartLine, e.Location.EndLine, e.Kind, r.Builder.Version)) ||
				(!model && !x.diagnostic(*e.Excerpt, e.Location.StartLine)) {
				return invalidf("finding %s excerpt is invalid", f.ID)
			}
		}
		for _, id := range f.ObservationIDs {
			if suppressed[id] {
				return invalidf("finding %s is built from a suppressed observation", f.ID)
			}
			// A structure metric is never defect evidence (docs/ANALYZERS.md).
			if metrics[id] {
				return invalidf("finding %s is built from a metric observation", f.ID)
			}
		}
		if findings[f.ID] {
			return invalidf("duplicate finding %s", f.ID)
		}
		findings[f.ID] = true
	}
	if excerptsMissing && !slices.Contains(r.Limitations, LimReviewExcerptsMissing) {
		return invalidf("a model finding without cited text needs the limitation %s", LimReviewExcerptsMissing)
	}
	for _, p := range r.Summary.Priorities {
		if !findings[p] {
			return invalidf("unknown priority")
		}
	}
	for _, l := range append(append([]string{}, r.Limitations...), r.Coverage.Notes...) {
		if !codePattern.MatchString(l) {
			return invalidf("limitations and notes must be codes")
		}
	}
	if x.built() && r.Coverage.AIReview.Status != AIReviewPerformed {
		for _, s := range []string{r.Inputs.Description} {
			if x.forbiddenClaim(s) {
				return invalidf("forbidden completion claim")
			}
		}
	}
	if err := validateMergedFindings(r, x); err != nil {
		return err
	}
	if err := validDirectReview(r); err != nil {
		return err
	}
	if err := validateAnalysis(r, x); err != nil {
		return err
	}
	return validateSections(r, x)
}

// validateExcerptOmitted checks the reason a finding evidence states for a
// missing excerpt. From builder ExcerptOmittedSince a report with code
// states it for every located code or document evidence without an excerpt,
// so a reader never meets a citation that silently shows nothing. An
// evidence with an excerpt and a code-free export state none.
func validateExcerptOmitted(r Report, e Evidence) error {
	missing := r.Export.IncludeCode && e.Location != nil && (e.Kind == "code" || e.Kind == "document") && e.Excerpt == nil
	switch {
	case e.ExcerptOmitted == "" && missing && builderAtLeast(r.Builder.Version, ExcerptOmittedSince):
		return invalidf("evidence %s has neither an excerpt nor the reason it is missing", e.ID)
	case e.ExcerptOmitted == "":
		return nil
	case !missing:
		return invalidf("evidence %s states a reason for an excerpt it does not miss", e.ID)
	case e.ExcerptOmitted != ReasonExcerptNotStored && e.ExcerptOmitted != ReasonExcerptSecretWithheld && e.ExcerptOmitted != ReasonExcerptReportBudget &&
		(!builderAtLeast(r.Builder.Version, ExcerptScreenSince) || e.ExcerptOmitted != ReasonExcerptCredentialScreen && e.ExcerptOmitted != ReasonExcerptBundleLimit):
		return invalidf("evidence %s has an unknown excerpt reason", e.ID)
	}
	return nil
}

func validateFinding(f Finding, snapshot string, obs, arts map[string]bool) error {
	if f.SchemaVersion != "0.1" || f.ID == "" || len([]rune(f.Title)) < 5 || !categories[f.Category] || !severities[f.Severity] || f.SeverityReason == "" ||
		!validations[f.Validation] || !dispositions[f.Disposition] || f.Impact == "" || f.Recommendation.Summary == "" {
		return invalidf("finding %s fields are invalid", f.ID)
	}
	if !validBasis(f) {
		return invalidf("finding %s fingerprint basis is invalid", f.ID)
	}
	if len(f.Conditions) == 0 || len(f.Locations) == 0 && f.Problem == nil || f.Locations == nil || len(f.Claims) == 0 || len(f.Evidence) == 0 || len(f.Verification) == 0 ||
		f.CounterevidenceIDs == nil || f.ObservationIDs == nil || f.Limitations == nil || f.Recommendation.Tradeoffs == nil {
		return invalidf("finding %s is missing required parts", f.ID)
	}
	ev := map[string]string{}
	hasExecution := false
	for _, e := range f.Evidence {
		if e.ID == "" || ev[e.ID] != "" {
			return invalidf("finding %s evidence id is invalid", f.ID)
		}
		ev[e.ID] = e.Kind
		if (e.Removed != nil) != (e.Kind == EvidenceRemoved) {
			return invalidf("finding %s removed evidence is invalid", f.ID)
		}
		switch e.Kind {
		case EvidenceRemoved:
			if e.Location != nil || e.BlobSHA256 != "" || e.Excerpt != nil || e.ExcerptOmitted != "" ||
				!validRemovedLines(*e.Removed) {
				return invalidf("finding %s removed evidence is invalid", f.ID)
			}
		case "code", "document":
			if e.Location == nil || e.Location.SnapshotID != snapshot || !hex64.MatchString(e.BlobSHA256) || domain.ValidateEvidencePath(e.Location.Path) != nil {
				return invalidf("finding %s code evidence is invalid", f.ID)
			}
		case "tool", "execution":
			if !arts[e.ArtifactID] || e.TaskExecutionID == "" {
				return invalidf("finding %s tool evidence is unbound", f.ID)
			}
			if e.Kind == "execution" {
				if e.ExitStatus == "" {
					return invalidf("execution evidence needs exit_status")
				}
				hasExecution = true
			}
		default:
			return invalidf("finding %s evidence kind is invalid", f.ID)
		}
	}
	if f.Validation == "reproduced" && !hasExecution && !shownEarlier(f) {
		return invalidf("reproduced finding needs execution evidence")
	}
	for _, c := range f.Claims {
		if c.Assertion == "" || (c.Kind != "observed" && c.Kind != "inferred") || len(c.EvidenceIDs) == 0 {
			return invalidf("finding %s claim is invalid", f.ID)
		}
		for _, id := range c.EvidenceIDs {
			if ev[id] == "" {
				return invalidf("finding %s claim evidence is unknown", f.ID)
			}
		}
	}
	for _, c := range f.Conditions {
		if c.Statement == "" || (c.Status != "verified" && c.Status != "assumed") || (c.Status == "verified" && len(c.EvidenceIDs) == 0) {
			return invalidf("finding %s condition is invalid", f.ID)
		}
		for _, id := range c.EvidenceIDs {
			if ev[id] == "" {
				return invalidf("finding %s condition evidence is unknown", f.ID)
			}
		}
	}
	for _, id := range f.CounterevidenceIDs {
		if ev[id] == "" {
			return invalidf("finding %s counterevidence is unknown", f.ID)
		}
	}
	for _, id := range f.ObservationIDs {
		if !obs[id] {
			return invalidf("finding %s observation is unknown", f.ID)
		}
	}
	for _, l := range f.Locations {
		if l.SnapshotID != snapshot || l.StartLine < 1 || l.EndLine < l.StartLine || domain.ValidateEvidencePath(l.Path) != nil {
			return invalidf("finding %s location is invalid", f.ID)
		}
	}
	return nil
}

func containsForbidden(s string) bool {
	lower := strings.ToLower(s)
	for _, p := range ForbiddenClaims {
		if strings.Contains(lower, strings.ToLower(p)) {
			return true
		}
	}
	return false
}

// Marshal returns the canonical JSON of a report that passes build-time
// validation: what the publisher stores.
func Marshal(r Report) ([]byte, error) {
	if err := ValidateBuilt(r); err != nil {
		return nil, err
	}
	return encodeCanonical(r)
}

// MarshalStored returns the canonical JSON of a projection of a stored
// revision (the code-free export) after read-time validation. The code-free
// rules stay part of it: they check today's projection.
func MarshalStored(r Report) ([]byte, error) {
	if err := ValidateStored(r); err != nil {
		return nil, err
	}
	return encodeCanonical(r)
}

func encodeCanonical(r Report) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(r); err != nil {
		return nil, err
	}
	return domain.CanonicalJSONInPlace(bytes.TrimSpace(buf.Bytes()))
}

// Unmarshal strictly decodes stored report bytes and validates them as a
// stored revision (ValidateStored). The caller compares the bytes with their
// recorded digest.
func Unmarshal(b []byte) (Report, error) {
	r, err := Decode(b)
	if err != nil {
		return Report{}, err
	}
	return r, ValidateStored(r)
}

// ErrNotDocument distinguishes a decode failure from a document that
// decodes but fails the stored revision checks.
var ErrNotDocument = invalidf("stored report is not a report document")

// Decode strictly decodes stored report bytes (one JSON document of the
// report's fields, nothing unknown) without validating them. Readers use
// Unmarshal; codeye report verify uses Decode to tell an undecodable body
// from an invalid one.
func Decode(b []byte) (Report, error) {
	var r Report
	if err := decodeDocument(b, &r); err != nil {
		return Report{}, ErrNotDocument
	}
	return r.withoutLaterMarkers(), nil
}

// withoutLaterMarkers returns r with the limitation codes a later builder
// gave a meaning taken out of the findings of a revision older than that
// builder (hypothesis_not_shipped before builder 25, candidate_not_shipped
// before builder 24). An older builder wrote model sentences into the same
// list without stripping them, so the string in such a revision is model
// text: it is neither a marker the validation checks nor one the summary,
// the lists and the renderers act on. The findings of r are not changed.
func (r Report) withoutLaterMarkers() Report {
	drop := map[string]bool{}
	if !builderAtLeast(r.Builder.Version, HypothesisNotShippedSince) {
		drop[record.LimHypothesisNotShipped] = true
	}
	if !builderAtLeast(r.Builder.Version, ShippedFocusSince) {
		drop[record.LimCandidateNotShipped] = true
	}
	if _, err := strconv.Atoi(r.Builder.Version); err != nil {
		return r
	}
	var findings []Finding
	for i, f := range r.Findings {
		if !slices.ContainsFunc(f.Limitations, func(s string) bool { return drop[s] }) {
			continue
		}
		if findings == nil {
			findings = slices.Clone(r.Findings)
		}
		findings[i].Limitations = slices.DeleteFunc(slices.Clone(f.Limitations), func(s string) bool { return drop[s] })
	}
	if findings != nil {
		r.Findings = findings
	}
	return r
}

// Digest is the sha256 of the canonical JSON; it is printed in every format.
func Digest(canonical []byte) string { return domain.Digest(canonical) }

// validateRuleContext checks a tool row's rule context (docs/ANALYZERS.md#규칙-문맥과-소스-안-억제).
// The configuration paths and digest exist only in the full export.
func validateRuleContext(c *RuleContext, includeCode bool) error {
	if c == nil {
		return nil
	}
	switch {
	case !rulePackPattern.MatchString(c.RulePack) || c.RulePackVersion == "" || len(c.RulePackVersion) > 32 || c.Selection == nil:
		return invalidf("rule context pack is invalid")
	case c.Config != ConfigNotRead && c.Config != ConfigRecorded && c.Config != ConfigUnrecorded:
		return invalidf("rule context config state is invalid")
	case (c.Config == ConfigNotRead) == (c.RepositoryConfig == "honored"):
		return invalidf("rule context config state does not follow repository_config")
	case c.Config != ConfigRecorded && (c.ConfigPaths != nil || c.ConfigDigest != ""):
		return invalidf("rule context records configuration it did not read")
	case !includeCode && (c.ConfigPaths != nil || c.ConfigDigest != ""):
		return invalidf("code-free export carries configuration paths or digest")
	case includeCode && c.Config == ConfigRecorded && !hex64.MatchString(c.ConfigDigest):
		// Paths are absent when the tool read no file (the JSON form omits
		// an empty list, so a stored revision reads back the same).
		return invalidf("recorded rule context without digest")
	case len(c.UnreportedSuppressionRules) > 0 && c.SourceSuppressions != "reported":
		return invalidf("rule context lists unreported suppression rules without reported suppressions")
	}
	for i, id := range c.UnreportedSuppressionRules {
		if id == "" || len(id) > 128 || strings.ContainsAny(id, " \n\t") || (i > 0 && c.UnreportedSuppressionRules[i-1] >= id) {
			return invalidf("rule context unreported suppression rules must be sorted unique rule IDs")
		}
	}
	return nil
}

// Project returns the export projection. includeCode=true is the stored
// report. includeCode=false removes every raw tool message and replaces all
// free text of findings and every model statement of the sections that is
// not a fixed builder template, so neither code nor tool/model text reaches
// the code-free export.
//
// The projection depends on the stored bytes and on one rule of today: a
// requirement constraint that today's secret patterns flag is withheld
// (keepConstraint). That is an output-time policy and only ever withholds a
// constraint the stored revision holds; it never adds or changes one
// (docs/DECISIONS.md A107).
func Project(r Report, includeCode bool) Report { return project(r, includeCode, record.Sensitive) }

// project is Project with the secret patterns the projection withholds by.
func project(r Report, includeCode bool, sensitive func([]byte) bool) Report {
	if includeCode {
		return r
	}
	out := r
	out.Export = Export{IncludeCode: false}
	out.Executions = slices.Clone(r.Executions)
	for i := range out.Executions {
		if cases := out.Executions[i].TestCases; cases != nil {
			copy := *cases
			copy.Cases = nil
			out.Executions[i].TestCases = &copy
		}
		rows := slices.Clone(out.Executions[i].GoTestFailures)
		for j := range rows {
			rows[j].Name = ""
		}
		out.Executions[i].GoTestFailures = rows
	}
	// The configuration digest and paths of a rule context are removed like
	// fingerprint_basis: a digest over configuration bytes would confirm
	// guessed content. The rows are copied; r is not changed.
	out.Coverage.Tools = make([]ToolCoverage, len(r.Coverage.Tools))
	for i, tc := range r.Coverage.Tools {
		if tc.RuleContext != nil {
			c := *tc.RuleContext
			c.Selection = append([]string{}, c.Selection...)
			c.UnreportedSuppressionRules = slices.Clone(c.UnreportedSuppressionRules)
			c.ConfigPaths, c.ConfigDigest = nil, ""
			tc.RuleContext = &c
		}
		out.Coverage.Tools[i] = tc
	}
	out.Observations = make([]Observation, len(r.Observations))
	rules := map[string]Observation{}
	for i, o := range r.Observations {
		o.RawMessage = nil
		o.Related = slices.Clone(o.Related)
		for j := range o.Related {
			o.Related[j].RawMessage, o.Related[j].Excerpt = nil, nil
		}
		if o.Judgement != nil {
			j := *o.Judgement
			j.Reason = textOmitted
			o.Judgement = &j
		}
		if o.Metric != nil {
			m := *o.Metric
			m.Excerpt, m.CounterpartExcerpt = nil, nil
			o.Metric = &m
		}
		out.Observations[i] = o
		rules[o.ID] = o
	}
	out.Findings = make([]Finding, len(r.Findings))
	for i, f := range r.Findings {
		g := f
		title := f.Category + " 항목"
		if len(f.ObservationIDs) > 0 {
			o := rules[f.ObservationIDs[0]]
			title = o.Tool + " " + o.RuleID + " 진단"
		}
		if len(f.Locations) > 0 {
			title += " (" + f.Locations[0].Path + ":" + itoa(f.Locations[0].StartLine) + ")"
		}
		g.Title = title
		g.SeverityReason = safeText(f.SeverityReason)
		g.Impact = safeText(f.Impact)
		g.Recommendation = Recommendation{Summary: safeText(f.Recommendation.Summary), Tradeoffs: safeTexts(f.Recommendation.Tradeoffs)}
		g.Verification = safeTexts(f.Verification)
		g.Limitations = safeTexts(f.Limitations)
		for j, s := range f.Limitations {
			if s == record.LimCandidateNotShipped || s == record.LimHypothesisNotShipped {
				g.Limitations[j] = s
			}
		}
		g.Conditions = make([]Condition, len(f.Conditions))
		for j, c := range f.Conditions {
			c.Statement = safeText(c.Statement)
			c.EvidenceIDs = append([]string{}, c.EvidenceIDs...)
			g.Conditions[j] = c
		}
		g.Claims = make([]Claim, len(f.Claims))
		for j, c := range f.Claims {
			c.Assertion = textOmitted
			c.EvidenceIDs = append([]string{}, c.EvidenceIDs...)
			g.Claims[j] = c
		}
		g.Evidence = make([]Evidence, len(f.Evidence))
		for j, e := range f.Evidence {
			e.Description = safeText(e.Description)
			e.Excerpt, e.ExcerptOmitted = nil, ""
			if e.Location != nil {
				l := *e.Location
				l.Symbol = ""
				e.Location = &l
			}
			g.Evidence[j] = e
		}
		g.Locations = make([]Location, len(f.Locations))
		for j, l := range f.Locations {
			l.Symbol = "" // symbol names are code identifiers
			g.Locations[j] = l
		}
		// The fingerprint, its basis and the move key are unkeyed digests
		// over code-derived inputs (tool message, symbols, context hash): a
		// reader of the export could confirm guessed code against them. The
		// code-free export therefore carries no identity; comparison and
		// dispositions read it through the project-ACL API.
		g.Fingerprint, g.FingerprintBasis, g.DispositionVersion = "", nil, nil
		if f.MergedFindings != nil {
			g.MergedFindings = make([]MergedFinding, len(f.MergedFindings))
			for j, m := range f.MergedFindings {
				m.Title, m.Condition, m.Impact = textOmitted, safeText(m.Condition), safeText(m.Impact)
				m.Evidence, m.CounterevidenceIDs = slices.Clone(m.Evidence), slices.Clone(m.CounterevidenceIDs)
				for k, e := range m.Evidence {
					if e.Location != nil {
						l := *e.Location
						l.Symbol = ""
						m.Evidence[k].Location = &l
					}
				}
				m.Fingerprint, m.FingerprintBasis = "", nil
				g.MergedFindings[j] = m
			}
		}
		if x := f.Recheck; x != nil {
			// The recheck's questions are model text.
			copy := *x
			copy.Questions = nil
			copy.RefutingEvidenceIDs, copy.Sessions = slices.Clone(x.RefutingEvidenceIDs), slices.Clone(x.Sessions)
			g.Recheck = &copy
		}
		if x := f.LeadRefinement; x != nil {
			// The original title is model text like the title.
			copy := *x
			copy.OriginalTitle = textOmitted
			g.LeadRefinement = &copy
		}
		if f.Problem != nil {
			g.Problem = projectProblem(*f.Problem)
			if len(f.Locations) == 0 {
				g.Title = f.Category + " 항목 (" + f.Problem.ID + ")"
			}
		}
		out.Findings[i] = g
	}
	out.Analysis = projectAnalysis(r.Analysis)
	projectSections(&out, r, sensitive)
	return out
}

var safeTemplates = map[string]bool{
	textSeverityReason: true, textSeverityUnmapped: true, textCondition: true, textImpact: true, textRecommendation: true,
	textVerification: true, textLimitManual: true, textLimitStaticOnly: true, textEvidenceTool: true, textEvidenceCode: true, textOmitted: true,
	textToolSeverityReason: true, textToolCondition: true, textToolVerification: true, textToolEvidence: true,
	textRejectImpact: true, textRejectAction: true, textRejectVerification: true,
	textFormatImpact: true, textFormatAction: true, textFormatVerification: true, textFormatScope: true,
}

func init() {
	// The default-severity reasons are fixed sentences of the tables. Earlier
	// builders wrote these and the finding templates in the plain style; their
	// revisions keep them in a code-free export too.
	for _, s := range append(append(severity.Reasons(), severity.EarlierReasons()...), severity.LegacyReasons()...) {
		safeTemplates[s] = true
	}
	for _, s := range append(legacyTemplates, earlierTemplates...) {
		safeTemplates[s] = true
	}
}

func safeText(s string) string {
	if safeTemplates[s] {
		return s
	}
	return textOmitted
}

func safeTexts(in []string) []string {
	out := make([]string, len(in))
	for i, s := range in {
		out[i] = safeText(s)
	}
	return out
}

var sourceCredentialKinds = map[string]bool{"personal": true, "platform": true, "none": true, "unknown": true}

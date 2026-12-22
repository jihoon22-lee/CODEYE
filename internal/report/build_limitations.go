package report

import (
	"sort"
)

// Limitation and note codes. Renderers translate known codes; JSON keeps codes.
const (
	LimAIReviewNotPerformed    = "ai_review_not_performed"
	LimAIReviewPartial         = "ai_review_partial"
	LimResultManifestMissing   = "result_manifest_unavailable"
	LimResultManifestRejected  = "result_manifest_rejected"
	LimRequiredTaskIncomplete  = "required_task_not_succeeded"
	LimCleanupUncertain        = "cleanup_uncertain"
	LimArtifactRejected        = "artifact_rejected"
	LimArtifactMissing         = "analysis_artifact_missing"
	LimUnrecognizedArtifact    = "unrecognized_artifact"
	LimNoCodeExcerpts          = "controller_holds_no_snapshot_bytes"
	LimTaskNotInManifest       = "task_not_in_result_manifest"
	LimTaskStatusMismatch      = "artifact_status_differs_from_accepted_task"
	LimRunCancelled            = "run_cancelled"
	LimRunFailed               = "run_failed"
	LimTestsNotPerformed       = "required_tests_not_performed"
	LimTestExecutionUnverified = "test_execution_unverified"
	// LimStaticAnalysisGap (":<ecosystem>"): source of a language ecosystem
	// was in scope and the worker had no analyzer for it (a pack-gap task,
	// docs/ANALYZERS.md#범위에-없는-생태계와-팩-공백). The report is partial; the gap is not a required task.
	LimStaticAnalysisGap = "static_analysis_gap"
	// LimStaticAnalysisNotPlanned: the run planned no analyzer task besides
	// the secrets task (no supported language source in scope). The report is
	// partial.
	LimStaticAnalysisNotPlanned = "static_analysis_not_planned"
	NoteInventoryAllLanguages   = "inventory_counts_all_included_files"
	NoteToolFilesUnknown        = "tool_processed_files_unknown"
	NoteNoTestsPlanned          = "tests_not_planned"
	NoteToolZeroIsNotClean      = "tool_reported_zero_is_not_clean"
)

// LimReviewExcerptsMissing: a model finding cites code or document lines the
// report holds no text for (Evidence.ExcerptOmitted says why).
const LimReviewExcerptsMissing = "review_evidence_excerpt_missing"

// LimReviewRecordsNotRead: the run was made by the model review of an earlier
// release (its tasks were already running when the controller was upgraded).
// This builder reads the records of the analysis stages only, so the report
// holds the tools' results and none of that review's.
const LimReviewRecordsNotRead = "review_records_not_read"

// LimSourceExcerptsUnreadable (":<reason>", a sourceexcerpt.Refused code):
// the attempt's excerpt bundle was refused, so the report holds no excerpt;
// edition_unknown means a worker newer than this controller (upgrade the
// controller first, docs/OPERATIONS.md).
const LimSourceExcerptsUnreadable = "source_excerpts_unreadable"

type stringSet struct {
	m map[string]bool
}

func newSet() *stringSet               { return &stringSet{m: map[string]bool{}} }
func (s *stringSet) add(v string)      { s.m[v] = true }
func (s *stringSet) has(v string) bool { return s.m[v] }
func (s *stringSet) list() []string {
	out := make([]string, 0, len(s.m))
	for k := range s.m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

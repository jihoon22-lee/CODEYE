package domain

// Phase is a unit of analysis visible to readers. A Stage is the durable
// record that explains part of a phase. Stage IDs are also evidence keys
// in published reports, so their spelling and ordering stay stable.
type Phase string

const (
	PhaseUnderstanding Phase = "understanding"
	PhasePreparation   Phase = "preparation"
	PhaseStructure     Phase = "structure"
	PhaseAnalysis      Phase = "analysis"
	PhaseQA            Phase = "qa"
	PhaseReport        Phase = "report"
)

// AnalysisPhases is in reading order. A task may return to analysis after
// QA. The original test record stays intact, even if an older worker mixed
// existing tests and additional trials in a single result.
var AnalysisPhases = []struct {
	Key    Phase
	Stages []Stage
}{
	{PhaseUnderstanding, []Stage{StageEnvironment, StageDocuments}},
	{PhasePreparation, []Stage{StageBuild, StageStaticAnalysis}},
	{PhaseStructure, []Stage{StageStructure}},
	{PhaseAnalysis, []Stage{StageChecklist, StageCodeReview, StageConformance, StageRecheck}},
	{PhaseQA, []Stage{StageTest, StageApp, StageLoad}},
	{PhaseReport, []Stage{StageSummary}},
}

// InitialJudgmentTask shares the recheck stage with its post-QA decision.
const InitialJudgmentTask = "stage.judgment"

// InitialJudgmentResult keeps the evidence of an interrupted review without
// crediting it with a final decision. Other outcomes already say what is missing.
func InitialJudgmentResult(status string) string {
	if status == "done" {
		return "partial"
	}
	return status
}

// PhaseResult summarizes the work recorded, independently of how tasks
// ended. No result is available while any record is missing. Explicitly
// inapplicable work is outside the denominator.
func PhaseResult(results []string) string {
	done, missed := false, false
	for _, result := range results {
		switch result {
		case "done":
			done = true
		case "partial":
			done, missed = true, true
		case "not_done":
			missed = true
		case "not_applicable":
		default:
			return ""
		}
	}
	switch {
	case done && missed:
		return "partial"
	case done:
		return "done"
	case missed:
		return "not_done"
	case len(results) > 0:
		return "not_applicable"
	default:
		return ""
	}
}

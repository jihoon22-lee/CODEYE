package domain

const (
	PeerWorkflow     = "peer-review/1"
	AssessmentFormat = "assessment/1"
)

// AnalysisRevision is immutable from enqueue through retries. A missing
// revision means a job created under the original stages protocol.
type AnalysisRevision struct {
	WorkflowVersion string `json:"workflow_version"`
	ReportVersion   string `json:"report_version"`
	GuideSHA256     string `json:"guide_sha256"`
}

func NewAnalysisRevision(guide string) AnalysisRevision {
	return AnalysisRevision{PeerWorkflow, AssessmentFormat, guide}
}

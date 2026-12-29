package nodeproto

import "github.com/jihoon22-lee/CODEYE/internal/domain"

// AgentCapability names the exact protocol and guide a worker can run.
// The worker also compares the full revision before reading the project.
func AgentCapability(r domain.AnalysisRevision) string {
	sum := domain.Digest([]byte(r.WorkflowVersion + "\n" + r.ReportVersion + "\n" + r.GuideSHA256))
	return AnalysisCapability("peer-" + sum[:56])
}

const (
	EventAgentWork = "agent_work"
	AcquireWork    = "acquire"
	FinishWork     = "finish"
	WorkQueued     = "queued"
	WorkRunning    = "running"
	WorkSucceeded  = "succeeded"
	WorkFailed     = "failed"
	WorkCancelled  = "cancelled"
	WorkRecovery   = "recovery_required"
)

// A work key identifies one logical job. ID distinguishes a retry of the
// same exchange from a second executor trying to take the same work.
// Only digests cross this boundary, never prompts, paths or credentials.
type AgentWork struct {
	ID           string   `json:"id"`
	Key          string   `json:"key"`
	Role         string   `json:"role"`
	ScopeSHA256  string   `json:"scope_sha256"`
	InputSHA256  string   `json:"input_sha256"`
	Predecessors []string `json:"predecessors"`
	Resource     string   `json:"resource"`
	// Empty for a tool running without a live model session.
	ConnectionSHA256 string `json:"connection_sha256,omitempty"`
}

type AgentWorkPayload struct {
	AgentWork
	TaskID       string `json:"task_id"`
	Operation    string `json:"operation"`
	Outcome      string `json:"outcome,omitempty"`
	ResultSHA256 string `json:"result_sha256,omitempty"`
}

type WorkReceipt struct {
	ID     string `json:"id"`
	Epoch  int64  `json:"epoch"`
	State  string `json:"state"`
	Reason string `json:"reason,omitempty"`
}

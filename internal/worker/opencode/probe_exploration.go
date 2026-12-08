package opencode

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"

	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/explore"
)

// Outcomes of the live probe's tool round trip (ExplorationProbe.Status).
const (
	// ProbeExplorationVerified: the model called at least one platform tool,
	// the platform's server received the call (and answered it, with lines
	// or with a refusal), and the model then gave the right answer.
	ProbeExplorationVerified = "verified"
	// ProbeExplorationNoToolCall: the call ended normally but no platform
	// tool call reached the server, so direct reading would run as a plain
	// call.
	ProbeExplorationNoToolCall = "no_tool_call"
	// ProbeExplorationNotChecked: the round trip did not finish (the
	// caller's time limit cut it off, or its scratch directory could not be
	// made); nothing is known about the model's tool calls.
	ProbeExplorationNotChecked = "not_checked"
	// ProbeExplorationFailed: the call failed; Reason says why (a server that
	// refuses tools, a tool call written as text, a tool outside the
	// platform's, a provider failure).
	ProbeExplorationFailed = "failed"
	// ProbeExplorationUnsupported: the configuration cannot explore at all
	// (Rule names the setting).
	ProbeExplorationUnsupported = "unsupported"
)

// ExplorationProbe is the outcome of the tool round trip a probe makes for
// a model of an OpenCode configuration file whose direct reading is on. It
// is judged from the platform's tool server (the calls it received),
// never from the model's words. It does not change whether the probe's plain
// answer was verified: a model that cannot call tools may still review
// without direct reading.
type ExplorationProbe struct {
	Status    string `json:"status"`
	Reason    string `json:"reason,omitempty"`
	Rule      string `json:"rule,omitempty"`
	ToolCalls int    `json:"tool_calls"`
	Turns     int    `json:"turns,omitempty"`
	// Cleanup is the result of stopping the call's process tree; an
	// uncertain one keeps the scratch directory (the caller's to keep).
	Cleanup executor.Cleanup `json:"-"`
}

// ProbesExploration reports whether the probe makes the tool round trip for
// cfg: a model of an OpenCode configuration file with direct reading on for
// a role. The kinds whose tool calls were verified on both OpenCode
// generations (key files, the evaluation relay) are not probed again, and a
// relay's call is priced. The round trip uses the model-wide model, not a
// role's own model.
func (cfg Config) ProbesExploration() bool {
	return cfg.ConfigFile != "" && cfg.RelayFile == "" && cfg.exploring()
}

// probeSource is the snapshot of the tool round trip: one file of two lines.
type probeSource struct{}

const probePath = "probe/check.txt"

func (probeSource) Files() []explore.File { return []explore.File{{Path: probePath, Size: 24}} }

func (probeSource) Lines(p string) ([]string, string, error) {
	if p != probePath {
		return nil, explore.RefuseNotInSnapshot, nil
	}
	return []string{"a is the first number", "b is the second number"}, "", nil
}

func (probeSource) EvidenceID(p string, start, end int) string {
	sum := sha256.Sum256(fmt.Appendf(nil, "%s:%d-%d", p, start, end))
	return "ev_" + hex.EncodeToString(sum[:])[:24]
}

// ProbeExploration makes one more probe call that must read through the
// platform's tools: the model is asked to read probe/check.txt and return the
// sum of the two integers of the input. The call goes through the same
// executor, profile and tool server as a review call of the investigate role.
// scratch is a private directory the call may use. It returns nil when
// ProbesExploration is false.
func (cfg Config) ProbeExploration(ctx context.Context, runner executor.Runner, scratch string) *ExplorationProbe {
	if !cfg.ProbesExploration() {
		return nil
	}
	reply := cfg.Review(ctx, runner, Request{Scratch: scratch, SnapshotDigest: fmt.Sprintf("%064x", 0), Role: "probe",
		Instructions: "Call codeye_read_source on " + probePath + " for lines 1 to 2 first, then return result.sum as the integer sum of a and b.",
		Input:        json.RawMessage(`{"a":2,"b":3}`), Explore: probeSource{}})
	out := &ExplorationProbe{Reason: reply.Reason, Rule: reply.SettingsRule, Cleanup: reply.Cleanup}
	if reply.Exploration != nil {
		out.ToolCalls, out.Turns = len(reply.Exploration.Calls), reply.Exploration.Turns
	}
	switch {
	case reply.Reason == ReasonSettingsInvalid:
		out.Status = ProbeExplorationUnsupported
	case reply.Reason != "":
		out.Status = ProbeExplorationFailed
	case reply.Exploration == nil || len(reply.Exploration.Calls) == 0:
		out.Status = ProbeExplorationNoToolCall
	default:
		var answer struct{ Sum int }
		if json.Unmarshal(reply.Output, &answer) != nil || answer.Sum != 5 {
			out.Status, out.Reason = ProbeExplorationFailed, probeAnswerInvalid
			break
		}
		out.Status = ProbeExplorationVerified
	}
	return out
}

// probeAnswerInvalid is the reason shown for a round trip whose answer is
// wrong. It belongs to the connection check output, not to a task result.
var probeAnswerInvalid = "model_output_invalid"

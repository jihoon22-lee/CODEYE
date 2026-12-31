package stages

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/guide"
	"github.com/jihoon22-lee/CODEYE/internal/nodeproto"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/pack"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/stages/stagedoc"
)

// Execution stays on the node holding the source. The controller owns
// admission. A completed record, never the running parent, is a dependency.
type agentHistory struct {
	mu   sync.Mutex
	next map[string]int
	last map[string][]string
}

func (h *agentHistory) prepare(stage *guide.Stage, role string) (string, []string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.next == nil {
		h.next = map[string]int{}
		h.last = map[string][]string{}
	}
	h.next[stage.ID]++
	deps := []string{}
	for _, input := range slices.Concat(stage.Receives, stage.Each) {
		name, _, _ := strings.Cut(input, ".")
		deps = append(deps, h.last[name]...)
	}
	if role == "verify" || role == "referee" || role == "editor" {
		deps = append(deps, h.last[stage.ID]...)
	}
	if role == "usage" {
		for _, key := range h.last[stage.ID] {
			if !strings.HasPrefix(key, stage.ID+".usage.") {
				deps = append(deps, key)
			}
		}
	}
	if role == stagedoc.ByEffect || role == stagedoc.ByRemedy {
		for _, key := range h.last[stage.ID] {
			// Both comparisons see exactly the accepted judgments. A parallel
			// reader finishing early must not become the other's predecessor.
			if !strings.HasPrefix(key, stage.ID+"."+stagedoc.ByEffect+".") && !strings.HasPrefix(key, stage.ID+"."+stagedoc.ByRemedy+".") {
				deps = append(deps, key)
			}
		}
	}
	slices.Sort(deps)
	deps = slices.Compact(deps)
	return fmt.Sprintf("%s.%s.%d", stage.ID, role, h.next[stage.ID]), deps
}

func (h *agentHistory) done(stage, key string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.last[stage] = append(h.last[stage], key)
}

func inputHash(values ...any) string {
	hash := sha256.New()
	enc := json.NewEncoder(hash)
	for _, v := range values {
		if err := enc.Encode(v); err != nil {
			return ""
		}
	}
	return hex.EncodeToString(hash.Sum(nil))
}

// The model protocol holds the session while tools are executing, so
// command-capable conversations take both resources in one admission.
func talkResource(t talk) string {
	if !t.commands {
		return "read"
	}
	switch domain.Stage(t.stage.ID) {
	case domain.StageBuild:
		return "build"
	case domain.StageApp:
		return "browser"
	case domain.StageLoad:
		return "load"
	default:
		return "test"
	}
}
func (a *attempt) converse(ctx context.Context, runner executor.Runner, t talk) (talked, error) {
	if a.job.Revision == nil {
		return t.run(ctx, runner), nil
	}
	if a.takeWork == nil {
		return talked{}, domain.ErrConflict
	}
	role := t.stage.ID
	switch {
	case t.role != "" && t.review == nil:
		role = t.role
	case t.review != nil:
		role = "verify"
	case t.stage.ID == "recheck":
		role = "verdict"
	case t.stage.ID == "summary":
		role = "editor"
	}
	key, deps := a.work.prepare(t.stage, role)
	if a.prior != "" && strings.HasPrefix(a.prior, t.stage.ID+".") && !slices.Contains(deps, a.prior) {
		deps = append(deps, a.prior)
		slices.Sort(deps)
	}
	connection := domain.Digest([]byte("default"))
	if m, ok := t.model.(interface{ ConnectionDigest(string) string }); ok {
		connection = m.ConnectionDigest(t.scratch)
	}
	scope := inputHash(a.job.Scope, t.stage.ID, shareIDs(t.share))
	work := nodeproto.AgentWork{Key: key, Role: role, ScopeSHA256: scope, Predecessors: deps, Resource: talkResource(t), ConnectionSHA256: connection,
		InputSHA256: inputHash(a.job.Revision, a.job.Snapshot.Digest, scope, role, t.share, a.before, t.targets, t.observations, t.book.Lists(), t.stage.Text, t.stage.Receives)}
	if work.InputSHA256 == "" || work.ScopeSHA256 == "" {
		return talked{}, domain.ErrInvalid
	}
	waitCtx, cancel := context.WithDeadline(ctx, t.deadline)
	finish, err := a.takeWork(waitCtx, work)
	cancel()
	if err != nil {
		return talked{}, err
	}
	t.role, t.key = role, key
	// The surrounding recovery handler will stop the attempt on an
	// unexpected adapter panic. Keep the grant occupied until cleanup.
	returned := false
	defer func() {
		if !returned {
			_ = finish(nodeproto.WorkRecovery, "")
		}
	}()
	r := t.run(ctx, runner)
	returned = true
	status, digest := nodeproto.WorkSucceeded, inputHash(r.record, t.book.Lists())
	switch {
	case r.uncertain:
		status, digest = nodeproto.WorkRecovery, ""
	case ctx.Err() != nil:
		status, digest = nodeproto.WorkCancelled, ""
	case r.record.Ended != "" || r.broken != nil:
		status = nodeproto.WorkFailed
	}
	if err = finish(status, digest); err != nil {
		if r.undo != nil {
			if failure := r.undo(); failure != nil {
				r.broken = failure
			}
		}
		return r, err
	}
	a.prior = key
	a.work.done(t.stage.ID, key)
	return r, nil
}

func (a *attempt) queueFailure(st *guide.Stage, f facts, r talked, err error) outcome {
	code := ReasonWorkQueue
	if errors.Is(err, context.DeadlineExceeded) {
		code = ReasonTimeUsed
	}
	if r.uncertain {
		a.halted = ReasonStopped
		code = ReasonStopped
	}
	out := a.without(st, f, conditionOf(code), guide.StatusNotDone)
	if r.uncertain {
		out.reason = nodeRecovery
	}
	return out
}

// Standalone tool execution has no live model. It contends for its node
// resource only and does not consume an agent seat.
func (h *Handler) runBase(ctx context.Context, job analysis.Job, t analysis.TaskSpec, runner executor.Runner) analysis.TaskResult {
	resource := t.Stage
	if t.Stage == domain.StageStaticAnalysis && existingSuite(t) {
		resource = domain.StageTest
	}
	if job.Revision == nil || (resource != domain.StageBuild && resource != domain.StageTest) {
		return h.cfg.Base.Run(ctx, job, t, runner)
	}
	if job.TakeWork == nil {
		return pack.Failed(ReasonWorkQueue)
	}
	spec := nodeproto.AgentWork{Key: "tool." + domain.Digest([]byte(t.Key))[:48], Role: "tool", Resource: string(resource),
		InputSHA256: inputHash(job.Snapshot.Digest, job.Revision, job.Scope, t.Key), ScopeSHA256: inputHash(job.Scope, t.Key)}
	finish, err := job.TakeWork(ctx, spec)
	if err != nil {
		return pack.Failed(ReasonWorkQueue)
	}
	r := h.cfg.Base.Run(ctx, job, t, runner)
	status, digest := nodeproto.WorkSucceeded, inputHash(t.Key, r.Status, r.Reason, r.Executions)
	if r.Status != domain.TaskSucceeded {
		status = nodeproto.WorkFailed
	}
	if slices.ContainsFunc(r.Executions, func(e analysis.Execution) bool { return e.Result.RecoveryRequired() }) {
		status, digest = nodeproto.WorkRecovery, ""
	}
	if err := finish(status, digest); err != nil {
		r.Status, r.Reason = domain.TaskFailed, ReasonWorkQueue
	}
	return r
}

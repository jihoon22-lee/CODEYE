// Package stages runs the thirteen stages of the analysis guide
// (internal/guide, docs/EXECUTION.md#분석-단계-실행). Its handler wraps the
// platform's own tasks: each stage's tool tasks run first, then the stage
// itself, one or more conversations with the model that read the project, run
// commands in an isolated space and record what they found one entry at a
// time. The platform decides every status from what was recorded.
package stages

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/guide"
	"github.com/jihoon22-lee/CODEYE/internal/nodeproto"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/obsdoc"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/pack"
	"github.com/jihoon22-lee/CODEYE/internal/worker/deps/depdoc"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/stages/stagedoc"
)

// Capability is what a node that runs the stages advertises.
var Capability = nodeproto.AnalysisCapability(domain.ProfileStages)

// stageWeight is a stage's share of the progress estimate: a conversation
// takes minutes where a tool takes seconds.
const stageWeight = 20

// Limits bound the conversations of an attempt. A zero field takes its
// default.
type Limits struct {
	// Conversation is the time of one conversation, Attempt that of all the
	// stages together with the platform's own tasks.
	Conversation time.Duration
	Attempt      time.Duration
	// Hold is how long a conversation waits, once, for a provider that does
	// not answer.
	Hold time.Duration
	// Batch is how many checklist items or promises one conversation takes,
	// Problems how many problems are argued again.
	Batch    int
	Problems int
	// PromptBytes bounds a conversation's first message.
	PromptBytes int
}

// The defaults of Limits.
const (
	DefaultConversation = 30 * time.Minute
	DefaultAttempt      = 8 * time.Hour
	// DefaultHold is past the time the model client answers a failed
	// provider's calls by itself.
	DefaultHold     = 10*time.Minute + 15*time.Second
	DefaultBatch    = 6
	DefaultProblems = 100
)

// closing is the part of the attempt's time the recheck leaves to the
// summary: a quarter of an hour of eight.
func (l Limits) closing() time.Duration { return l.Attempt / 32 }

func (l Limits) withDefaults() Limits {
	return Limits{Conversation: cmp.Or(l.Conversation, DefaultConversation), Attempt: cmp.Or(l.Attempt, DefaultAttempt), Hold: cmp.Or(l.Hold, DefaultHold),
		Batch: cmp.Or(l.Batch, DefaultBatch), Problems: cmp.Or(l.Problems, DefaultProblems), PromptBytes: cmp.Or(l.PromptBytes, defaultPromptBytes)}
}

// SpaceRequest is what the isolated spaces of one attempt are made of,
// beyond the node's own settings.
type SpaceRequest struct {
	// Workspace is the stages' working copy, Dir an unused directory for
	// what the spaces keep and Temp where a run's temporary files go.
	Workspace, Dir, Temp string
	// Original reports a file the working copy started with.
	Original func(string) bool
	// Secrets are the values the secrets analysis found.
	Secrets []string
	// Protected are the paths no command may touch.
	Protected []string
}

// Config is what the handler is made of.
type Config struct {
	// Base plans and runs the platform's own tasks.
	Base analysis.Handler
	// Analyzers are the static analyzers of Base: their purpose says which
	// look for secrets and which measure the structure.
	Analyzers []pack.Descriptor
	// Guide is the analysis guide (nil: the one this executable carries).
	Guide *guide.Pack
	// Model holds the conversations.
	Model Model
	// Spaces prepares the isolated spaces of an attempt; an error with a
	// space refusal's code says why this node has none. nil: it has none.
	Spaces func(ctx context.Context, r SpaceRequest) (Spaces, error)
	Limits Limits
}

// Handler implements analysis.Handler.
type Handler struct {
	cfg Config

	mu  sync.Mutex
	now *attempt
}

var _ analysis.Handler = (*Handler)(nil)

// New is the handler of cfg.
func New(cfg Config) (*Handler, error) {
	if cfg.Base == nil {
		return nil, errors.New("stages: no base handler")
	}
	if cfg.Guide == nil {
		p, err := guide.Default()
		if err != nil {
			return nil, err
		}
		cfg.Guide = p
	}
	for _, s := range cfg.Guide.Stages {
		if !domain.Stage(s.ID).Valid() {
			return nil, errors.New("stages: the guide names a stage the platform does not have: " + s.ID)
		}
	}
	cfg.Limits = cfg.Limits.withDefaults()
	return &Handler{cfg: cfg}, nil
}

// Unwrap is the analysis whose tools the stages read: through it the node
// finds the secrets analyzer for a pull request's merge base
// (analysis.TreeScannerOf) and the modules the repository settings leave out
// (analysis.ExcludedModulesOf).
func (h *Handler) Unwrap() analysis.Handler { return h.cfg.Base }

// Revision lets the node advertise the precise workflow understood by this handler.
func (h *Handler) Revision() domain.AnalysisRevision {
	return domain.NewAnalysisRevision(h.cfg.Guide.ReviewSHA256)
}

func (h *Handler) Info() analysis.HandlerInfo {
	return analysis.HandlerInfo{Name: domain.ProfileStages, Version: "1", Capability: Capability}
}

// Plan puts the platform's own tasks in the order of the stages, each
// stage's task after its tools. The secrets analysis goes first of all: no
// model reads the project before it.
func (h *Handler) Plan(ctx context.Context, job analysis.Job) ([]analysis.TaskSpec, error) {
	if job.Revision != nil && *job.Revision != h.Revision() {
		return nil, domain.ErrConflict
	}
	base, err := h.cfg.Base.Plan(ctx, job)
	if err != nil {
		return nil, err
	}
	var out []analysis.TaskSpec
	by := map[domain.Stage][]analysis.TaskSpec{}
	for _, t := range base {
		if strings.HasPrefix(t.Key, stagedoc.TaskPrefix) {
			return nil, errors.New("stages: a base task takes a stage's key: " + t.Key)
		}
		t.Stage = h.stageOf(t)
		// Existing suites run after the build, before interpretation.
		// The test record is reserved for additional functional trials.
		if job.Revision != nil && t.Stage == domain.StageTest && strings.HasPrefix(t.Key, "test.") {
			t.Stage = domain.StageStaticAnalysis
		}
		if h.purpose(t.Key) == obsdoc.PurposeSecrets {
			out = append(out, t)
			continue
		}
		by[t.Stage] = append(by[t.Stage], t)
	}
	for _, s := range h.attempt(job).guide.Sequence() {
		id := domain.Stage(s.ID)
		if id == domain.StageTest && job.Revision != nil {
			out = append(out, analysis.TaskSpec{Key: stagedoc.JudgmentTask, Required: true, Title: "근거 판정", Stage: domain.StageRecheck, Weight: stageWeight})
		}
		out = append(out, by[id]...)
		delete(by, id)
		out = append(out, analysis.TaskSpec{Key: stagedoc.TaskPrefix + s.ID, Required: true, Title: s.Title, Stage: id, Weight: stageWeight})
	}
	if len(by) > 0 {
		return nil, errors.New("stages: a base task belongs to no stage")
	}
	return out, nil
}

// stageOf is the stage a base task is shown under: the measurements belong
// to the structure, and the packages are fetched for the build.
func (h *Handler) stageOf(t analysis.TaskSpec) domain.Stage {
	switch {
	case h.purpose(t.Key) == obsdoc.PurposeMetrics:
		return domain.StageStructure
	case strings.HasPrefix(t.Key, depdoc.TaskPrefix):
		return domain.StageBuild
	case t.Stage == "":
		return domain.StageStaticAnalysis
	}
	return t.Stage
}

func (h *Handler) purpose(key string) string {
	i := slices.IndexFunc(h.cfg.Analyzers, func(d pack.Descriptor) bool { return pack.Owns(d.Name, key) })
	if i < 0 {
		return ""
	}
	return h.cfg.Analyzers[i].Purpose
}

// attempt is the state of the job's attempt. A worker runs one attempt after
// another, so only the latest is kept.
func (h *Handler) attempt(job analysis.Job) *attempt {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.now == nil || h.now.job.AttemptID != job.AttemptID || h.now.job.Scratch != job.Scratch {
		h.now = newAttempt(h, job)
	}
	return h.now
}

func (h *Handler) Run(ctx context.Context, job analysis.Job, spec analysis.TaskSpec, runner executor.Runner) analysis.TaskResult {
	a := h.attempt(job)
	id, ok := strings.CutPrefix(spec.Key, stagedoc.TaskPrefix)
	if !ok {
		r := h.runBase(ctx, job, spec, runner)
		a.tools.put(spec, r)
		return r
	}
	if spec.Key == stagedoc.JudgmentTask {
		if job.Revision == nil || spec.Stage != domain.StageRecheck || a.initial != nil {
			return pack.Failed(analysis.ReasonHandlerError)
		}
		id = string(domain.StageRecheck)
	}
	order := slices.IndexFunc(h.cfg.Guide.Stages, func(s guide.Stage) bool { return s.ID == id })
	if order < 0 {
		return pack.Failed(analysis.ReasonHandlerError)
	}
	a.takeWork = job.TakeWork
	return a.stage(ctx, order, spec, runner, job.Conversation)
}

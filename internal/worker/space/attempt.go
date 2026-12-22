package space

import (
	"context"
	"errors"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
)

// Paths inside a space.
const (
	WorkDir = "/work"
	HomeDir = "/home/user"
)

// Config is what the spaces of one attempt are made of.
type Config struct {
	// Self is the codeye executable: its hidden subcommands are the space's
	// init and its load tool.
	Self string
	// Workspace is the attempt's working copy, WorkDir inside.
	Workspace string
	// Dir is a directory of the attempt outside the working copy. It keeps
	// the temporary home (HomeDir inside), the commands' records and their
	// outputs over the stages.
	Dir string
	// Original reports whether a path of the working copy was in the
	// snapshot: such a file is not written by WriteFile.
	Original func(path string) bool

	// Tools are the node's tools a command may need beyond the system's own:
	// executables or tool directories. Each is shown read-only, and below
	// the service account's home only its install directory.
	Tools []string
	// Hidden are paths that stay out of sight even where a shown directory
	// holds them: the service's state, its configuration.
	Hidden []string
	// Registries are the package registries the node's operator set.
	Registries Registries
	// CABundle is the operator's CA file (empty: none).
	CABundle string
	// PostgresDir is the release pack's PostgreSQL (empty: no database).
	PostgresDir string
	// Browser is the operator's Chromium executable (empty: look for one).
	Browser string

	// Secrets are values the secrets analysis found: every output masks them.
	Secrets []string
	// TempParent is where the executor puts the per-run temporary directory.
	TempParent string
	// ProtectedRoots are the source paths no run may touch.
	ProtectedRoots []string
}

// Registries are the operator's package sources, in the form the deps.*
// tasks take them. Offline means only they may be reached.
type Registries struct {
	Offline            bool
	GoProxy            string
	GoSumDB            string
	GoPrivate          string
	GoNoProxy          string
	GoNoSumDB          string
	NpmRegistry        string
	PipIndexURL        string
	MavenRepositoryURL string
}

// Stage is what one space is opened for.
type Stage struct {
	// ID is recorded with every command of the space.
	ID string
	// Packages opens the package gateway.
	Packages bool
	// Timeout bounds the whole space.
	Timeout time.Duration
	// TaskID and AttemptEpoch go into the execution's result.
	TaskID       string
	AttemptEpoch int64
}

// Availability is whether this node can open spaces.
type Availability struct {
	Available bool   `json:"available"`
	Reason    string `json:"reason,omitempty"`
	Detail    string `json:"detail,omitempty"`
}

// ReasonNotServed: this build has no space behind the interface yet.
const ReasonNotServed = "space_not_served"

// Probe opens an empty space and closes it again.
func Probe(ctx context.Context, self string) Availability {
	return Availability{Reason: ReasonNotServed}
}

// Attempt keeps what the stages of one attempt share.
type Attempt struct{ cfg Config }

// NewAttempt prepares cfg.Dir. An attempt that continues in the same
// directory goes on counting where the last one stopped.
func NewAttempt(cfg Config) (*Attempt, error) {
	if cfg.Self == "" || cfg.Workspace == "" || cfg.Dir == "" {
		return nil, errors.New("space: Self, Workspace and Dir are required")
	}
	return &Attempt{cfg: cfg}, nil
}

// OutputDir holds the files Command.Output and Command.Image name.
func (a *Attempt) OutputDir() string { return a.cfg.Dir }

// Commands are the records of every command so far, in number order.
func (a *Attempt) Commands() []Command { return nil }

// Open starts a stage's space through runner: one executor run whose end is
// the end of everything in it. A node that cannot open one gets a Refusal.
func (a *Attempt) Open(ctx context.Context, runner executor.Runner, stage Stage) (*Space, error) {
	return nil, &Refusal{Code: ReasonNotServed}
}

// Space is one stage's open space.
type Space struct{ offers Offers }

func (s *Space) Offers() Offers { return s.offers }

// Close ends the space and every process in it. The result says whether
// the end was confirmed.
func (s *Space) Close() executor.Result { return executor.Result{} }

func (s *Space) Run(ctx context.Context, command, purpose string) (Reply, error) {
	return Reply{}, &Refusal{Code: ReasonNotServed}
}

func (s *Space) Output(ctx context.Context, id string, wait time.Duration) (Reply, error) {
	return Reply{}, &Refusal{Code: ReasonNotServed}
}

func (s *Space) Stop(ctx context.Context, id string) (Reply, error) {
	return Reply{}, &Refusal{Code: ReasonNotServed}
}

func (s *Space) StartApp(ctx context.Context, command, readyURL string) (Reply, error) {
	return Reply{}, &Refusal{Code: ReasonNotServed}
}

func (s *Space) StartDatabase(ctx context.Context) (Reply, error) {
	return Reply{}, &Refusal{Code: ReasonNotServed}
}

func (s *Space) Browser(ctx context.Context, action BrowserAction) (Reply, error) {
	return Reply{}, &Refusal{Code: ReasonNotServed}
}

func (s *Space) Load(ctx context.Context, request LoadRequest) (Reply, error) {
	return Reply{}, &Refusal{Code: ReasonNotServed}
}

func (s *Space) WriteFile(ctx context.Context, path, content string) error {
	return &Refusal{Code: ReasonNotServed}
}

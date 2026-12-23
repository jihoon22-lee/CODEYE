package space

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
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
	// Dir is a directory of the attempt outside the working copy, not used
	// by an attempt before. It keeps the temporary home (HomeDir inside) and
	// the commands' outputs over the stages. Package managers leave read-only
	// directories in the home: source.Remove takes them away.
	Dir string
	// Original reports whether a slash path of the working copy was in the
	// snapshot: such a file is not written by WriteFile.
	Original func(path string) bool

	// Home is the service account's home on the node (empty: the account
	// database's). A worker's own HOME is a scratch directory.
	Home string
	// Tools are the node's tools a command may need beyond the system's own:
	// executables or tool directories (FindTools). Each is shown read-only,
	// and below the service account's home only its install directory.
	Tools []string
	// Hidden are paths that stay out of sight: the service's state and its
	// configuration, other projects. A tool's directory that holds one is
	// not shown; of that tool only its own file is.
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
	// KeepDatabase: what the space's PostgreSQL holds is there again in the
	// next space, when that keeps it too. A space that does not starts with
	// an empty one and drops what was kept. Spaces that keep it are open one
	// at a time.
	KeepDatabase bool
	// Timeout bounds the whole space (zero: DefaultTimeout).
	Timeout time.Duration
	// TaskID and AttemptEpoch go into the execution's result.
	TaskID       string
	AttemptEpoch int64
}

// DefaultTimeout bounds a space whose stage names no limit.
const DefaultTimeout = 6 * time.Hour

// Availability is whether this node can open spaces.
type Availability struct {
	Available bool `json:"available"`
	// Reason is one of the Reason codes, Detail the step that failed.
	Reason string `json:"reason,omitempty"`
	Detail string `json:"detail,omitempty"`
}

// Why a node cannot open a space.
const (
	ReasonUnsupportedOS   = "space_unsupported_os"
	ReasonNamespaceDenied = "space_namespace_denied"
	ReasonMountDenied     = "space_mount_denied"
	ReasonProcDenied      = "space_proc_denied"
	ReasonInitFailed      = "space_init_failed"
)

// Codes of requests a space refuses.
const (
	RefuseEnded      = "space_ended"
	RefuseCommand    = "invalid_command"
	RefuseNoCommand  = "unknown_command"
	RefuseTooMany    = "too_many_commands"
	RefuseNotStarted = "not_started"
	RefuseAddress    = "not_the_app"
	RefusePath       = "invalid_path"
	RefuseOriginal   = "file_of_the_project"
	RefuseContent    = "content_too_large"
	RefuseNoDatabase = "no_database"
	RefuseNoBrowser  = "no_browser"
	RefuseAction     = "invalid_action"
)

// MaxWriteBytes bounds a file WriteFile makes.
const MaxWriteBytes = 1 << 20

// Attempt keeps what the stages of one attempt share. Its methods may be
// called from several goroutines.
type Attempt struct {
	cfg    Config
	redact *redactor
	// fileLimit bounds the kept output of one command.
	fileLimit int64
	// machineID is the /etc/machine-id of every space: programs tell
	// computers apart by it. It is not the node's.
	machineID string

	mu          sync.Mutex
	commands    []*Command
	connections []Connection
	spaces      int
}

// NewAttempt prepares cfg.Dir.
func NewAttempt(cfg Config) (*Attempt, error) {
	for name, p := range map[string]string{"Self": cfg.Self, "Workspace": cfg.Workspace, "Dir": cfg.Dir} {
		if !filepath.IsAbs(p) {
			return nil, fmt.Errorf("space: %s is not an absolute path", name)
		}
	}
	for _, h := range cfg.Hidden {
		if !filepath.IsAbs(h) {
			return nil, errors.New("space: a hidden path is not absolute")
		}
	}
	a := &Attempt{cfg: cfg, redact: newRedactor(cfg.Secrets), fileLimit: maxOutputFile, machineID: strings.ReplaceAll(domain.NewID(), "-", "")}
	if err := os.MkdirAll(cfg.Dir, 0o700); err != nil {
		return nil, err
	}
	for _, d := range []string{a.homeDir(), a.OutputDir(), a.spacesDir()} {
		if err := os.Mkdir(d, 0o700); err != nil {
			return nil, err
		}
	}
	if cfg.CABundle != "" {
		raw, err := os.ReadFile(cfg.CABundle)
		if err != nil {
			return nil, errors.New("space: the CA bundle is not readable")
		}
		store := trustStore(raw, time.Now())
		if store == nil {
			return nil, errors.New("space: the CA bundle holds no certificate")
		}
		if err := os.WriteFile(a.trustStorePath(), store, 0o600); err != nil {
			return nil, err
		}
	}
	return a, nil
}

func (a *Attempt) homeDir() string        { return filepath.Join(a.cfg.Dir, "home") }
func (a *Attempt) spacesDir() string      { return filepath.Join(a.cfg.Dir, "spaces") }
func (a *Attempt) databaseDir() string    { return filepath.Join(a.cfg.Dir, "database") }
func (a *Attempt) trustStorePath() string { return filepath.Join(a.cfg.Dir, "ca.jks") }

// OutputDir holds the files Command.Output and Command.Image name.
func (a *Attempt) OutputDir() string { return filepath.Join(a.cfg.Dir, "commands") }

// Commands are the records of every command so far, in number order.
func (a *Attempt) Commands() []Command {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := make([]Command, len(a.commands))
	for i, c := range a.commands {
		out[i] = *c
	}
	return out
}

// Connections are the addresses the commands asked the package gateways for,
// with whether each was opened. An open space adds its own when it closes.
func (a *Attempt) Connections() []Connection {
	a.mu.Lock()
	defer a.mu.Unlock()
	return slices.Clone(a.connections)
}

func (a *Attempt) addConnections(more []Connection) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.connections = append(a.connections, more...)
	slices.SortStableFunc(a.connections, func(x, y Connection) int {
		return cmp.Or(x.FirstAt.Compare(y.FirstAt), cmp.Compare(x.Host, y.Host))
	})
}

// record numbers a new command.
func (a *Attempt) record(stage string, kind Kind, purpose, command string) *Command {
	purpose = strings.ToValidUTF8(strings.TrimSpace(purpose), "\uFFFD")
	if len(purpose) > maxPurpose {
		purpose = strings.ToValidUTF8(purpose[:maxPurpose], "") + "..."
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	c := &Command{ID: "C" + strconv.Itoa(len(a.commands)+1), Stage: stage, Kind: kind, Purpose: a.redact.text(purpose),
		Command: a.redact.text(strings.ToValidUTF8(command, "\uFFFD")), State: StateRunning, StartedAt: time.Now().UTC()}
	a.commands = append(a.commands, c)
	return c
}

// maxPurpose bounds the purpose a record keeps.
const maxPurpose = 500

// update changes a record and returns its copy.
func (a *Attempt) update(c *Command, change func(*Command)) Command {
	a.mu.Lock()
	defer a.mu.Unlock()
	if change != nil {
		change(c)
	}
	return *c
}

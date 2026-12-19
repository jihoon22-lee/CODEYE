package analysis

import (
	"encoding/json"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/reposettings"
	"github.com/jihoon22-lee/CODEYE/internal/toolsettings"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
)

// ResultManifestSchemaVersion is the result_manifest artifact version.
const ResultManifestSchemaVersion = "0.1"

// ResultManifest is the canonical JSON the worker uploads with role
// result_manifest. The worker fills server artifact IDs; the report builder consumes it.
// No field may carry a node absolute path or an environment value.
type ResultManifest struct {
	SchemaVersion string            `json:"schema_version"`
	RunID         string            `json:"run_id"`
	AttemptID     string            `json:"attempt_id"`
	LeaseEpoch    int64             `json:"lease_epoch"`
	Snapshot      ManifestSnapshot  `json:"snapshot"`
	Handlers      []ManifestHandler `json:"handlers"`
	Tasks         []ManifestTask    `json:"tasks"`
	CleanupState  string            `json:"cleanup_state"` // confirmed | uncertain
	Limitations   []string          `json:"limitations"`
	// RepositorySettings is what the worker read and applied of the
	// repository's settings file (docs/DECISIONS.md A114). A worker that
	// predates it writes none; the report then says not_recorded.
	RepositorySettings *reposettings.Record `json:"repository_settings,omitempty"`
	// ToolSettings is what the worker read of the repository's analyzer
	// configuration files (docs/DECISIONS.md A143), as data. A worker of a
	// job without the flag writes none; the report then grades every result
	// as if the repository configured nothing.
	ToolSettings *toolsettings.Record `json:"tool_settings,omitempty"`
}

type ManifestSnapshot struct {
	ID             string `json:"id"`
	ManifestDigest string `json:"manifest_digest"`
}

type ManifestHandler struct {
	Name       string `json:"name"`
	Version    string `json:"version"`
	Capability string `json:"capability"`
}

type ManifestTask struct {
	TaskID      string              `json:"task_id"`
	Key         string              `json:"key"`
	Required    bool                `json:"required"`
	Status      domain.TaskStatus   `json:"status"`
	Reason      *string             `json:"reason"`
	Executions  []ManifestExecution `json:"executions"`
	Artifacts   []ManifestArtifact  `json:"artifacts"`
	Limitations []string            `json:"limitations"`

	OmittedModules []string `json:"omitted_modules,omitempty"`

	// BuildCache is the Go build cache a Go analyzer task read and wrote
	// (A105). Absent for every other task, and for every task of a job
	// from a controller that does not send the project (it would refuse
	// the field).
	BuildCache *BuildCache `json:"build_cache,omitempty"`
}

// Build cache scopes and states (BuildCache).
const (
	// BuildCacheAttempt: one cache in the attempt scratch shared by the Go
	// analyzers of the attempt and removed with it.
	BuildCacheAttempt = "attempt"
	// BuildCacheProject: the node's cache of the project, kept between
	// attempts.
	BuildCacheProject = "project"
	BuildCacheCold    = "cold"
	BuildCacheWarm    = "warm"
)

// Why an attempt of a project used a cache of its own (BuildCache.Reason).
const (
	// BuildCacheAreaFull: the node's cache storage area is near its quota.
	BuildCacheAreaFull = "cache_area_full"
	// BuildCacheDiskLow: no quota, and the free space is under the floor.
	BuildCacheDiskLow = "disk_space_low"
	// BuildCacheLockUnavailable: the project cache's shared lock could not
	// be held.
	BuildCacheLockUnavailable = "lock_unavailable"
	// BuildCacheDiscardPending: the project cache is to be emptied while
	// another attempt still uses it.
	BuildCacheDiscardPending = "discard_pending"
	// BuildCacheUnavailable: the project cache could not be prepared.
	BuildCacheUnavailable = "unavailable"
)

var buildCacheReasons = map[string]bool{BuildCacheAreaFull: true, BuildCacheDiskLow: true, BuildCacheLockUnavailable: true, BuildCacheDiscardPending: true, BuildCacheUnavailable: true}

// BuildCache describes the Go build and Staticcheck cache of one attempt.
// It is decided once per attempt, when the first Go analyzer task asks for
// it, so every Go task of the attempt carries the same record whatever
// order the tasks ran in, and an attempt without a Go task leaves the
// project cache alone.
type BuildCache struct {
	// Dir holds go/ (GOCACHE) and staticcheck/ (STATICCHECK_CACHE). A node
	// path: never written to the manifest.
	Dir string `json:"-"`
	// Scope is BuildCacheAttempt or BuildCacheProject.
	Scope string `json:"scope"`
	// State is BuildCacheWarm when, after the entries the previous attempt
	// did not use were removed, the project cache still held at least one
	// entry an earlier attempt of the project on this node left with the
	// same tools; else BuildCacheCold. Whether the tools read an entry is
	// not recorded.
	State string `json:"state"`
	// BytesBefore is the size of the cache contents when the attempt began.
	BytesBefore int64 `json:"bytes_before"`
	// Reason (scope attempt only) is why an attempt that could have used
	// the project cache used its own: one of the BuildCache* reasons.
	Reason string `json:"reason,omitempty"`
	// Discarded (scope project only): a Go task of this attempt failed with
	// the project cache, so it is emptied before its next use.
	Discarded bool `json:"discarded,omitempty"`
}

// Valid reports whether the recorded values are known.
func (c BuildCache) Valid() bool {
	return (c.Scope == BuildCacheAttempt || c.Scope == BuildCacheProject) && (c.State == BuildCacheCold || c.State == BuildCacheWarm) &&
		c.BytesBefore >= 0 && (c.Scope == BuildCacheProject || (c.State == BuildCacheCold && c.BytesBefore == 0)) &&
		(c.Reason == "" || c.Scope == BuildCacheAttempt && buildCacheReasons[c.Reason]) && (!c.Discarded || c.Scope == BuildCacheProject)
}

// BuildCacheSource gives the attempt's shared cache to the Go analyzer
// tasks: the first Get opens it (the worker prepares the project cache
// then), later ones return the same record.
type BuildCacheSource struct {
	once sync.Once
	open func() *BuildCache
	c    *BuildCache
}

// NewBuildCacheSource returns a source that opens the cache with open.
func NewBuildCacheSource(open func() *BuildCache) *BuildCacheSource {
	return &BuildCacheSource{open: open}
}

// Get opens the cache on first use; nil means none (each task then uses
// empty caches in its own scratch).
func (s *BuildCacheSource) Get() *BuildCache {
	s.once.Do(func() { s.c = s.open() })
	return s.c
}

type ManifestExecution struct {
	// Name is Execution.Name, or "unreported" for a run the worker recorded
	// but the handler did not return.
	Name     string           `json:"name"`
	Status   executor.Status  `json:"status"`
	ExitCode *int             `json:"exit_code"`
	Reason   string           `json:"reason,omitempty"`
	Cleanup  executor.Cleanup `json:"cleanup"`
	// CleanupNotes are the executor's codes for an uncertain cleanup
	// (executor.CleanupNoteCodes); absent otherwise and in manifests
	// written before them.
	CleanupNotes     []string        `json:"cleanup_notes,omitempty"`
	Command          ManifestCommand `json:"command"`
	StdoutArtifactID *string         `json:"stdout_artifact_id"`
	StderrArtifactID *string         `json:"stderr_artifact_id"`
	StdoutTruncated  bool            `json:"stdout_truncated"`
	StderrTruncated  bool            `json:"stderr_truncated"`
	StartedAt        string          `json:"started_at"`
	EndedAt          string          `json:"ended_at"`
	// StoppedAtLimit: the task's handler ended this process itself at a
	// limit it applies and accounted for it in the task's outcome
	// (TaskResult.StoppedAtLimit). Only a cancelled or timed-out execution
	// with confirmed cleanup and complete stdout carries it; absent
	// otherwise and in manifests written before it (A195).
	StoppedAtLimit bool `json:"stopped_at_limit,omitempty"`
}

// LimitStopped reports a recorded execution that the worker accepts on a
// succeeded task because the handler named its process in
// TaskResult.StoppedAtLimit: it ended cancelled or timed out, its cleanup
// was confirmed and its stdout is complete.
func LimitStopped(r executor.Result, named []executor.ProcessIdentity) bool {
	if r.Process.PID == 0 || !slices.Contains(named, r.Process) {
		return false
	}
	return (r.Status == executor.StatusCancelled || r.Status == executor.StatusTimedOut) && r.Cleanup == executor.CleanupConfirmed &&
		!r.Stdout.Truncated && !r.Stdout.Incomplete
}

// ManifestCommand is a path-free command record: argv[0] is a base name, Dir
// is workspace-relative ("." = workspace root) or "[REDACTED]".
type ManifestCommand struct {
	Argv    []string `json:"argv"`
	Dir     string   `json:"dir"`
	EnvKeys []string `json:"env_keys"`
}

type ManifestArtifact struct {
	ArtifactID string `json:"artifact_id"`
	Role       string `json:"role"`
	MediaType  string `json:"media_type"`
	SHA256     string `json:"sha256"`
	SizeBytes  int64  `json:"size_bytes"`
}

// RedactedMarker is the executor redaction marker. Handlers pass the
// workspace root as Spec.Redact, so recorded dirs and streams read
// "[REDACTED]/rel".
const RedactedMarker = "[REDACTED]"

// CommandFor converts an executor command record into a path-free manifest
// command: argv[0] becomes its base name, a dir under the redacted workspace
// becomes workspace-relative and any other absolute value becomes RedactedMarker.
func CommandFor(c executor.CommandRecord) ManifestCommand {
	argv := make([]string, len(c.Argv))
	for i, a := range c.Argv {
		switch {
		case i == 0:
			argv[i] = baseName(a)
		case looksAbsolute(a):
			argv[i] = RedactedMarker
		default:
			argv[i] = a
		}
	}
	keys := append([]string{}, c.EnvKeys...)
	return ManifestCommand{Argv: argv, Dir: RelativeDir(c.Dir), EnvKeys: keys}
}

// RelativeDir maps "[REDACTED]" → ".", "[REDACTED]/a/b" → "a/b" and any
// other absolute path → RedactedMarker.
func RelativeDir(dir string) string {
	d := filepath.ToSlash(dir)
	switch {
	case d == RedactedMarker:
		return "."
	case strings.HasPrefix(d, RedactedMarker+"/"):
		rel := path.Clean(strings.TrimPrefix(d, RedactedMarker+"/"))
		if rel == "." || domain.ValidateEvidencePath(rel) == nil {
			return rel
		}
		return RedactedMarker
	case d == "" || looksAbsolute(d) || strings.Contains(d, RedactedMarker):
		return RedactedMarker
	default:
		if domain.ValidateEvidencePath(d) == nil {
			return d
		}
		return RedactedMarker
	}
}

func baseName(p string) string {
	p = strings.ReplaceAll(p, "\\", "/")
	if i := strings.LastIndexByte(p, '/'); i >= 0 {
		p = p[i+1:]
	}
	return p
}

var drivePattern = regexp.MustCompile(`^[A-Za-z]:[\\/]`)

func looksAbsolute(p string) bool {
	return strings.HasPrefix(p, "/") || strings.HasPrefix(p, "\\") || drivePattern.MatchString(p)
}

// FormatTime renders execution timestamps in the manifest (UTC, RFC 3339 nanoseconds).
func FormatTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339Nano)
}

var hex64 = regexp.MustCompile(`^[0-9a-f]{64}$`)

// ModuleOmission identifies a bounded dependency or test plan's summary task.
func ModuleOmission(key string) (ecosystem, reason string) {
	stage, rest, _ := strings.Cut(key, ".")
	eco, suffix, _ := strings.Cut(rest, ".")
	if suffix != "omitted" || (eco != "go" && eco != "python" && eco != "rust" && eco != "javascript") {
		return "", ""
	}
	switch stage {
	case "deps":
		return eco, ReasonDependencyModuleLimit
	case "test":
		return eco, ReasonTestModuleLimit
	}
	return "", ""
}

// Validate enforces the invariants the report builder relies on.
func (m ResultManifest) Validate() error {
	if m.SchemaVersion != ResultManifestSchemaVersion {
		return invalidf("schema_version must be %s", ResultManifestSchemaVersion)
	}
	if m.RunID == "" || m.AttemptID == "" || m.LeaseEpoch <= 0 {
		return invalidf("run_id, attempt_id and lease_epoch are required")
	}
	if m.Snapshot.ID == "" || !hex64.MatchString(m.Snapshot.ManifestDigest) {
		return invalidf("snapshot id and 64-hex manifest_digest are required")
	}
	if m.CleanupState != "confirmed" && m.CleanupState != "uncertain" {
		return invalidf("cleanup_state must be confirmed or uncertain")
	}
	if m.Handlers == nil || m.Tasks == nil || m.Limitations == nil {
		return invalidf("handlers, tasks and limitations must be arrays")
	}
	if m.RepositorySettings != nil && m.RepositorySettings.Validate() != nil {
		return invalidf("repository_settings is invalid")
	}
	if m.ToolSettings != nil && m.ToolSettings.Validate() != nil {
		return invalidf("tool_settings is invalid")
	}
	uncertain := false
	keys := map[string]bool{}
	for _, t := range m.Tasks {
		if !ValidTaskKey(t.Key) || keys[t.Key] || t.TaskID == "" {
			return invalidf("task key %q is invalid or duplicated", t.Key)
		}
		keys[t.Key] = true
		if !t.Status.Valid() || !t.Status.Terminal() {
			return invalidf("task %s status %q is not terminal", t.Key, t.Status)
		}
		if t.Executions == nil || t.Artifacts == nil || t.Limitations == nil {
			return invalidf("task %s arrays must not be null", t.Key)
		}
		_, omittedReason := ModuleOmission(t.Key)
		isOmission := omittedReason != "" && t.Reason != nil && *t.Reason == omittedReason
		if isOmission != (t.OmittedModules != nil) || (omittedReason != "" && t.Status == domain.TaskSucceeded) {
			return invalidf("task %s omission record missing or unexpected", t.Key)
		}
		if isOmission {
			if len(t.OmittedModules) == 0 || t.Required || t.Status != domain.TaskUnsupported || len(t.Executions) != 0 || len(t.Artifacts) != 0 {
				return invalidf("task %s omitted modules but ran", t.Key)
			}
			for i, dir := range t.OmittedModules {
				if (dir != "." && domain.ValidateEvidencePath(dir) != nil) || (i > 0 && t.OmittedModules[i-1] >= dir) {
					return invalidf("task %s omitted module path", t.Key)
				}
			}
		}
		if t.BuildCache != nil && !t.BuildCache.Valid() {
			return invalidf("task %s build cache record is invalid", t.Key)
		}
		for _, e := range t.Executions {
			if e.Name != "unreported" && !ValidTaskKey(e.Name) {
				return invalidf("execution name %q is invalid", e.Name)
			}
			switch e.Cleanup {
			case executor.CleanupConfirmed, executor.CleanupNotStarted:
			case executor.CleanupUncertain:
				uncertain = true
			default:
				return invalidf("execution cleanup %q is invalid", e.Cleanup)
			}
			if len(e.CleanupNotes) > 0 && e.Cleanup != executor.CleanupUncertain {
				return invalidf("execution cleanup notes require uncertain cleanup")
			}
			for i, n := range e.CleanupNotes {
				if !slices.Contains(executor.CleanupNoteCodes(), n) || slices.Contains(e.CleanupNotes[:i], n) {
					return invalidf("execution cleanup note %q is unknown or repeated", n)
				}
			}
			if e.Cleanup == executor.CleanupUncertain && t.Status == domain.TaskSucceeded {
				return invalidf("task %s succeeded with uncertain cleanup", t.Key)
			}
			stopped := e.Status == executor.StatusCancelled || e.Status == executor.StatusTimedOut
			if e.StoppedAtLimit && (!stopped || e.Cleanup != executor.CleanupConfirmed || e.StdoutTruncated) {
				return invalidf("task %s marks an execution stopped at a limit that did not end that way", t.Key)
			}
			if t.Status == domain.TaskSucceeded && ((e.Status != executor.StatusExited && !e.StoppedAtLimit) || e.StdoutTruncated) {
				return invalidf("task %s succeeded with an execution that did not exit or was truncated", t.Key)
			}
			if e.Command.Dir != "." && e.Command.Dir != RedactedMarker && domain.ValidateEvidencePath(e.Command.Dir) != nil {
				return invalidf("execution dir must be workspace-relative")
			}
			for i, a := range e.Command.Argv {
				if looksAbsolute(a) || (i == 0 && strings.ContainsAny(a, "/\\")) {
					return invalidf("execution argv must not carry absolute paths")
				}
			}
			for _, k := range e.Command.EnvKeys {
				if strings.Contains(k, "=") {
					return invalidf("env_keys must be names only")
				}
			}
		}
		for _, a := range t.Artifacts {
			if a.ArtifactID == "" || a.Role == "" || a.MediaType == "" || !hex64.MatchString(a.SHA256) || a.SizeBytes < 0 {
				return invalidf("task %s artifact is incomplete", t.Key)
			}
		}
	}
	if uncertain && m.CleanupState != "uncertain" {
		return invalidf("an uncertain execution requires cleanup_state uncertain")
	}
	return nil
}

// MarshalCanonical returns the canonical JSON of a validated manifest.
func (m ResultManifest) MarshalCanonical() ([]byte, error) {
	if err := m.Validate(); err != nil {
		return nil, err
	}
	raw, err := json.Marshal(m)
	if err != nil {
		return nil, err
	}
	return domain.CanonicalJSON(raw)
}

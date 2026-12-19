// Package instance runs CODEYE on one machine (docs/OPERATIONS.md): one JSON
// configuration file, a 0700 state directory, one loopback controller and one
// local node agent started, stopped and inspected by `codeye up|start|stop|status`.
//
// With database.mode "managed" (the default) CODEYE runs its own PostgreSQL
// cluster in the state directory and keeps its generated password there
// (0600). With "external" the operator provides CODEYE_DATABASE_URL in the
// environment and no database credential is stored. The one-time enrollment
// token lives in a 0600 file only until the local agent has enrolled.
package instance

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/hostaddr"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/explore"
	"github.com/jihoon22-lee/CODEYE/internal/worker/opencode"
	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
	"github.com/jihoon22-lee/CODEYE/internal/workerproto"
)

// SchemaVersion of the service configuration file.
const SchemaVersion = "0.1"

// Database modes.
const (
	// DatabaseManaged: CODEYE initializes and runs PostgreSQL in
	// <state_dir>/postgres (default).
	DatabaseManaged = "managed"
	// DatabaseExternal: the operator provides CODEYE_DATABASE_URL.
	DatabaseExternal = "external"
)

// Config is the service configuration (docs/OPERATIONS.md#서비스-설정-파일). Unknown fields are
// rejected; paths must be absolute and clean.
type Config struct {
	filePath      string
	SchemaVersion string       `json:"schema_version"`
	StateDir      string       `json:"state_dir"`
	Listen        string       `json:"listen,omitempty"`
	WebDir        string       `json:"web_dir,omitempty"`
	Database      Database     `json:"database"`
	SourceRoots   []SourceRoot `json:"source_roots"`
	Agent         Agent        `json:"agent"`
	Quota         Quota        `json:"quota"`
	// Retention is the periodic retention of the controller's raw artifact
	// contents and the local agent's snapshot copies and workspaces.
	Retention Retention `json:"retention"`
	BackupDir string    `json:"backup_dir,omitempty"`
	Stop      Stop      `json:"stop"`
	// GitHosts are the HTTPS Git hosts projects may be fetched from (public
	// repositories, no credentials). Absent means ["github.com"], or none in
	// offline mode; [] turns Git sources off.
	GitHosts []string `json:"git_hosts,omitempty"`
	// Offline keeps every built-in public default out (docs/OPERATIONS.md#오프라인-모드):
	// dependencies come only from the operator's module cache and the
	// registries set here or in the user's own go env and npm configuration,
	// Git only from git_hosts, the model only through a credential with
	// base_url. `codeye up --offline` sets it.
	Offline bool `json:"offline,omitempty"`
	// CABundle is a PEM file of every CA the tools that reach a registry,
	// a Git host or the model endpoint should trust (it replaces the system
	// store for some of them, so it holds the system CAs too).
	CABundle string `json:"ca_bundle,omitempty"`
	// GitHub binds platform credentials to configured Git hosts (docs/GITHUB.md).
	GitHub GitHub `json:"github"`
	// TLSCert and TLSKey (PEM files) serve listen over HTTPS; PublicOrigins
	// (https://HOST[:PORT]) are then required.
	TLSCert string `json:"tls_cert,omitempty"`
	TLSKey  string `json:"tls_key,omitempty"`
	// PublicOrigins are addresses other people open that are not this
	// machine's own (a DNS name, a port forwarded to it): https:// with TLS,
	// http:// with plain_http. The first is the address to share. The
	// service answers on its own names and addresses without them
	// (docs/OPERATIONS.md#받는-주소).
	PublicOrigins []string `json:"public_origins,omitempty"`
	// PlainHTTP serves a non-loopback listen without TLS (a trusted
	// network): sign-in cookies and passwords then travel unencrypted.
	PlainHTTP bool `json:"plain_http,omitempty"`
	// LocalListen is the loopback address the local agent and the commands
	// on this machine use when listen is not reachable over plain loopback
	// HTTP (TLS, or a non-loopback address). Default 127.0.0.1:<listen port + 1>.
	LocalListen string `json:"local_listen,omitempty"`

	// listenSet records whether listen was written in the file (a default
	// listen address may move to the next free port).
	listenSet bool
	// gitHostsSet records whether git_hosts was written in the file.
	gitHostsSet bool
}

// ListenExplicit reports whether the configuration file sets listen.
func (c *Config) ListenExplicit() bool { return c.listenSet }

// GitHostsExplicit reports whether the configuration file sets git_hosts.
func (c *Config) GitHostsExplicit() bool { return c.gitHostsSet }

// Managed reports whether CODEYE runs its own PostgreSQL.
func (c *Config) Managed() bool { return c.Database.Mode == DatabaseManaged }

// Database selects how the controller reaches PostgreSQL.
type Database struct {
	Mode string `json:"mode"`
	// PostgresBinDir holds the PostgreSQL programs. In external mode it is
	// where backup and restore find pg_dump and pg_restore (never in PATH);
	// in managed mode it is the first place searched (docs/OPERATIONS.md).
	PostgresBinDir string `json:"postgres_bin_dir,omitempty"`
}

// SourceRoot is a local directory under which projects are registered. The
// label is the source root's identity in the database.
type SourceRoot struct {
	Label string `json:"label"`
	Path  string `json:"path"`
	// RepositoryCode and ModelReview are accepted so existing files still
	// load, and have no effect: every project carries its own choices (run
	// build scripts, send source to the model; both on unless the project
	// turns them off).
	RepositoryCode bool  `json:"repository_code,omitempty"`
	ModelReview    *bool `json:"model_review,omitempty"`
	// Implicit marks the $HOME root that the service adds when no
	// configured root covers the home directory; it is never written to the file.
	Implicit bool `json:"-"`
}

// Agent configures the local node agent (codeye agent flags, docs/EXECUTION.md).
type Agent struct {
	Name       string `json:"name,omitempty"`
	MaxWorkers int    `json:"max_workers,omitempty"`
	// AnalyzerSlots is how many weight units of read-only analyzers one
	// attempt runs at once (codeye agent --analyzer-slots,
	// docs/EXECUTION.md#분석기-동시-실행); 0 lets the agent share the CPUs
	// among max_workers.
	AnalyzerSlots        int                       `json:"analyzer_slots,omitempty"`
	ToolchainPath        string                    `json:"toolchain_path,omitempty"`
	JavaClasspathCatalog string                    `json:"java_classpath_catalog,omitempty"`
	Tests                *workerproto.TestSettings `json:"tests,omitempty"`
	Go                   string                    `json:"go,omitempty"`
	// Git is the git executable for Git sources (detected when unset).
	Git                    string            `json:"git,omitempty"`
	GoModCache             string            `json:"go_mod_cache,omitempty"`
	Tools                  map[string]string `json:"tools,omitempty"`
	PythonBothTypeCheckers bool              `json:"python_both_type_checkers,omitempty"`
	Model                  *Model            `json:"model,omitempty"`
	// AutoDetect turns the tool detection off when false (docs/ANALYZERS.md#도구-찾기);
	// absent or true means detect. agent.go, agent.tools and the other fields
	// above always win over what detection finds.
	AutoDetect *bool `json:"auto_detect,omitempty"`
	// Dependencies configures dependency fetching (codeye agent
	// --dependency-fetch and its options, docs/ARCHITECTURE.md#의존성-준비).
	// Absent means on with the defaults; each project can still turn it off.
	Dependencies *Dependencies `json:"dependencies,omitempty"`
	// GoBuildCache keeps each project's Go build cache between analyses
	// (codeye agent --go-build-cache, docs/ANALYZERS.md#go-빌드-캐시).
	// Absent means on with the default limit.
	GoBuildCache *GoBuildCache `json:"go_build_cache,omitempty"`
}

// GoBuildCache are the local agent's Go build cache options.
type GoBuildCache struct {
	// Enabled keeps one cache per attempt instead when false.
	Enabled *bool `json:"enabled,omitempty"`
	// MaxBytes bounds all projects' caches together (default 10 GiB; the
	// least recently used project's cache goes first). The cache counts in
	// the cache area (quota.cache_bytes) too.
	MaxBytes int64 `json:"max_bytes,omitempty"`
}

// GoBuildCacheEnabled reports whether the local agent keeps project caches.
func (a Agent) GoBuildCacheEnabled() bool {
	return a.GoBuildCache == nil || a.GoBuildCache.Enabled == nil || *a.GoBuildCache.Enabled
}

// Dependencies are the local agent's dependency fetch options. Zero values
// are the defaults.
type Dependencies struct {
	// Enabled turns fetching off for every project when false.
	Enabled *bool `json:"enabled,omitempty"`
	// CacheDir is the shared dependency cache (default
	// <state>/agent/cache/deps).
	CacheDir string `json:"cache_dir,omitempty"`
	// GoProxy, GoSumDB, GoPrivate, GoNoProxy and GoNoSumDB are the Go
	// module download settings (GOPROXY, GOSUMDB, GOPRIVATE, GONOPROXY,
	// GONOSUMDB). Unset ones come from the user's own `go env` when tools are
	// detected; otherwise Go's public proxy and checksum database apply.
	GoProxy   string `json:"go_proxy,omitempty"`
	GoSumDB   string `json:"go_sumdb,omitempty"`
	GoPrivate string `json:"go_private,omitempty"`
	GoNoProxy string `json:"go_noproxy,omitempty"`
	GoNoSumDB string `json:"go_nosumdb,omitempty"`
	// TimeoutSeconds bounds one module (default 600), TotalTimeoutSeconds
	// one run (default 1200), MaxDownloadBytes one module's download
	// (default 2 GiB, soft).
	TimeoutSeconds      int   `json:"timeout_seconds,omitempty"`
	TotalTimeoutSeconds int   `json:"total_timeout_seconds,omitempty"`
	MaxDownloadBytes    int64 `json:"max_download_bytes,omitempty"`
	// NpmRegistry is the registry of npm, pnpm and yarn (--npm-registry).
	// Unset, it comes from the user's own npm configuration when tools are
	// detected; otherwise the package managers' default applies.
	NpmRegistry string `json:"npm_registry,omitempty"`
	// PipIndexURL is the Python package index (--pip-index-url; default
	// PyPI). The interpreter and uv are agent.tools.python and
	// agent.tools.uv.
	PipIndexURL string `json:"pip_index_url,omitempty"`
	// MavenRepositoryURL is the Maven repository the Java dependency task
	// reads POMs and JARs from (--maven-repository-url; default Maven
	// Central).
	MavenRepositoryURL string `json:"maven_repository_url,omitempty"`
}

// DependenciesEnabled reports whether the local agent fetches dependencies.
func (a Agent) DependenciesEnabled() bool {
	return a.Dependencies == nil || a.Dependencies.Enabled == nil || *a.Dependencies.Enabled
}

// DependencyCache is the shared dependency cache of the local agent: the
// configured cache_dir, else the state directory's cache/deps.
func (a Agent) DependencyCache(l Layout) string {
	if d := a.Dependencies; d != nil && d.CacheDir != "" {
		return d.CacheDir
	}
	return l.DependencyCacheDir()
}

// AutoDetectEnabled reports whether tools are detected on start.
func (a Agent) AutoDetectEnabled() bool { return a.AutoDetect == nil || *a.AutoDetect }

// Model is the optional review model (docs/REVIEW.md#모델-설정). Every field
// may be empty: the API key comes from a credential file (credential_file,
// <state>/secrets/model.json or OpenCode's auth.json), the model from
// name or the provider's default, OpenCode from ~/.opencode/bin or PATH.
// Without any model the review stage is skipped, never replaced by another model.
type Model struct {
	OpenCode string `json:"opencode,omitempty"`
	// Name is PROVIDER/MODEL, or a model name of the credential's provider.
	Name string `json:"name,omitempty"`
	// ConfigFile is an explicit native OpenCode JSON or JSONC configuration.
	ConfigFile string `json:"config_file,omitempty"`
	// CredentialFile is a CODEYE model credential or an OpenCode auth.json.
	CredentialFile string `json:"credential_file,omitempty"`
	RelayFile      string `json:"relay_file,omitempty"`
	// OpenCodeLogin is how the calls reach the provider's credential:
	// "managed" (also absent) injects the key CODEYE reads into an isolated
	// OpenCode home, "store" shares only OpenCode's data directory (the
	// login the service account kept there) and "home" runs in the service
	// account's own OpenCode home with its configuration, plugins and MCP
	// servers (docs/REVIEW.md#opencode-로그인-방식). Operator-owned: a repository
	// cannot set it.
	OpenCodeLogin string `json:"opencode_login,omitempty"`
	// OpenCodeDataDir (store only) is the XDG data home whose opencode
	// directory holds the login; absent: the service account's
	// $XDG_DATA_HOME or ~/.local/share.
	OpenCodeDataDir string `json:"opencode_data_dir,omitempty"`
	// TimeoutSeconds bounds one model call (default 600, 1..1800).
	TimeoutSeconds int `json:"timeout_seconds,omitempty"`
	// ReviewMaxCalls is the model call ceiling per review attempt
	// (codeye agent --review-max-calls); 0 means the default.
	ReviewMaxCalls int `json:"review_max_calls,omitempty"`
	// ReviewParallel is how many independent review pairs of an attempt
	// run at once (codeye agent --review-parallel); 0 means the default.
	ReviewParallel int `json:"review_parallel,omitempty"`
	// ReviewRequestBytes and ReviewOutputTokens are the review request
	// budget (codeye agent --review-request-bytes, --review-output-tokens);
	// 0 means the default.
	ReviewRequestBytes int `json:"review_request_bytes,omitempty"`
	ReviewOutputTokens int `json:"review_output_tokens,omitempty"`
	// Effort is the reasoning effort of every review call and Roles the
	// model, effort, output cap and call time limit of single review roles
	// (codeye agent --model-effort, --model-roles;
	// docs/REVIEW.md#역할별-모델-설정). Both empty: no effort is sent and every
	// role uses the settings above.
	Effort string                          `json:"effort,omitempty"`
	Roles  map[string]opencode.RoleSetting `json:"roles,omitempty"`
	// Explore turns the read-only exploration of the exploring roles on
	// (codeye agent --model-explore; a role's roles.<role>.explore decides
	// for that role) and ExploreBudget bounds each exploring call (codeye
	// agent --model-explore-budget; docs/REVIEW.md#모델-직접-읽기). Both
	// absent: no call explores.
	Explore       bool            `json:"explore,omitempty"`
	ExploreBudget *explore.Budget `json:"explore_budget,omitempty"`
	// The review's comparison options (codeye agent
	// --model-investigation-split, --model-investigation-perspectives,
	// --model-repository-map, --model-review-supplements;
	// docs/REVIEW.md#조사-분리와-보충-후보). All absent: no comparison option
	// applies.
	InvestigationSplit        bool `json:"investigation_split,omitempty"`
	InvestigationPerspectives bool `json:"investigation_perspectives,omitempty"`
	RepositoryMap             bool `json:"repository_map,omitempty"`
	ReviewSupplements         bool `json:"review_supplements,omitempty"`
	// ReviewPath is the review path (codeye agent --model-review-path;
	// docs/REVIEW.md#검토-경로): auto, the default (also when the key is
	// absent, as in a configuration written before auto was the default),
	// excerpt or direct.
	ReviewPath string `json:"review_path,omitempty"`
	// RecheckStaticOff turns off the direct path's recheck of the static
	// analysis results the report shows first (codeye agent
	// --model-recheck-static-off; docs/REVIEW.md#정적-분석-결과-다시-확인); it is on
	// by default.
	RecheckStaticOff bool `json:"recheck_static_off,omitempty"`
}

// ReviewOptions are the model's review comparison options.
func (m *Model) ReviewOptions() opencode.ReviewOptions {
	return opencode.ReviewOptions{InvestigationSplit: m.InvestigationSplit, InvestigationPerspectives: m.InvestigationPerspectives,
		RepositoryMap: m.RepositoryMap, ReviewSupplements: m.ReviewSupplements}
}

// Quota are storage area limits in bytes (0 = no limit).
type Quota struct {
	SnapshotBytes  int64 `json:"snapshot_bytes,omitempty"`
	WorkspaceBytes int64 `json:"workspace_bytes,omitempty"`
	CacheBytes     int64 `json:"cache_bytes,omitempty"`
	LogsBytes      int64 `json:"logs_bytes,omitempty"`
	ArtifactsBytes int64 `json:"artifacts_bytes,omitempty"`
}

// NodeLimits are the agent's area limits (--storage-quota).
func (q Quota) NodeLimits() map[string]int64 {
	out := map[string]int64{}
	for area, v := range map[string]int64{"snapshot": q.SnapshotBytes, "workspace": q.WorkspaceBytes, "cache": q.CacheBytes, "logs": q.LogsBytes} {
		if v > 0 {
			out[area] = v
		}
	}
	return out
}

// Limit returns the limit of area (0 = none).
func (q Quota) Limit(area string) int64 {
	switch area {
	case "snapshot":
		return q.SnapshotBytes
	case "workspace":
		return q.WorkspaceBytes
	case "cache":
		return q.CacheBytes
	case "logs":
		return q.LogsBytes
	case "artifacts":
		return q.ArtifactsBytes
	}
	return 0
}

// Retention configures the periodic retention sweeps
// (docs/OPERATIONS.md#보존-정리): mode off, report (count what apply would
// remove and remove nothing; the default) or apply, the period in hours and
// the age in days. Absent fields take the defaults (report, 24, 30).
type Retention struct {
	Mode          string `json:"mode,omitempty"`
	EveryHours    int    `json:"every_hours,omitempty"`
	OlderThanDays int    `json:"older_than_days,omitempty"`
}

// Retention defaults.
const (
	DefaultRetentionMode          = "report"
	DefaultRetentionEveryHours    = 24
	DefaultRetentionOlderThanDays = 30
)

// Effective is the retention with its defaults filled in.
func (r Retention) Effective() Retention {
	if r.Mode == "" {
		r.Mode = DefaultRetentionMode
	}
	if r.EveryHours == 0 {
		r.EveryHours = DefaultRetentionEveryHours
	}
	if r.OlderThanDays == 0 {
		r.OlderThanDays = DefaultRetentionOlderThanDays
	}
	return r
}

// Args are the --retention-* flags for `codeye serve` and the agent; none
// when every value is the default.
func (r Retention) Args() []string {
	e, d := r.Effective(), Retention{}.Effective()
	var out []string
	if e.Mode != d.Mode {
		out = append(out, "--retention-mode", e.Mode)
	}
	if e.EveryHours != d.EveryHours {
		out = append(out, "--retention-every", fmt.Sprintf("%dh", e.EveryHours))
	}
	if e.OlderThanDays != d.OlderThanDays {
		out = append(out, "--retention-older-than", fmt.Sprintf("%dh", 24*e.OlderThanDays))
	}
	return out
}

// Stop bounds `codeye stop`.
type Stop struct {
	// DrainTimeoutSeconds: how long running work may finish after the drain
	// request before it is cancelled (default 300).
	DrainTimeoutSeconds int `json:"drain_timeout_seconds,omitempty"`
	// CancelTimeoutSeconds: how long the agent may take to cancel running
	// work and confirm cleanup (default 90).
	CancelTimeoutSeconds int `json:"cancel_timeout_seconds,omitempty"`
}

// Defaults.
const (
	DefaultListen         = "127.0.0.1:7331"
	DefaultToolchainPath  = "/usr/bin:/bin"
	DefaultDrainSeconds   = 300
	DefaultCancelSeconds  = 90
	maxConfigBytes        = 1 << 20
	maxSourceRoots        = 32
	maxAgentWorkersConfig = 16
	// maxAnalyzerSlotsConfig is agent.MaxAnalyzerSlots (the agent refuses
	// more).
	maxAnalyzerSlotsConfig = 64
)

// DefaultGitHosts are the Git hosts of a configuration without git_hosts.
var DefaultGitHosts = []string{"github.com"}

// DefaultMaxWorkers is the local worker cap when agent.max_workers is
// unset: half the logical CPUs, between 1 and 4.
func DefaultMaxWorkers() int {
	return min(4, max(1, runtime.NumCPU()/2))
}

// DefaultPath is the configuration path used when --config is not given.
func DefaultPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", errors.New("cannot determine the user configuration directory; pass --config")
	}
	return filepath.Join(dir, "codeye", "config.json"), nil
}

// DefaultStateDir is $XDG_STATE_HOME/codeye, or ~/.local/state/codeye.
func DefaultStateDir() (string, error) {
	if x := os.Getenv("XDG_STATE_HOME"); x != "" && filepath.IsAbs(x) {
		return filepath.Join(filepath.Clean(x), "codeye"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil || !filepath.IsAbs(home) {
		return "", errors.New("cannot determine the home directory; set state_dir")
	}
	return filepath.Join(filepath.Clean(home), ".local", "state", "codeye"), nil
}

// Load reads and validates path. knownTools are the analyzer tool and
// toolchain flag names of this build (agent.tools keys).
func Load(path string, knownTools []string) (*Config, error) {
	return LoadForStateDir(path, knownTools, "")
}

// LoadForStateDir uses the running installation's state directory when the
// document omits state_dir. Isolated workers have a different HOME.
func LoadForStateDir(path string, knownTools []string, defaultStateDir string) (*Config, error) {
	if !filepath.IsAbs(path) {
		abs, err := filepath.Abs(path)
		if err != nil {
			return nil, errors.New("config path cannot be resolved")
		}
		path = abs
	}
	// Every error names the file: the operator may have several (--config,
	// the default path, a restored copy). A --config value that is not a
	// plain path of an existing file is not repeated (see PathForMessage).
	shown := PathForMessage(path)
	st, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("cannot read the configuration file %s (--config, default $XDG_CONFIG_HOME/codeye/config.json)", shown)
	}
	if !st.Mode().IsRegular() || st.Size() > maxConfigBytes {
		return nil, fmt.Errorf("%s: the configuration must be a regular file of at most 1 MiB", shown)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("cannot read the configuration file %s", shown)
	}
	cfg, err := parseConfig(raw, knownTools, defaultStateDir)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", shown, err)
	}
	cfg.filePath = filepath.Clean(path)
	return cfg, nil
}

// notAPathShown replaces a --config value that must not be echoed.
const notAPathShown = "(the --config value, not shown: it is not an existing configuration file)"

// PathForMessage is path as an error message may show it. A --config value
// is operator input and may be a connection URL with a password, so it is
// shown only when it is a plain path (no "://" and no "@") of a file that
// exists, or the default configuration path.
func PathForMessage(path string) string {
	if def, err := DefaultPath(); err == nil && filepath.Clean(path) == def {
		return def
	}
	if strings.Contains(path, "://") || strings.Contains(path, "@") {
		return notAPathShown
	}
	if st, err := os.Stat(path); err != nil || !st.Mode().IsRegular() {
		return notAPathShown
	}
	return path
}

// withoutUserinfo is an origin as written without a "user:password@" part.
func withoutUserinfo(origin string) string {
	rest, prefix := origin, ""
	if i := strings.Index(origin, "://"); i >= 0 {
		prefix, rest = origin[:i+3], origin[i+3:]
	}
	end := strings.IndexAny(rest, "/?#")
	if end < 0 {
		end = len(rest)
	}
	if j := strings.LastIndex(rest[:end], "@"); j >= 0 {
		rest = rest[j+1:]
	}
	return prefix + rest
}

// FilePath is the source of a loaded service configuration.
func (c *Config) FilePath() string { return c.filePath }

// Parse decodes a configuration strictly and validates it.
func Parse(raw []byte, knownTools []string) (*Config, error) {
	return parseConfig(raw, knownTools, "")
}

func parseConfig(raw []byte, knownTools []string, defaultStateDir string) (*Config, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var c Config
	if err := dec.Decode(&c); err != nil {
		return nil, fmt.Errorf("config is not valid: %s", jsonProblem(err, raw))
	}
	if dec.More() {
		return nil, errors.New("config is not valid: trailing data")
	}
	if c.StateDir == "" {
		c.StateDir = defaultStateDir
	}
	if err := c.validate(knownTools); err != nil {
		return nil, fmt.Errorf("config is not valid: %w", err)
	}
	return &c, nil
}

// jsonProblem describes a decode error without echoing configuration values,
// and says on which line of raw it is when the decoder knows (a syntax error)
// or the text shows it (the line of an unknown field's name).
func jsonProblem(err error, raw []byte) string {
	var syntax *json.SyntaxError
	var typ *json.UnmarshalTypeError
	switch {
	case errors.As(err, &syntax):
		line, col := lineColumn(raw, syntax.Offset)
		return fmt.Sprintf("JSON syntax error at line %d, column %d", line, col)
	case errors.Is(err, io.ErrUnexpectedEOF):
		line, _ := lineColumn(raw, int64(len(raw)))
		return fmt.Sprintf("the file ends before the JSON document is complete (line %d)", line)
	case errors.As(err, &typ):
		line, _ := lineColumn(raw, typ.Offset)
		return fmt.Sprintf("field %q has the wrong type (near line %d)", typ.Field, line)
	case strings.HasPrefix(err.Error(), "json: unknown field "):
		name := strings.TrimPrefix(err.Error(), "json: unknown field ")
		msg := "unknown field " + name
		if unq, uerr := strconv.Unquote(name); uerr == nil {
			// The line is given only when the name is the key of exactly one
			// member in the whole file; otherwise it could point elsewhere.
			if at := keyOffsets(raw, unq); len(at) == 1 {
				line, _ := lineColumn(raw, at[0])
				msg += fmt.Sprintf(" (line %d)", line)
			}
		}
		return msg
	}
	return "JSON decode error"
}

// keyOffsets lists the offsets just after the text of every object key of raw
// that equals name. It reads tokens, so a string value, or the same text in
// another place, is told apart from a key.
func keyOffsets(raw []byte, name string) []int64 {
	type frame struct{ object, wantKey bool }
	dec := json.NewDecoder(bytes.NewReader(raw))
	var stack []frame
	var found []int64
	for {
		tok, err := dec.Token()
		if err != nil {
			return found
		}
		if d, ok := tok.(json.Delim); ok {
			if d == '{' || d == '[' {
				stack = append(stack, frame{object: d == '{', wantKey: d == '{'})
				continue
			}
			stack = stack[:len(stack)-1]
			if n := len(stack); n > 0 && stack[n-1].object {
				stack[n-1].wantKey = true
			}
			continue
		}
		n := len(stack)
		if n == 0 || !stack[n-1].object {
			continue
		}
		if stack[n-1].wantKey {
			if s, ok := tok.(string); ok && s == name {
				found = append(found, dec.InputOffset())
			}
			stack[n-1].wantKey = false
		} else {
			stack[n-1].wantKey = true
		}
	}
}

// lineColumn is the 1-based line and column (counted in characters) of the
// byte before offset: the decoder reports the offset after the byte it
// rejected.
func lineColumn(raw []byte, offset int64) (line, col int) {
	if offset > int64(len(raw)) {
		offset = int64(len(raw))
	}
	if offset < 1 {
		return 1, 1
	}
	head := raw[:offset]
	line = 1 + bytes.Count(head[:len(head)-1], []byte{'\n'})
	start := bytes.LastIndexByte(head[:len(head)-1], '\n') + 1
	return line, utf8.RuneCount(head[start:])
}

func absClean(p string) bool {
	return p != "" && filepath.IsAbs(p) && filepath.Clean(p) == p && utf8.ValidString(p) && !strings.ContainsRune(p, 0)
}

func (c *Config) validate(knownTools []string) error {
	if c.SchemaVersion != SchemaVersion {
		return fmt.Errorf("schema_version must be %q", SchemaVersion)
	}
	if c.StateDir == "" {
		dir, err := DefaultStateDir()
		if err != nil {
			return err
		}
		c.StateDir = dir
	}
	if !absClean(c.StateDir) {
		return errors.New("state_dir must be an absolute, clean path")
	}
	c.listenSet = c.Listen != ""
	if c.Listen == "" {
		c.Listen = DefaultListen
	}
	ap, err := netip.ParseAddrPort(c.Listen)
	if err != nil || ap.Port() == 0 {
		return errors.New("listen must be IP:port (for example 127.0.0.1:7331, or 0.0.0.0:7331 to serve other machines)")
	}
	tls := c.TLSCert != "" || c.TLSKey != ""
	switch {
	case tls && c.PlainHTTP:
		return errors.New("tls_cert/tls_key and plain_http are alternatives")
	case tls && (!absClean(c.TLSCert) || !absClean(c.TLSKey)):
		return errors.New("tls_cert and tls_key must both be absolute, clean paths")
	case tls && len(c.PublicOrigins) == 0:
		return errors.New("TLS needs public_origins [\"https://HOST[:PORT]\"], the address people open")
	case !tls && !c.PlainHTTP && len(c.PublicOrigins) != 0:
		return errors.New("public_origins needs tls_cert and tls_key, or plain_http")
	case !tls && !c.PlainHTTP && !ap.Addr().IsLoopback():
		return errors.New("a non-loopback listen needs tls_cert, tls_key and public_origins, or plain_http true (codeye up --listen ADDR --plain-http)")
	}
	if len(c.PublicOrigins) > 20 {
		return errors.New("public_origins has at most 20 entries")
	}
	for i, o := range c.PublicOrigins {
		scheme := "http"
		if tls {
			scheme = "https"
		}
		canon, _, err := hostaddr.ParseOrigin(o, scheme)
		if err != nil {
			return fmt.Errorf("public_origins: %q must be %s://HOST[:PORT] without a path", withoutUserinfo(o), scheme)
		}
		c.PublicOrigins[i] = canon
	}
	if c.LocalListen != "" {
		lp, err := netip.ParseAddrPort(c.LocalListen)
		if err != nil || !lp.Addr().IsLoopback() || lp.Port() == 0 {
			return errors.New("local_listen must be a loopback address with a port")
		}
	}
	if c.WebDir != "" && !absClean(c.WebDir) {
		return errors.New("web_dir must be an absolute, clean path")
	}
	if c.Database.Mode == "" {
		c.Database.Mode = DatabaseManaged
	}
	switch c.Database.Mode {
	case DatabaseManaged, DatabaseExternal:
	default:
		return errors.New(`database.mode must be "managed" (default) or "external"`)
	}
	if c.Database.PostgresBinDir != "" && !absClean(c.Database.PostgresBinDir) {
		return errors.New("database.postgres_bin_dir must be an absolute, clean path")
	}
	if len(c.SourceRoots) > maxSourceRoots {
		return fmt.Errorf("source_roots has at most %d entries", maxSourceRoots)
	}
	labels, paths := map[string]bool{}, map[string]bool{}
	for _, r := range c.SourceRoots {
		label := strings.TrimSpace(r.Label)
		if label == "" || label != r.Label || utf8.RuneCountInString(label) > 100 || !utf8.ValidString(label) {
			return errors.New("source_roots[].label must be 1..100 characters without surrounding spaces")
		}
		if !absClean(r.Path) {
			return errors.New("source_roots[].path must be an absolute, clean path")
		}
		if labels[label] || paths[r.Path] {
			return errors.New("source_roots labels and paths must be unique")
		}
		labels[label], paths[r.Path] = true, true
		// A root may contain the state directory ($HOME holds both); the
		// agent copies one project at a time and refuses a project that
		// contains its data. A root inside the state directory is refused.
		if within(r.Path, c.StateDir) {
			return errors.New("a source root must not be inside state_dir")
		}
	}
	a := &c.Agent
	if a.MaxWorkers == 0 {
		a.MaxWorkers = DefaultMaxWorkers()
	}
	if a.MaxWorkers < 1 || a.MaxWorkers > maxAgentWorkersConfig {
		return errors.New("agent.max_workers must be 1..16")
	}
	if a.AnalyzerSlots < 0 || a.AnalyzerSlots > maxAnalyzerSlotsConfig {
		return errors.New("agent.analyzer_slots must be 1..64 (0 or absent: CPUs shared among max_workers)")
	}
	if a.GoBuildCache != nil && a.GoBuildCache.MaxBytes < 0 {
		return errors.New("agent.go_build_cache.max_bytes must not be negative (0 or absent: the default)")
	}
	if a.Name != "" && (strings.TrimSpace(a.Name) != a.Name || utf8.RuneCountInString(a.Name) > 100) {
		return errors.New("agent.name must be at most 100 characters without surrounding spaces")
	}
	// The default is a Linux PATH; codeye start/stop is Linux-only, so
	// on other systems the field stays empty unless set.
	if a.ToolchainPath == "" && runtime.GOOS != "windows" {
		a.ToolchainPath = DefaultToolchainPath
	}
	for _, p := range filepath.SplitList(a.ToolchainPath) {
		if !absClean(p) {
			return errors.New("agent.toolchain_path entries must be absolute, clean paths")
		}
	}
	for name, p := range map[string]string{"agent.go": a.Go, "agent.git": a.Git, "agent.go_mod_cache": a.GoModCache, "agent.java_classpath_catalog": a.JavaClasspathCatalog} {
		if p != "" && !absClean(p) {
			return fmt.Errorf("%s must be an absolute, clean path", name)
		}
	}
	if t := a.Tests; t != nil {
		if len(t.GoRun) > 512 || strings.ContainsAny(t.GoRun, "\x00\r\n") {
			return errors.New("agent.tests.go_run must be one line of at most 512 bytes")
		}
		for _, p := range []string{t.MavenRepository, t.GradleHome} {
			if p != "" && !absClean(p) {
				return errors.New("agent.tests cache directories must be absolute, clean paths")
			}
		}
	}
	if d := a.Dependencies; d != nil {
		if d.CacheDir != "" && !absClean(d.CacheDir) {
			return errors.New("agent.dependencies.cache_dir must be an absolute, clean path")
		}
		for name, v := range map[string]string{"go_proxy": d.GoProxy, "go_sumdb": d.GoSumDB, "go_private": d.GoPrivate, "go_noproxy": d.GoNoProxy, "go_nosumdb": d.GoNoSumDB} {
			if strings.ContainsAny(v, "\x00\n\r") || len(v) > 2048 {
				return fmt.Errorf("agent.dependencies.%s must be one line", name)
			}
		}
		// A credential in a proxy URL would reach the agent's arguments
		// and the worker hello; authenticated proxies are not supported.
		for name, v := range map[string]string{"go_proxy": d.GoProxy, "go_sumdb": d.GoSumDB} {
			if domain.GoSettingCarriesCredentials(v) {
				return fmt.Errorf("agent.dependencies.%s must not carry credentials (user:token@ in a URL)", name)
			}
		}
		if !domain.ValidRegistryURL(d.NpmRegistry) {
			return errors.New("agent.dependencies.npm_registry must be an http(s) URL without credentials")
		}
		if !domain.ValidPackageIndexURL(d.PipIndexURL) {
			return errors.New("agent.dependencies.pip_index_url must be one http(s) URL without credentials (user:token@)")
		}
		if !domain.ValidPackageIndexURL(d.MavenRepositoryURL) {
			return errors.New("agent.dependencies.maven_repository_url must be one http(s) URL without credentials (user:token@)")
		}
		if d.TimeoutSeconds < 0 || d.TotalTimeoutSeconds < 0 || d.MaxDownloadBytes < 0 {
			return errors.New("agent.dependencies limits must not be negative")
		}
	}
	known := map[string]bool{}
	for _, t := range knownTools {
		known[t] = true
	}
	for name, p := range a.Tools {
		if !known[name] {
			return fmt.Errorf("agent.tools has an unknown tool %q (known: %s)", name, strings.Join(sorted(knownTools), ", "))
		}
		if !absClean(p) {
			return fmt.Errorf("agent.tools.%s must be an absolute, clean path", name)
		}
	}
	if m := a.Model; m != nil {
		if m.OpenCode != "" && !absClean(m.OpenCode) {
			return errors.New("agent.model.opencode must be an absolute, clean path")
		}
		if m.Name != "" && !executor.ValidOpenCodeModel(m.Name) && (strings.Contains(m.Name, "/") || !executor.ValidOpenCodeModel("p/"+m.Name)) {
			return errors.New("agent.model.name must be PROVIDER/MODEL or a model name (single spaces only inside the model name, and no text shaped like a key or token)")
		}
		for _, field := range []struct{ name, path string }{
			{"relay_file", m.RelayFile}, {"credential_file", m.CredentialFile}, {"config_file", m.ConfigFile},
		} {
			if field.path != "" && !absClean(field.path) {
				return fmt.Errorf("agent.model.%s must be an absolute, clean path", field.name)
			}
		}
		if m.RelayFile != "" && m.CredentialFile != "" {
			return errors.New("agent.model.relay_file and agent.model.credential_file are alternatives")
		}
		if m.RelayFile != "" && m.ConfigFile != "" {
			return errors.New("agent.model.relay_file and agent.model.config_file are alternatives")
		}
		if !executor.ValidLogin(m.OpenCodeLogin) {
			return errors.New("agent.model.opencode_login must be managed, store or home")
		}
		if m.OpenCodeLogin == executor.LoginStore || m.OpenCodeLogin == executor.LoginHome {
			if m.CredentialFile != "" || m.RelayFile != "" {
				return errors.New("agent.model.opencode_login store or home uses the login OpenCode keeps: it cannot be combined with credential_file or relay_file")
			}
		}
		if m.OpenCodeDataDir != "" && (m.OpenCodeLogin != executor.LoginStore || !absClean(m.OpenCodeDataDir)) {
			return errors.New("agent.model.opencode_data_dir must be an absolute, clean path and needs agent.model.opencode_login store")
		}
		if m.TimeoutSeconds < 0 || m.TimeoutSeconds > 1800 {
			return errors.New("agent.model.timeout_seconds must be 1..1800 (0 = 600)")
		}
		if m.ReviewMaxCalls != 0 && !record.ValidMaxCalls(m.ReviewMaxCalls) {
			return errors.New("agent.model.review_max_calls must be between 15 and 2013")
		}
		if m.ReviewParallel != 0 && !record.ValidParallel(m.ReviewParallel) {
			return fmt.Errorf("agent.model.review_parallel must be between 1 and %d", record.MaxParallel)
		}
		if !opencode.ValidRequestBytes(m.ReviewRequestBytes) {
			return fmt.Errorf("agent.model.review_request_bytes must be between %d and %d", opencode.MinRequestBytes, opencode.MaxRequestBytes)
		}
		if !opencode.ValidOutputTokens(m.ReviewOutputTokens) {
			return fmt.Errorf("agent.model.review_output_tokens must be between %d and %d", opencode.MinOutputTokens, opencode.MaxOutputTokens)
		}
		if err := opencode.ValidRoleSettings(m.Effort, m.Roles); err != nil {
			return fmt.Errorf("agent.model.%w", err)
		}
		if m.ExploreBudget != nil {
			if err := opencode.ValidExploreBudget(*m.ExploreBudget); err != nil {
				return fmt.Errorf("agent.model.%w", err)
			}
		}
		if !opencode.ValidReviewPath(m.ReviewPath) {
			return fmt.Errorf("agent.model.review_path must be one of %s", strings.Join(opencode.ReviewPaths, ", "))
		}
	}
	for _, v := range []int64{c.Quota.SnapshotBytes, c.Quota.WorkspaceBytes, c.Quota.CacheBytes, c.Quota.LogsBytes, c.Quota.ArtifactsBytes} {
		if v < 0 {
			return errors.New("quota values must be 0 (no limit) or positive byte counts")
		}
	}
	if r := c.Retention; (r.Mode != "" && r.Mode != "off" && r.Mode != "report" && r.Mode != "apply") ||
		r.EveryHours < 0 || r.EveryHours > 720 || r.OlderThanDays < 0 || r.OlderThanDays > 36500 {
		return errors.New("retention.mode must be off, report or apply; retention.every_hours 1..720; retention.older_than_days 1..36500")
	}
	if c.BackupDir != "" && !absClean(c.BackupDir) {
		return errors.New("backup_dir must be an absolute, clean path")
	}
	if c.BackupDir != "" && (within(c.BackupDir, c.StateDir) || within(c.StateDir, c.BackupDir)) {
		return errors.New("backup_dir and state_dir must not contain each other")
	}
	if c.CABundle != "" && !absClean(c.CABundle) {
		return errors.New("ca_bundle must be an absolute, clean path")
	}
	c.gitHostsSet = c.GitHosts != nil
	if c.GitHosts == nil {
		c.GitHosts = []string{}
		if !c.Offline {
			c.GitHosts = append(c.GitHosts, DefaultGitHosts...)
		}
	}
	if len(c.GitHosts) > 16 {
		return errors.New("git_hosts has at most 16 entries")
	}
	hosts := map[string]bool{}
	for i, h := range c.GitHosts {
		h = strings.ToLower(h)
		if !validGitHost(h) || hosts[h] {
			return errors.New("git_hosts entries must be unique DNS host names with an optional port (for example github.com)")
		}
		hosts[h], c.GitHosts[i] = true, h
	}
	if err := c.GitHub.validate(hosts); err != nil {
		if errors.Is(err, errTokenInEnvName) {
			return err
		}
		return errors.New("github.token_env must map configured git_hosts to environment variable names and github.token_file to absolute, clean file paths")
	}
	if c.Stop.DrainTimeoutSeconds == 0 {
		c.Stop.DrainTimeoutSeconds = DefaultDrainSeconds
	}
	if c.Stop.CancelTimeoutSeconds == 0 {
		c.Stop.CancelTimeoutSeconds = DefaultCancelSeconds
	}
	if c.Stop.DrainTimeoutSeconds < 1 || c.Stop.DrainTimeoutSeconds > 86400 || c.Stop.CancelTimeoutSeconds < 45 || c.Stop.CancelTimeoutSeconds > 3600 {
		return errors.New("stop.drain_timeout_seconds must be 1..86400 and stop.cancel_timeout_seconds 45..3600")
	}
	return nil
}

// validGitHost accepts a DNS host name with an optional port (no IP literal).
func validGitHost(h string) bool {
	return gitHost.MatchString(h) && !ipLiteral(h)
}

var gitHost = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)*(:[0-9]{1,5})?$`)

func ipLiteral(h string) bool {
	if i := strings.LastIndexByte(h, ':'); i >= 0 {
		h = h[:i]
	}
	_, err := netip.ParseAddr(h)
	return err == nil
}

// within reports whether p is base or below it.
func within(p, base string) bool {
	rel, err := filepath.Rel(base, p)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func sorted(s []string) []string {
	out := append([]string{}, s...)
	sort.Strings(out)
	return out
}

// TLS reports whether the service is served over HTTPS.
func (c *Config) TLS() bool { return c.TLSCert != "" }

// Public reports whether the service is configured for other machines
// (TLS or plain HTTP chosen explicitly).
func (c *Config) Public() bool { return c.TLS() || c.PlainHTTP }

// NeedsLocalListen reports whether the controller needs its loopback
// listener: listen is TLS or not a loopback address, so the local agent
// and the commands here cannot use it over plain loopback HTTP.
func (c *Config) NeedsLocalListen() bool {
	ap, err := netip.ParseAddrPort(c.Listen)
	return c.TLS() || err != nil || !ap.Addr().IsLoopback()
}

// InternalListen is the loopback address the local agent and the commands
// on this machine use: listen itself, or local_listen (default
// 127.0.0.1:<listen port + 1>) when NeedsLocalListen.
func (c *Config) InternalListen() string {
	if !c.NeedsLocalListen() {
		return c.Listen
	}
	if c.LocalListen != "" {
		return c.LocalListen
	}
	ap, err := netip.ParseAddrPort(c.Listen)
	if err != nil || ap.Port() == 65535 {
		return "127.0.0.1:7330"
	}
	return netip.AddrPortFrom(netip.MustParseAddr("127.0.0.1"), ap.Port()+1).String()
}

// Origin is the controller URL the local agent and the commands on this
// machine use (plain HTTP on loopback).
func (c *Config) Origin() string { return "http://" + c.InternalListen() }

// ServiceOrigin is the address to open in a browser and to share: the
// first configured public origin, else the first LAN, VPN or name address
// of ServiceAddresses (never 0.0.0.0), else the loopback origin.
func (c *Config) ServiceOrigin() string {
	if p := hostaddr.Primary(c.ServiceAddresses()); p != "" {
		return p
	}
	return "http://" + c.Listen
}

// ServiceAddresses are the addresses the service answers on, for people
// to use: the configured public origins, then this machine's loopback,
// name, LAN and VPN addresses on the listen port (only listen itself for a
// specific address; container bridges left out).
func (c *Config) ServiceAddresses() []hostaddr.Address {
	ap, err := netip.ParseAddrPort(c.Listen)
	if err != nil {
		return nil
	}
	scheme := "http"
	if c.TLS() {
		scheme = "https"
	}
	return hostaddr.SystemMachine().Addresses(scheme, ap, c.PublicOrigins)
}

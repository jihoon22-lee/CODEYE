package instance

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/toolfind"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/explore"
	"github.com/jihoon22-lee/CODEYE/internal/worker/opencode"
)

// ProviderDefault is one provider CODEYE can set up from an API key in the
// environment (docs/REVIEW.md#모델-설정).
type ProviderDefault struct {
	Provider string // OpenCode provider ID
	EnvVar   string // the variable `up` reads the key from
	Model    string // the model used when agent.model.name is not set
}

// DefaultModels is the per-provider preference, in the order the key
// variables are read. agent.model.name overrides the model.
var DefaultModels = []ProviderDefault{
	{Provider: "openai", EnvVar: "OPENAI_API_KEY", Model: "gpt-6.2-sol"},
	{Provider: "anthropic", EnvVar: "ANTHROPIC_API_KEY", Model: "claude-opus-5-5"},
	{Provider: "opencode", EnvVar: "OPENCODE_API_KEY", Model: "gpt-6.1-sol"},
}

func defaultModel(provider string) string {
	for _, d := range DefaultModels {
		if d.Provider == provider {
			return d.Model
		}
	}
	return ""
}

// Credential sources (ResolvedModel.Source).
const (
	ModelSourceConfig         = "config"          // agent.model.credential_file
	ModelSourceSecret         = "state_secret"    // <state>/secrets/model.json
	ModelSourceOpenCode       = "opencode_auth"   // the user's OpenCode auth.json
	ModelSourceOpenCodeConfig = "opencode_config" // explicit OpenCode config_file
	ModelSourceRelay          = "relay"           // agent.model.relay_file
	ModelSourceNone           = "none"            // a provider that needs no key
	// ModelSourceOpenCodeLogin: OpenCode keeps the key itself and the calls
	// share its login (agent.model.opencode_login store or home); CODEYE
	// neither reads nor passes a key.
	ModelSourceOpenCodeLogin = "opencode_login"
)

// ErrOpenCodeDataDir means the shared login's data directory (or home)
// cannot be used: it does not exist, is not a directory or is not owned by
// the service account.
var ErrOpenCodeDataDir = errors.New("the OpenCode data directory of agent.model.opencode_login must be an existing directory owned by the service account")

// SecretsDir holds files only the worker's model call reads (0700).
func (l Layout) SecretsDir() string { return filepath.Join(l.Root, "secrets") }

// ModelSecret is the model credential `up` writes from the environment.
func (l Layout) ModelSecret() string { return filepath.Join(l.SecretsDir(), "model.json") }

// ModelProbeRecord is the last probe `up` ran (no key-derived data).
func (l Layout) ModelProbeRecord() string { return filepath.Join(l.RunDir(), "model-probe.json") }

// ModelEnv is what model resolution reads besides the configuration; tests
// replace it so they never read the real home directory.
type ModelEnv struct {
	Getenv   func(string) string
	Home     string
	LookPath func(string) (string, error)
	// Model defaults passed to a managed worker without the host environment.
	Executable, AuthFile, ConfigFile string
	// DataHome is the XDG data home the agent resolved (the worker has no
	// host environment of its own); empty: derived like the agent does.
	DataHome string
}

// SystemModelEnv is the process environment and the user's home.
func SystemModelEnv() ModelEnv {
	home, _ := os.UserHomeDir()
	return ModelEnv{Getenv: os.Getenv, Home: home, LookPath: exec.LookPath}
}

func (e ModelEnv) get(k string) string {
	if e.Getenv == nil {
		return ""
	}
	return e.Getenv(k)
}

// xdg returns $VAR or ~/fallback.
func (e ModelEnv) xdg(variable, fallback string) string {
	if v := e.get(variable); filepath.IsAbs(v) {
		return v
	}
	if e.Home == "" {
		return ""
	}
	return filepath.Join(e.Home, fallback)
}

// OpenCodeDataHome is the XDG data home of the service account's OpenCode:
// the directory that holds its opencode data directory.
func (e ModelEnv) OpenCodeDataHome() string {
	if e.DataHome != "" {
		return e.DataHome
	}
	return e.xdg("XDG_DATA_HOME", filepath.Join(".local", "share"))
}

// OpenCodeAuthFile is the user's OpenCode credential store.
func (e ModelEnv) OpenCodeAuthFile() string {
	if e.AuthFile != "" {
		return e.AuthFile
	}
	d := e.OpenCodeDataHome()
	if d == "" {
		return ""
	}
	return filepath.Join(d, "opencode", "auth.json")
}

// OpenCodeStoreFile is OpenCode 2.x's database beside auth.json: 2.x keeps
// the keys of `opencode auth login` there. CODEYE does not read it.
func (e ModelEnv) OpenCodeStoreFile() string {
	d := e.OpenCodeDataHome()
	if d == "" {
		return ""
	}
	return filepath.Join(d, "opencode", "opencode.db")
}

// ReasonOpenCodeStoreNotRead: no credential CODEYE can read was found for
// the provider while OpenCode 2.x's database exists, which may hold a key
// from `opencode auth login` that CODEYE does not read.
const ReasonOpenCodeStoreNotRead = "opencode_store_not_read"

// OpenCodeStoreNote says, when OpenCode 2.x's database exists, that a key
// stored there is not read (only its existence is looked at).
func (e ModelEnv) OpenCodeStoreNote() string {
	path := e.OpenCodeStoreFile()
	if path == "" {
		return ""
	}
	if _, err := os.Stat(path); err != nil {
		return ""
	}
	return "a key stored by `opencode auth login` of OpenCode 2.x (in " + path + ") is not read by CODEYE: set the provider's environment variable and run codeye up, write the model key file, or let OpenCode use its own login with agent.model.opencode_login (store)"
}

// ModelCredentialState is `codeye doctor --config`'s view of the model key:
// where the key CODEYE passes comes from, or that it found none it can read.
// It never holds the key.
type ModelCredentialState struct {
	// State: found, not_needed (a provider without a key), missing,
	// not_configured (no model, or the model does not resolve), or
	// opencode_login (OpenCode keeps the key and the calls share its login:
	// CODEYE does not read it, so it cannot say whether one is stored or
	// still valid).
	State    string `json:"state"`
	Provider string `json:"provider,omitempty"`
	// Login (State opencode_login) is store or home.
	Login string `json:"login,omitempty"`
	// Source is a ModelSource* value (State found).
	Source string `json:"source,omitempty"`
	// Reason (State missing or not_configured): opencode_store_not_read
	// (OpenCode 2.x's database exists and may hold a key CODEYE does not
	// read), no_key, model_not_configured, model_unresolved.
	Reason string `json:"reason,omitempty"`
}

// ModelCredential resolves the model as the agent's start does and says
// whether it has a key CODEYE can read.
func ModelCredential(cfg *Config, layout Layout, env ModelEnv) ModelCredentialState {
	missing := func(provider string) ModelCredentialState {
		st := ModelCredentialState{State: "missing", Provider: provider, Reason: "no_key"}
		if env.OpenCodeStoreNote() != "" {
			st.Reason = ReasonOpenCodeStoreNotRead
		}
		return st
	}
	m, err := resolveModel(cfg, layout, env)
	switch {
	case errors.Is(err, opencode.ErrNativeKeyMissing):
		return missing("")
	case err != nil:
		return ModelCredentialState{State: "not_configured", Reason: "model_unresolved"}
	case m == nil && env.OpenCodeStoreNote() != "":
		// No model and no key, but 2.x's database may hold the key the
		// operator meant: the likeliest 2.x case.
		return missing("")
	case m == nil:
		return ModelCredentialState{State: "not_configured", Reason: "model_not_configured"}
	case m.Login != "":
		return ModelCredentialState{State: "opencode_login", Provider: m.Provider(), Login: m.Login}
	case m.Source == ModelSourceNone && m.Provider() == "opencode":
		return ModelCredentialState{State: "not_needed", Provider: m.Provider()}
	case m.Source == ModelSourceNone:
		return missing(m.Provider())
	}
	return ModelCredentialState{State: "found", Provider: m.Provider(), Source: m.Source}
}

// OpenCodeConfigFile is the one default OpenCode configuration file of the
// service account: the first of OpenCodeConfigFiles that exists (a file that
// exists but cannot be read is still the one, never replaced by the next), or
// the first candidate when none exists. The model default, the listing of
// registered models and the protected paths all use this choice.
func (e ModelEnv) OpenCodeConfigFile() string {
	files := e.OpenCodeConfigFiles()
	for _, f := range files {
		if _, err := os.Stat(f); err == nil {
			return f
		}
	}
	if len(files) == 0 {
		return ""
	}
	return files[0]
}

// OpenCodeConfigFiles are the files of the service account's own OpenCode
// configuration, in the order OpenCode reads them: opencode.json, then
// opencode.jsonc, in the XDG config directory (or the one a test sets).
func (e ModelEnv) OpenCodeConfigFiles() []string {
	if e.ConfigFile != "" {
		return []string{e.ConfigFile}
	}
	d := e.xdg("XDG_CONFIG_HOME", ".config")
	if d == "" {
		return nil
	}
	return []string{filepath.Join(d, "opencode", "opencode.json"), filepath.Join(d, "opencode", "opencode.jsonc")}
}

// ResolvedModel is the model the local agent is started with.
type ResolvedModel struct {
	// OpenCode is the executable the calls run: the service's verified copy
	// when it has one (OpenCodeCopy), else the configured or found one.
	OpenCode string
	// OpenCodeSource is the configured or found executable; OpenCodeCopy
	// says whether the copy is used and why not.
	OpenCodeSource string
	OpenCodeCopy   OpenCodeCopyUse
	// ID is PROVIDER/MODEL.
	ID             string
	CredentialFile string
	ConfigFile     string
	NativeEndpoint string // endpoint for operator diagnostics; contains no authentication fields
	nativeHome     string
	RelayFile      string
	Timeout        time.Duration
	ReviewMaxCalls int
	// ReviewParallel is the degree of parallelism of the review pairs (0: the
	// default).
	ReviewParallel int
	// ReviewRequestBytes and ReviewOutputTokens are the review request
	// budget (0: the default).
	ReviewRequestBytes int
	ReviewOutputTokens int
	// Effort and Roles are agent.model.effort and agent.model.roles (empty:
	// no effort is sent and every role uses the model-wide settings).
	Effort string
	Roles  map[string]opencode.RoleSetting
	// Explore and ExploreBudget are agent.model.explore and
	// agent.model.explore_budget (off: no call explores).
	Explore       bool
	ExploreBudget explore.Budget
	// Review is the review's comparison options (agent.model.investigation_split
	// and the others; all off by default).
	Review opencode.ReviewOptions
	// ReviewPath is agent.model.review_path as opencode.Config holds it
	// (opencode.NormalReviewPath: excerpt, the default, is "").
	ReviewPath string
	// RecheckStaticOff is agent.model.recheck_static_off.
	RecheckStaticOff bool
	// Login is store or home when the calls use the service account's own
	// OpenCode login (agent.model.opencode_login); "" is the managed mode.
	// DataDir (store) and AccountHome (home) are the directories the calls
	// share.
	Login       string
	DataDir     string
	AccountHome string
	// Source says where the credential comes from (ModelSource*).
	Source string
	// Notice explains a problem that will make model calls fail (for
	// example no API key for the provider); the agent still starts.
	Notice string
	// Offline and CABundle are the configuration's offline mode and CA
	// bundle; model calls follow them (opencode.Config).
	Offline  bool
	CABundle string
}

// Provider is the provider part of ID.
func (m *ResolvedModel) Provider() string {
	p, _, _ := strings.Cut(m.ID, "/")
	return p
}

// Caller is the worker-side call configuration of m.
func (m *ResolvedModel) Caller() opencode.Config {
	return opencode.Config{Executable: m.OpenCode, Model: m.ID, RelayFile: m.RelayFile, CredentialFile: m.CredentialFile, ConfigFile: m.ConfigFile, NativeHome: m.nativeHome, Timeout: m.Timeout,
		Offline: m.Offline, CABundle: m.CABundle, OutputTokens: m.ReviewOutputTokens, RequestBytes: m.ReviewRequestBytes,
		Effort: m.Effort, Roles: m.Roles, Explore: m.Explore, ExploreBudget: m.ExploreBudget, Options: m.Review, ReviewPath: m.ReviewPath, RecheckStaticOff: m.RecheckStaticOff,
		CopyUnused: m.OpenCodeCopy.Unused, Login: m.Login, DataDir: m.DataDir, AccountHome: m.AccountHome}
}

// ResolveModel decides the local agent's model. It returns (nil, nil) when
// no model is configured: no agent.model and no credential file or OpenCode
// API key entry for a provider of DefaultModels. An error means agent.model
// or a credential cannot be used; the caller starts without a model.
//
// Credentials, in order: agent.model.credential_file, <state>/secrets/model.json,
// the OpenCode auth.json entry of type "api" for the provider. The model:
// agent.model.name (PROVIDER/MODEL, or a model name for the credential's
// provider), else the OpenCode config's "model" of that provider, else
// DefaultModels.
func ResolveModel(cfg *Config, layout Layout, env ModelEnv) (*ResolvedModel, error) {
	res, err := resolveModel(cfg, layout, env)
	if err != nil || res == nil {
		return res, err
	}
	// The service runs its verified copy of the executable
	// (docs/OPERATIONS.md#opencode-판-고정); without a copy, the source.
	res.OpenCodeSource = res.OpenCode
	res.OpenCodeCopy = UseOpenCodeCopy(layout, res.OpenCode)
	res.OpenCode = res.OpenCodeCopy.Executable
	return res, nil
}

func resolveModel(cfg *Config, layout Layout, env ModelEnv) (*ResolvedModel, error) {
	m := cfg.Agent.Model
	if m == nil {
		m = &Model{}
	}
	res := &ResolvedModel{RelayFile: m.RelayFile, Timeout: opencode.DefaultTimeout, ReviewMaxCalls: m.ReviewMaxCalls, ReviewParallel: m.ReviewParallel,
		ReviewRequestBytes: m.ReviewRequestBytes, ReviewOutputTokens: m.ReviewOutputTokens, Effort: m.Effort, Roles: m.Roles,
		Explore: m.Explore, Review: m.ReviewOptions(), ReviewPath: opencode.NormalReviewPath(m.ReviewPath), RecheckStaticOff: m.RecheckStaticOff, Offline: cfg.Offline, CABundle: cfg.CABundle}
	if m.ExploreBudget != nil {
		res.ExploreBudget = *m.ExploreBudget
	}
	if m.TimeoutSeconds > 0 {
		res.Timeout = time.Duration(m.TimeoutSeconds) * time.Second
	}
	if m.OpenCodeLogin == executor.LoginStore || m.OpenCodeLogin == executor.LoginHome {
		if err := res.share(m, env); err != nil {
			return nil, err
		}
	}
	if m.ConfigFile != "" {
		return resolveNativeModel(cfg, m, res, layout, env)
	}
	if res.Login != "" {
		return resolveSharedModel(cfg, m, res, env)
	}
	provider, model, _ := strings.Cut(m.Name, "/")
	if !strings.Contains(m.Name, "/") {
		provider, model = "", m.Name
	}
	switch {
	case m.RelayFile != "":
		res.Source = ModelSourceRelay
		if provider == "" {
			provider = executor.GatewayProvider
		}
	case m.CredentialFile != "":
		p, err := credentialProvider(m.CredentialFile)
		if err != nil {
			p = authProvider(m.CredentialFile, provider)
			if p == "" {
				return nil, fmt.Errorf("agent.model.credential_file: %w", err)
			}
		}
		res.CredentialFile, res.Source = m.CredentialFile, ModelSourceConfig
		if provider != "" && provider != p {
			return nil, fmt.Errorf("agent.model.credential_file holds a key for %q, not for the model's provider %q", p, provider)
		}
		provider = p
	default:
		p, err := credentialProvider(layout.ModelSecret())
		switch {
		case err == nil && (provider == "" || provider == p):
			res.CredentialFile, res.Source, provider = layout.ModelSecret(), ModelSourceSecret, p
		case err != nil && !errors.Is(err, fs.ErrNotExist):
			return nil, fmt.Errorf("%s: %w", layout.ModelSecret(), err)
		}
		// Offline, OpenCode's own login is not read: its entries name no
		// endpoint, so they would reach the provider's public one.
		if res.CredentialFile == "" && !cfg.Offline {
			auth := env.OpenCodeAuthFile()
			if found := authProvider(auth, provider); found != "" {
				res.CredentialFile, res.Source, provider = auth, ModelSourceOpenCode, found
			}
		}
	}
	if res.Source == "" {
		if cfg.Agent.Model == nil {
			return nil, nil
		}
		res.Source = ModelSourceNone
	}
	if cfg.Offline {
		switch res.Source {
		case ModelSourceNone:
			return nil, opencode.ErrNativeEndpoint
		case ModelSourceConfig, ModelSourceSecret:
			if !credentialHasEndpoint(res.CredentialFile, provider) {
				return nil, fmt.Errorf("the model key file has no base_url: %w", opencode.ErrNativeEndpoint)
			}
		}
	}
	if provider == "" {
		return nil, errors.New("agent.model.name must be PROVIDER/MODEL when no API key is configured")
	}
	var configErr error
	if model == "" {
		model, configErr = openCodeConfigModel(env.OpenCodeConfigFile(), provider)
	}
	if model == "" {
		model = defaultModel(provider)
	}
	if model == "" {
		if configErr != nil {
			return nil, fmt.Errorf("no default model for provider %q; set agent.model.name (%v)", provider, configErr)
		}
		return nil, fmt.Errorf("no default model for provider %q; set agent.model.name", provider)
	}
	res.ID = provider + "/" + model
	if !executor.ValidOpenCodeModel(res.ID) {
		return nil, fmt.Errorf("model %q is not a PROVIDER/MODEL identifier", res.ID)
	}
	if res.Source == ModelSourceNone && provider != "opencode" {
		res.Notice = fmt.Sprintf("no API key found for provider %q: set %s and run codeye up, or write %s", provider, envVarOf(provider), layout.ModelSecret())
		if note := env.OpenCodeStoreNote(); note != "" {
			res.Notice += "; " + note
		}
	}
	return resolveModelExecutable(m, res, env)
}

// share resolves the directories the calls of a shared login use: the data
// home of store (the setting, else the service account's own) and the home
// of home. The calls check them again when they start.
func (res *ResolvedModel) share(m *Model, env ModelEnv) error {
	res.Login = m.OpenCodeLogin
	dir := env.Home
	if res.Login == executor.LoginStore {
		dir = cmp.Or(m.OpenCodeDataDir, env.OpenCodeDataHome())
	}
	if !filepath.IsAbs(dir) {
		return fmt.Errorf("agent.model.opencode_login %s: %w", res.Login, ErrOpenCodeDataDir)
	}
	if why := executor.CheckShareDir(dir); why != "" {
		return fmt.Errorf("agent.model.opencode_login %s: %w", res.Login, ErrOpenCodeDataDir)
	}
	if res.Login == executor.LoginStore {
		res.DataDir = dir
	} else {
		res.AccountHome = dir
	}
	return nil
}

// resolveSharedModel is the model of a shared login without a configuration
// file: the provider and model come from agent.model.name, else from the
// default model of the service account's own OpenCode configuration.
// OpenCode finds the key; nothing of CODEYE's key lookup applies.
func resolveSharedModel(cfg *Config, m *Model, res *ResolvedModel, env ModelEnv) (*ResolvedModel, error) {
	res.Source = ModelSourceOpenCodeLogin
	if cfg.Offline {
		// The endpoint would be the provider's public one; only a
		// configuration file names an internal one.
		return nil, opencode.ErrNativeEndpoint
	}
	name := m.Name
	if name == "" || !strings.Contains(name, "/") {
		configured, err := opencode.NativeDefaultModel(env.OpenCodeConfigFile())
		if err != nil && name == "" {
			return nil, errors.New("agent.model.name must be PROVIDER/MODEL: the service account's OpenCode configuration names no default model")
		}
		if name == "" {
			name = configured
		} else if provider, _, ok := strings.Cut(configured, "/"); ok {
			name = provider + "/" + name
		}
	}
	if !strings.Contains(name, "/") || !executor.ValidOpenCodeModel(name) || strings.HasPrefix(name, executor.GatewayProvider+"/") {
		return nil, errors.New("agent.model.name must be PROVIDER/MODEL when OpenCode keeps the key")
	}
	res.ID = name
	return resolveModelExecutable(m, res, env)
}

func resolveNativeModel(cfg *Config, m *Model, res *ResolvedModel, layout Layout, env ModelEnv) (*ResolvedModel, error) {
	res.ConfigFile, res.CredentialFile, res.nativeHome = m.ConfigFile, m.CredentialFile, env.Home
	res.Source = ModelSourceOpenCodeConfig
	if res.CredentialFile != "" {
		res.Source = ModelSourceConfig
	}
	if res.Login != "" {
		// OpenCode keeps the key: the file names the endpoint and the model
		// only, and nothing here looks for a key.
		name, selected, err := opencode.NativeSelectionKeyless(res.ConfigFile, m.Name, cfg.Offline, env.Home)
		if err != nil {
			return nil, fmt.Errorf("agent.model.config_file: %w", err)
		}
		res.ID, res.NativeEndpoint, res.Source = name, selected.BaseURL, ModelSourceOpenCodeLogin
		return resolveModelExecutable(m, res, env)
	}
	name, selected, err := opencode.NativeSelection(res.ConfigFile, m.Name, res.CredentialFile, cfg.Offline, env.Home)
	provider, _, _ := strings.Cut(name, "/")
	keyMissing := selected != nil && selected.APIKey == "" || errors.Is(err, opencode.ErrNativeKeyMissing) || errors.Is(err, opencode.ErrNativeEndpoint)
	var ref *opencode.NativeKeyReference
	if errors.As(err, &ref) && ref.APIKey {
		for _, d := range DefaultModels {
			keyMissing = keyMissing || d.Provider == provider && d.EnvVar == ref.Variable
		}
	}
	if keyMissing && res.CredentialFile == "" {
		for _, candidate := range []struct{ path, source string }{
			{layout.ModelSecret(), ModelSourceSecret}, {env.OpenCodeAuthFile(), ModelSourceOpenCode},
		} {
			if _, readErr := opencode.ReadCredential(candidate.path, provider); readErr != nil {
				continue
			}
			resolvedName, p, readErr := opencode.NativeSelection(res.ConfigFile, m.Name, candidate.path, cfg.Offline, env.Home)
			if readErr == nil {
				res.CredentialFile, res.Source = candidate.path, candidate.source
				name, selected, err = resolvedName, p, nil
				break
			}
		}
	}
	if err != nil {
		if note := env.OpenCodeStoreNote(); keyMissing && note != "" {
			return nil, fmt.Errorf("agent.model.config_file: %w (%s)", err, note)
		}
		return nil, fmt.Errorf("agent.model.config_file: %w", err)
	}
	res.ID, res.NativeEndpoint = name, selected.BaseURL
	return resolveModelExecutable(m, res, env)
}

func resolveModelExecutable(m *Model, res *ResolvedModel, env ModelEnv) (*ResolvedModel, error) {
	// A role model is checked against the resolved model: another provider
	// or a second model through the relay is never reached instead.
	if err := res.Caller().ValidSettings(); err != nil {
		return nil, fmt.Errorf("agent.model.%w", err)
	}
	res.OpenCode = m.OpenCode
	if res.OpenCode == "" {
		res.OpenCode = env.FindOpenCode()
	}
	if res.OpenCode == "" {
		return nil, errors.New("OpenCode not found (looked in ~/.opencode/bin and PATH): " + toolfind.Hint("opencode"))
	}
	return res, nil
}

func envVarOf(provider string) string {
	for _, d := range DefaultModels {
		if d.Provider == provider {
			return d.EnvVar
		}
	}
	return "the provider's API key variable"
}

// FindOpenCode looks in OpenCode's install location, then PATH.
func (env ModelEnv) FindOpenCode() string {
	if env.Executable != "" {
		return env.Executable
	}
	if env.Home != "" {
		p := filepath.Join(env.Home, ".opencode", "bin", "opencode")
		if st, err := os.Stat(p); err == nil && st.Mode().IsRegular() && st.Mode().Perm()&0o111 != 0 {
			return p
		}
	}
	if env.LookPath != nil {
		if p, err := env.LookPath("opencode"); err == nil {
			if abs, err := filepath.Abs(p); err == nil {
				return abs
			}
		}
	}
	return ""
}

// credentialProvider reads the provider of a CODEYE model credential and
// checks that the worker will accept the file (the key is not kept).
func credentialProvider(path string) (string, error) {
	if _, err := os.Lstat(path); err != nil {
		return "", err
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", errors.New("cannot read the model credential")
	}
	var c struct {
		Provider string `json:"provider"`
	}
	if json.Unmarshal(raw, &c) != nil || c.Provider == "" {
		return "", errors.New(`the model credential needs "schema_version", "provider" and "api_key"`)
	}
	if _, err := opencode.ReadCredential(path, c.Provider); err != nil {
		return "", errors.New("the model credential is not usable (mode 0600, schema_version \"0.1\", a one-line api_key, an http(s) base_url)")
	}
	return c.Provider, nil
}

// credentialHasEndpoint reports whether the credential at path names its
// endpoint (base_url) for provider.
func credentialHasEndpoint(path, provider string) bool {
	p, err := opencode.ReadCredential(path, provider)
	return err == nil && p.BaseURL != ""
}

// authProvider is the provider whose OpenCode auth.json entry is an API
// key: want itself, or with want empty the first of DefaultModels.
func authProvider(path, want string) string {
	if path == "" {
		return ""
	}
	if want != "" {
		if _, err := opencode.ReadCredential(path, want); err == nil {
			return want
		}
		return ""
	}
	for _, d := range DefaultModels {
		if _, err := opencode.ReadCredential(path, d.Provider); err == nil {
			return d.Provider
		}
	}
	return ""
}

// openCodeConfigModel is the "model" of the user's default OpenCode
// configuration when it belongs to provider. The file is read as the listing
// of registered models reads it (JSONC, a byte order mark, either format); a
// file that exists but cannot be read is an error naming the file (its base
// name), not a reason to look at another one.
func openCodeConfigModel(path, provider string) (string, error) {
	if path == "" {
		return "", nil
	}
	if _, err := os.Stat(path); err != nil {
		return "", nil
	}
	configured, err := opencode.NativeDefaultModel(path)
	if err != nil {
		return "", fmt.Errorf("the OpenCode configuration file %s cannot be read", filepath.Base(path))
	}
	p, name, ok := strings.Cut(configured, "/")
	if !ok || p != provider || !executor.ValidOpenCodeModel(configured) {
		return "", nil
	}
	return name, nil
}

// ModelSetup is what WriteModelSecretFromEnv did.
type ModelSetup struct {
	// Provider and EnvVar are "" when no key variable was set.
	Provider, EnvVar string
	// Changed: the secret file was created or its content replaced.
	Changed bool
}

// WriteModelSecretFromEnv writes <state>/secrets/model.json (0600, in a
// 0700 directory) from the first of OPENAI_API_KEY, ANTHROPIC_API_KEY and
// OPENCODE_API_KEY that is set. An unchanged key leaves the file as it is,
// so its modification time tells when the configuration last changed. The
// key is not returned or printed.
func WriteModelSecretFromEnv(layout Layout, getenv func(string) string) (ModelSetup, error) {
	for _, d := range DefaultModels {
		key := strings.TrimSpace(getenv(d.EnvVar))
		if key == "" {
			continue
		}
		setup := ModelSetup{Provider: d.Provider, EnvVar: d.EnvVar}
		c := opencode.Credential{SchemaVersion: opencode.CredentialSchema, Provider: d.Provider, APIKey: key}
		if !executor.ValidProvider(&executor.ModelProvider{ID: c.Provider, APIKey: c.APIKey}) {
			return setup, fmt.Errorf("%s is not a single-line API key", d.EnvVar)
		}
		data, err := json.Marshal(c)
		if err != nil {
			return setup, err
		}
		data = append(data, '\n')
		if old, err := os.ReadFile(layout.ModelSecret()); err == nil && bytes.Equal(old, data) {
			return setup, nil
		}
		if err := os.MkdirAll(layout.SecretsDir(), 0o700); err != nil {
			return setup, errors.New("cannot create the secrets directory")
		}
		if err := checkPrivateDir(layout.SecretsDir()); err != nil {
			return setup, err
		}
		if err := writePrivate(layout.ModelSecret(), data); err != nil {
			return setup, errors.New("cannot write the model credential")
		}
		setup.Changed = true
		return setup, nil
	}
	return ModelSetup{}, nil
}

// modelProbe is the record of the last probe: the model configuration it
// tested (paths, model ID, credential file time and size) and its result.
type modelProbe struct {
	SchemaVersion string `json:"schema_version"`
	Fingerprint   string `json:"fingerprint"`
	Verified      bool   `json:"verified"`
	Reason        string `json:"reason,omitempty"`
	// ExploreChecked is whether the probe included the tool round trip of a
	// model of an OpenCode configuration file.
	ExploreChecked bool `json:"explore_checked,omitempty"`
	// ProviderStatus and ProviderError are what the model provider answered
	// a probe that failed because of it (opencode.Reply.Provider, A136).
	ProviderStatus int    `json:"provider_status,omitempty"`
	ProviderError  string `json:"provider_error,omitempty"`
}

// ProbeFingerprint identifies selected model inputs without storing credential values.
func (m *ResolvedModel) ProbeFingerprint() string {
	parts := []string{m.ID, m.OpenCode, m.CredentialFile, m.RelayFile}
	if m.Login != "" {
		// Another login (or another directory) is another credential.
		parts = append(parts, "login="+m.Login, m.DataDir, m.AccountHome)
	}
	if st, err := os.Stat(m.CredentialFile); m.CredentialFile != "" && err == nil {
		parts = append(parts, st.ModTime().UTC().Format(time.RFC3339Nano), fmt.Sprint(st.Size()))
	}
	if m.ConfigFile != "" {
		parts = append(parts, m.ConfigFile)
		if st, err := os.Stat(m.ConfigFile); err == nil {
			parts = append(parts, st.ModTime().UTC().Format(time.RFC3339Nano), fmt.Sprint(st.Size()))
		}
	}
	// The probe sends the model-wide effort, and a role model is another
	// model behind the same credential: a change of either asks for a new
	// probe.
	if m.Effort != "" {
		parts = append(parts, "effort="+m.Effort)
	}
	roles := make([]string, 0, len(m.Roles))
	for role, r := range m.Roles {
		if r.Model != "" {
			roles = append(roles, "role_model="+role+"="+r.Model)
		}
	}
	sort.Strings(roles)
	parts = append(parts, roles...)
	// A model of a configuration file whose direct reading is on also gets
	// a tool round trip; turning it on or off asks for a new probe.
	if m.Caller().ProbesExploration() {
		parts = append(parts, "explore")
	}
	return strings.Join(parts, "\x00")
}

// ModelProbeDue reports whether m differs from the configuration of the
// last recorded probe (or no probe was recorded).
func ModelProbeDue(layout Layout, m *ResolvedModel) bool {
	raw, err := os.ReadFile(layout.ModelProbeRecord())
	if err != nil {
		return true
	}
	var p modelProbe
	if json.Unmarshal(raw, &p) != nil || p.Fingerprint != m.ProbeFingerprint() {
		return true
	}
	// A record made without the tool round trip (the admin screen's check,
	// or one cut off) leaves that part due.
	return m.Caller().ProbesExploration() && !p.ExploreChecked
}

// ModelProbeResult is the recorded probe outcome of m's configuration:
// "verified", "failed", or "not_probed" when none matches it.
func ModelProbeResult(layout Layout, m *ResolvedModel) string {
	status, _ := ModelProbeStatus(layout, m)
	return status
}

// ModelProbeStatus includes the adapter's reason for a failed saved probe.
func ModelProbeStatus(layout Layout, m *ResolvedModel) (string, string) {
	status, reason, _ := ModelProbeDetail(layout, m)
	return status, reason
}

// ModelProbeDetail is ModelProbeStatus with what the model provider answered
// a saved probe that failed because of it (nil otherwise).
func ModelProbeDetail(layout Layout, m *ResolvedModel) (string, string, *opencode.ProviderFailure) {
	raw, err := os.ReadFile(layout.ModelProbeRecord())
	var p modelProbe
	if err != nil || json.Unmarshal(raw, &p) != nil || p.Fingerprint != m.ProbeFingerprint() {
		return "not_probed", "", nil
	}
	if p.Verified {
		return "verified", "", nil
	}
	return "failed", p.Reason, probeProvider(p)
}

// probeProvider is the provider detail of a saved failed probe, kept only
// when it has the recorded shape.
func probeProvider(p modelProbe) *opencode.ProviderFailure {
	if !opencode.ProviderReason(p.Reason) {
		return nil
	}
	f := opencode.ProviderFailure{Status: p.ProviderStatus, Error: p.ProviderError}
	if !opencode.ValidProviderStatus(f.Status) {
		f.Status = 0
	}
	if !opencode.ValidProviderError(f.Error) {
		f.Error = ""
	}
	if f == (opencode.ProviderFailure{}) {
		return nil
	}
	return &f
}

// RecordModelProbe stores the outcome of a probe of m.
func RecordModelProbe(layout Layout, m *ResolvedModel, verified bool, reason string) error {
	return RecordModelProbeWith(layout, m.ProbeFingerprint(), verified, reason, true)
}

// RecordModelProbeFor records the inputs captured before the call. A profile
// edited while the provider is responding will still need its own check.
func RecordModelProbeFor(layout Layout, fingerprint string, verified bool, reason string, provider ...*opencode.ProviderFailure) error {
	return RecordModelProbeWith(layout, fingerprint, verified, reason, false, provider...)
}

// RecordModelProbeWith also says whether the probe included the tool round
// trip of a model of an OpenCode configuration file, and keeps what the
// model provider answered a probe that failed because of it (provider; nil
// for any other outcome).
func RecordModelProbeWith(layout Layout, fingerprint string, verified bool, reason string, exploreChecked bool, provider ...*opencode.ProviderFailure) error {
	p := modelProbe{SchemaVersion: recordSchema, Fingerprint: fingerprint, Verified: verified, Reason: reason, ExploreChecked: exploreChecked}
	if len(provider) > 0 && provider[0] != nil && !verified && opencode.ProviderReason(reason) {
		p.ProviderStatus, p.ProviderError = provider[0].Status, provider[0].Error
	}
	data, err := json.Marshal(p)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(layout.RunDir(), 0o700); err != nil {
		return err
	}
	return writePrivate(layout.ModelProbeRecord(), data)
}

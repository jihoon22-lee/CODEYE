package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"

	"github.com/jihoon22-lee/CODEYE/internal/httpapi"
	"github.com/jihoon22-lee/CODEYE/internal/instance"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/opencode"
)

type managedOpenCode struct {
	path     string
	layout   instance.Layout
	offline  bool
	caBundle string
	mutating sync.Mutex
	// detecting keeps one detection at a time: each runs the found
	// executables.
	detecting sync.Mutex
}

func newManagedOpenCode(path, stateDir string, offline bool, caBundle string) *managedOpenCode {
	return &managedOpenCode{path: path, layout: instance.Layout{Root: filepath.Clean(stateDir)}, offline: offline, caBundle: caBundle}
}

func (c *managedOpenCode) load() (*instance.Config, error) {
	cfg, err := instance.LoadForStateDir(c.path, knownTools(), c.layout.Root)
	if err != nil {
		return nil, err
	}
	if cfg.StateDir != c.layout.Root {
		return nil, errors.New("the service state directory changed")
	}
	return cfg, nil
}

// current is the connection's view. listModels fills the registered models
// of the selected configuration file; the setup summary does not need them
// and leaves the file unread.
func (c *managedOpenCode) current(cfg *instance.Config, listModels bool) (httpapi.OpenCodeSettings, *instance.ResolvedModel) {
	view := httpapi.OpenCodeSettings{Editable: true, Models: []opencode.RegisteredModel{}, ModelsSource: httpapi.ModelsSourceNone}
	if m := cfg.Agent.Model; m != nil {
		view.OpenCodeFields = httpapi.OpenCodeFields{Executable: m.OpenCode, ConfigFile: m.ConfigFile, CredentialFile: m.CredentialFile, Model: m.Name,
			OpenCodeLogin: m.OpenCodeLogin, OpenCodeDataDir: m.OpenCodeDataDir}
		view.Effort, view.Roles, view.Explore, view.ExploreBudget = m.Effort, m.Roles, m.Explore, m.ExploreBudget
		view.ReviewOptions = m.ReviewOptions().Names()
		view.ReviewPath = opencode.NormalReviewPath(m.ReviewPath)
		view.RecheckStaticOff = m.RecheckStaticOff
	}
	if view.OpenCodeLogin == "" {
		view.OpenCodeLogin = executor.LoginManaged
	}
	cfg.Offline, cfg.CABundle = c.offline, c.caBundle
	if listModels {
		registeredModels(&view, instanceModelEnv())
	}
	m, err := instance.ResolveModel(cfg, c.layout, instanceModelEnv())
	var keyRef *opencode.NativeKeyReference
	var settingsErr *opencode.SettingsError
	switch {
	case view.Executable != "" && !usableExecutable(view.Executable):
		view.Reason = "opencode_unavailable"
	case errors.As(err, &settingsErr):
		view.Reason, view.SettingsError = opencode.ReasonSettingsInvalid, "agent.model."+settingsErr.Error()
	case errors.Is(err, instance.ErrOpenCodeDataDir):
		view.Reason = "opencode_data_dir_unavailable"
	case errors.Is(err, opencode.ErrNativeEndpoint):
		view.Reason = "model_endpoint_not_configured"
	case errors.Is(err, opencode.ErrNativeKeyMissing), errors.Is(err, opencode.ErrCredentialUnavailable), errors.As(err, &keyRef):
		view.Reason = "model_credential_unavailable"
	case errors.Is(err, opencode.ErrNativeModelInvalid):
		view.Reason = opencode.ReasonModelNameInvalid
	case errors.Is(err, opencode.ErrNativeModelUnset):
		view.Reason = "model_not_configured"
	case err != nil && view.ConfigFile != "":
		view.Reason = "opencode_config_invalid"
	case err != nil && view.CredentialFile != "":
		view.Reason = "model_credential_unavailable"
	case err != nil || m == nil:
		view.Reason = "model_not_configured"
	case m.Notice != "":
		view.Reason = "model_credential_unavailable"
	case !usableExecutable(m.OpenCode):
		view.Reason = "opencode_unavailable"
	default:
		status, reason, provider := instance.ModelProbeDetail(c.layout, m)
		view.Configured, view.EffectiveModel, view.Probe, view.Reason = true, &m.ID, &status, reason
		if provider != nil {
			view.ProviderStatus, view.ProviderError = provider.Status, provider.Error
		}
		return view, m
	}
	return view, nil
}

// registeredModels fills the models the selected OpenCode configuration file
// registers: the saved file, else the service account's own OpenCode
// configuration (opencode.json, else opencode.jsonc, under its XDG config
// directory, which OpenCode 1.x and 2.x both read). Names only.
func registeredModels(view *httpapi.OpenCodeSettings, env instance.ModelEnv) {
	path, source := view.ConfigFile, httpapi.ModelsSourceConfigFile
	if path == "" {
		source = httpapi.ModelsSourceDefaultConfig
		path = env.OpenCodeConfigFile()
		if path == "" {
			return
		}
		if _, err := os.Stat(path); err != nil {
			return
		}
	}
	view.ModelsSource = source
	if source == httpapi.ModelsSourceDefaultConfig {
		// Only a file name that sits in the service account's home is
		// shown in a form that can be pasted back (~/...); a file elsewhere
		// is shown by its base name alone, never an absolute path.
		view.ModelsFile = filepath.Base(path)
		if rel, ok := homeRelative(env.Home, path); ok {
			view.ModelsFile = rel
		}
	}
	models, truncated, err := opencode.ListNativeModels(servicePathOrSelf(path, env.Home))
	if err != nil {
		view.ModelsError = "unreadable"
		return
	}
	view.Models, view.ModelsTruncated = models, truncated
}

// homeRelative is path as "~/..." (slashes on every system, the form the
// settings accept back) when it lies below home. It compares cleaned paths, so
// a home written with a trailing separator still contains its files.
func homeRelative(home, path string) (string, bool) {
	if home == "" {
		return "", false
	}
	rel, err := filepath.Rel(filepath.Clean(home), filepath.Clean(path))
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", false
	}
	return "~/" + filepath.ToSlash(rel), true
}

func servicePathOrSelf(path, home string) string {
	if resolved, err := servicePath(path, home); err == nil && resolved != "" {
		return resolved
	}
	return path
}

func usableExecutable(path string) bool {
	if !filepath.IsAbs(path) {
		return false
	}
	st, err := os.Stat(path)
	if err != nil || !st.Mode().IsRegular() {
		return false
	}
	_, err = exec.LookPath(path)
	return err == nil
}

func (c *managedOpenCode) Get() (httpapi.OpenCodeSettings, error) {
	cfg, err := c.load()
	if err != nil {
		return httpapi.OpenCodeSettings{}, err
	}
	view, _ := c.current(cfg, true)
	return view, nil
}

// Status is Get without the registered-model listing, for the setup summary
// every signed-in user loads.
func (c *managedOpenCode) Status() (httpapi.OpenCodeSettings, error) {
	cfg, err := c.load()
	if err != nil {
		return httpapi.OpenCodeSettings{}, err
	}
	view, _ := c.current(cfg, false)
	return view, nil
}

func servicePath(path, home string) (string, error) {
	if path == "" {
		return "", nil
	}
	if strings.HasPrefix(path, "~/") && filepath.IsAbs(home) {
		path = filepath.Join(home, path[2:])
	}
	if !filepath.IsAbs(path) || strings.ContainsAny(path, "\x00\r\n") {
		return "", httpapi.ErrOpenCodeValidation
	}
	return filepath.Clean(path), nil
}

func (c *managedOpenCode) Save(fields httpapi.OpenCodeFields) (httpapi.OpenCodeSettings, error) {
	if !c.mutating.TryLock() {
		return httpapi.OpenCodeSettings{}, httpapi.ErrOpenCodeBusy
	}
	defer c.mutating.Unlock()
	if m := fields.Model; m != "" && !executor.ValidOpenCodeModel(m) && (strings.Contains(m, "/") || !executor.ValidOpenCodeModel("p/"+m)) {
		return httpapi.OpenCodeSettings{Reason: opencode.ReasonModelNameInvalid}, httpapi.ErrOpenCodeValidation
	}
	home := instanceModelEnv().Home
	login := fields.OpenCodeLogin
	if login == "" {
		login = executor.LoginManaged
	}
	edit := instance.OpenCodeEdit{Model: fields.Model, Login: &login}
	for _, field := range []struct {
		raw  string
		dest *string
	}{
		{fields.Executable, &edit.Executable}, {fields.ConfigFile, &edit.ConfigFile}, {fields.CredentialFile, &edit.CredentialFile},
	} {
		path, err := servicePath(field.raw, home)
		if err != nil {
			return httpapi.OpenCodeSettings{}, err
		}
		*field.dest = path
	}
	dataDir, err := servicePath(fields.OpenCodeDataDir, home)
	if err != nil {
		return httpapi.OpenCodeSettings{}, err
	}
	edit.DataDir = &dataDir
	var view httpapi.OpenCodeSettings
	cfg, err := instance.EditFileChecked(c.path, knownTools(), instance.ConfigEdit{OpenCode: &edit}, func(cfg *instance.Config) error {
		if cfg.StateDir != c.layout.Root {
			return httpapi.ErrOpenCodeValidation
		}
		view, _ = c.current(cfg, true)
		// A configuration file that registers models but names no default is
		// saved without a model so that its registered models can be listed
		// and one chosen.
		listsModels := edit.ConfigFile != "" && edit.Model == "" && view.Reason == "model_not_configured" && len(view.Models) > 0
		if edit.Executable != "" && !usableExecutable(edit.Executable) ||
			(edit.CredentialFile != "" || edit.ConfigFile != "" || login != executor.LoginManaged) && !view.Configured && !listsModels {
			return httpapi.ErrOpenCodeValidation
		}
		return nil
	})
	if err != nil {
		// The instance validator may describe operator-entered values. The
		// HTTP adapter returns only stable reason codes.
		return view, httpapi.ErrOpenCodeValidation
	}
	view, _ = c.current(cfg, true)
	return view, nil
}

func (c *managedOpenCode) Probe(ctx context.Context) (httpapi.OpenCodeSettings, error) {
	if !c.mutating.TryLock() {
		return httpapi.OpenCodeSettings{}, httpapi.ErrOpenCodeBusy
	}
	defer c.mutating.Unlock()
	cfg, err := c.load()
	if err != nil {
		return httpapi.OpenCodeSettings{}, err
	}
	view, model := c.current(cfg, true)
	if model == nil {
		status := httpapi.ProbeFailed
		view.Probe = &status
		return view, nil
	}
	identity := model.ProbeFingerprint()
	// The admin check is the plain request; the tool round trip stays due
	// for the next codeye up or codeye model probe.
	result := probeModelPlain(ctx, model.Caller())
	if err := instance.RecordModelProbeFor(c.layout, identity, result.Verified, result.Reason, result.provider()); err != nil {
		return httpapi.OpenCodeSettings{}, err
	}
	return c.Get()
}

// Detect is what the service account has on this machine for the connection:
// OpenCode executables with their release, the default configuration file
// with its registered models, and whether OpenCode's data directory (a stored
// login) exists. It reads and applies nothing.
func (c *managedOpenCode) Detect(ctx context.Context) (httpapi.OpenCodeDetection, error) {
	if !c.detecting.TryLock() {
		return httpapi.OpenCodeDetection{}, httpapi.ErrOpenCodeBusy
	}
	defer c.detecting.Unlock()
	env := instanceModelEnv()
	out := httpapi.OpenCodeDetection{Executables: []httpapi.DetectedExecutable{}, ConfigFile: httpapi.DetectedConfigFile{Models: []opencode.RegisteredModel{}}}
	for _, f := range instance.FindOpenCode(ctx, env) {
		path := f.Path
		if rel, ok := homeRelative(env.Home, path); ok {
			path = rel
		}
		out.Executables = append(out.Executables, httpapi.DetectedExecutable{Path: path, Version: f.Version, Support: f.Support})
	}
	// The listing of registered models of the default file, as the settings
	// screen reads it while no file is selected.
	var view httpapi.OpenCodeSettings
	registeredModels(&view, env)
	if view.ModelsSource == httpapi.ModelsSourceDefaultConfig {
		cf := &out.ConfigFile
		cf.Exists, cf.ModelsTruncated, cf.ModelsError = true, view.ModelsTruncated, view.ModelsError
		cf.Name = view.ModelsFile[strings.LastIndex(view.ModelsFile, "/")+1:]
		if strings.HasPrefix(view.ModelsFile, "~/") {
			cf.Path = view.ModelsFile
		}
		if view.Models != nil {
			cf.Models = view.Models
		}
	}
	if dir := env.OpenCodeDataHome(); dir != "" {
		if st, err := os.Stat(filepath.Join(dir, "opencode")); err == nil && st.IsDir() {
			out.Login.StoreFound = true
		}
	}
	return out, nil
}

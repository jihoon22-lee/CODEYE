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

func (c *managedOpenCode) current(cfg *instance.Config) (httpapi.OpenCodeSettings, *instance.ResolvedModel) {
	view := httpapi.OpenCodeSettings{Editable: true, Models: []opencode.RegisteredModel{}, ModelsSource: httpapi.ModelsSourceNone}
	if m := cfg.Agent.Model; m != nil {
		view.OpenCodeFields = httpapi.OpenCodeFields{Executable: m.OpenCode, ConfigFile: m.ConfigFile, CredentialFile: m.CredentialFile, Model: m.Name}
		view.Effort, view.Roles, view.Explore, view.ExploreBudget = m.Effort, m.Roles, m.Explore, m.ExploreBudget
		view.ReviewOptions = m.ReviewOptions().Names()
	}
	cfg.Offline, cfg.CABundle = c.offline, c.caBundle
	registeredModels(&view, instanceModelEnv())
	m, err := instance.ResolveModel(cfg, c.layout, instanceModelEnv())
	var keyRef *opencode.NativeKeyReference
	var settingsErr *opencode.SettingsError
	switch {
	case view.Executable != "" && !usableExecutable(view.Executable):
		view.Reason = "opencode_unavailable"
	case errors.As(err, &settingsErr):
		view.Reason, view.SettingsError = opencode.ReasonSettingsInvalid, "agent.model."+settingsErr.Error()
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
		status, reason := instance.ModelProbeStatus(c.layout, m)
		view.Configured, view.EffectiveModel, view.Probe, view.Reason = true, &m.ID, &status, reason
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
		for _, candidate := range env.OpenCodeConfigFiles() {
			if st, err := os.Stat(candidate); err == nil && st.Mode().IsRegular() {
				path = candidate
				break
			}
		}
		if path == "" {
			return
		}
	}
	view.ModelsSource = source
	if source == httpapi.ModelsSourceDefaultConfig {
		view.ModelsFile = path
		if env.Home != "" && strings.HasPrefix(path, env.Home+string(filepath.Separator)) {
			view.ModelsFile = "~" + strings.TrimPrefix(path, env.Home)
		}
	}
	models, err := opencode.ListNativeModels(servicePathOrSelf(path, env.Home))
	if err != nil {
		view.ModelsError = "unreadable"
		return
	}
	view.Models = models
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
	view, _ := c.current(cfg)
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
	edit := instance.OpenCodeEdit{Model: fields.Model}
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
	var view httpapi.OpenCodeSettings
	cfg, err := instance.EditFileChecked(c.path, knownTools(), instance.ConfigEdit{OpenCode: &edit}, func(cfg *instance.Config) error {
		if cfg.StateDir != c.layout.Root {
			return httpapi.ErrOpenCodeValidation
		}
		view, _ = c.current(cfg)
		// A configuration file that registers models but names no default is
		// saved without a model so that its registered models can be listed
		// and one chosen.
		listsModels := edit.ConfigFile != "" && edit.Model == "" && view.Reason == "model_not_configured" && len(view.Models) > 0
		if edit.Executable != "" && !usableExecutable(edit.Executable) ||
			(edit.CredentialFile != "" || edit.ConfigFile != "") && !view.Configured && !listsModels {
			return httpapi.ErrOpenCodeValidation
		}
		return nil
	})
	if err != nil {
		// The instance validator may describe operator-entered values. The
		// HTTP adapter returns only stable reason codes.
		return view, httpapi.ErrOpenCodeValidation
	}
	view, _ = c.current(cfg)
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
	view, model := c.current(cfg)
	if model == nil {
		status := httpapi.ProbeFailed
		view.Probe = &status
		return view, nil
	}
	identity := model.ProbeFingerprint()
	result := probeModel(ctx, model.Caller())
	if err := instance.RecordModelProbeFor(c.layout, identity, result.Verified, result.Reason); err != nil {
		return httpapi.OpenCodeSettings{}, err
	}
	return c.Get()
}

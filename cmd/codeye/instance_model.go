package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/instance"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/explore"
	"github.com/jihoon22-lee/CODEYE/internal/worker/opencode"
	"github.com/jihoon22-lee/CODEYE/internal/worker/review"
	"github.com/jihoon22-lee/CODEYE/internal/workerproto"
)

// instanceModelEnv is what the service reads to find the model besides
// the configuration (tests replace it).
var instanceModelEnv = instance.SystemModelEnv

// modelAgentArgs are the agent's model flags in the service: the model
// resolved from agent.model and the credential files
// (instance.ResolveModel). Which projects' source the model may read is each
// project's choice (--project-analysis-policy). Without a usable model it
// returns no flags; review tasks are then unsupported (model_not_configured)
// and static analysis runs as usual.
func modelAgentArgs(cfg *instance.Config, layout instance.Layout) []string {
	if path := cfg.FilePath(); path != "" {
		args := []string{"--model-instance-config", path}
		if m := cfg.Agent.Model; m != nil {
			args = append(args, budgetArgs(m.ReviewMaxCalls, m.ReviewParallel, m.ReviewRequestBytes, m.ReviewOutputTokens)...)
		}
		return args
	}
	m, err := instance.ResolveModel(cfg, layout, instanceModelEnv())
	if err != nil || m == nil {
		return nil
	}
	return resolvedModelArgs(m)
}

// resolvedModelArgs are the agent's model flags of a resolved model.
func resolvedModelArgs(m *instance.ResolvedModel) []string {
	args := []string{"--opencode", m.OpenCode, "--model", m.ID}
	if m.ConfigFile != "" {
		args = append(args, "--model-config-file", m.ConfigFile)
	}
	switch {
	case m.RelayFile != "":
		args = append(args, "--model-relay-file", m.RelayFile)
	case m.CredentialFile != "":
		args = append(args, "--model-credential-file", m.CredentialFile)
	}
	if m.Timeout != opencode.DefaultTimeout {
		args = append(args, "--model-timeout", m.Timeout.String())
	}
	if m.Effort != "" {
		args = append(args, "--model-effort", m.Effort)
	}
	if len(m.Roles) > 0 {
		// One argv element of JSON; the values were validated with the
		// configuration and carry no credential.
		roles, _ := json.Marshal(m.Roles)
		args = append(args, "--model-roles", string(roles))
	}
	if m.Explore {
		args = append(args, "--model-explore")
	}
	if m.OpenCodeCopy.Unused {
		args = append(args, "--opencode-copy-unused")
	}
	if m.Login != "" {
		args = append(args, "--opencode-login", m.Login)
		if m.DataDir != "" {
			args = append(args, "--opencode-data-dir", m.DataDir)
		}
	}
	if m.ExploreBudget != (explore.Budget{}) {
		budget, _ := json.Marshal(m.ExploreBudget)
		args = append(args, "--model-explore-budget", string(budget))
	}
	for _, name := range m.Review.Names() {
		args = append(args, "--model-"+strings.ReplaceAll(name, "_", "-"))
	}
	if m.ReviewPath != "" {
		args = append(args, "--model-review-path", m.ReviewPath)
	}
	if m.RecheckStaticOff {
		args = append(args, "--model-recheck-static-off")
	}
	return append(args, budgetArgs(m.ReviewMaxCalls, m.ReviewParallel, m.ReviewRequestBytes, m.ReviewOutputTokens)...)
}

// budgetArgs are the agent's review budget flags of the configured values
// (0: the agent's default).
func budgetArgs(maxCalls, parallel, requestBytes, outputTokens int) []string {
	var args []string
	if maxCalls != 0 {
		args = append(args, "--review-max-calls", strconv.Itoa(maxCalls))
	}
	if parallel != 0 {
		args = append(args, "--review-parallel", strconv.Itoa(parallel))
	}
	if requestBytes != 0 {
		args = append(args, "--review-request-bytes", strconv.Itoa(requestBytes))
	}
	if outputTokens != 0 {
		args = append(args, "--review-output-tokens", strconv.Itoa(outputTokens))
	}
	return args
}

func localModelSettings(path, root string, env instance.ModelEnv) *workerproto.ModelSettings {
	return &workerproto.ModelSettings{InstancePath: path, StateDir: root, Home: env.Home,
		Executable: env.FindOpenCode(), OpenCodeConfig: env.OpenCodeConfigFile(), OpenCodeAuth: env.OpenCodeAuthFile(),
		OpenCodeDataHome: env.OpenCodeDataHome()}
}

// A worker serves multiple attempts. Review calls in one attempt share the
// same selection, while a new attempt reads the current atomic config file.
type instanceModelCaller struct {
	settings   *workerproto.ModelSettings
	static     opencode.Config
	offline    bool
	caBundle   string
	mu         sync.Mutex
	scratch    string
	caller     opencode.Config
	protected  []string
	nativePath string
	nativeRefs []string
	// copy is the service's OpenCode copy the attempt's calls run
	// (docs/OPERATIONS.md#opencode-판-고정); nil when they run another
	// executable.
	copy *instance.OpenCodeCopy
	// unusable: the attempt's configuration sets a model (or could not be
	// read) but the model could not be resolved; its calls end
	// model_configuration_unusable, not model_not_configured.
	unusable bool
	// version is the OpenCode release of the attempt's executable, read
	// when its review path is auto (prepareAttempt), and versions the
	// releases read so far by executable path.
	version  string
	versions map[string]string
}

var _ review.Caller = (*instanceModelCaller)(nil)

func (c *instanceModelCaller) Review(ctx context.Context, runner executor.Runner, q opencode.Request) opencode.Reply {
	if c.unusableFor(q.Scratch) {
		return opencode.Reply{Reason: opencode.ReasonConfigurationUnusable, Cleanup: executor.CleanupNotStarted}
	}
	return c.checked(q.Scratch).Review(ctx, runner, q)
}

// unusableFor reports an attempt whose configuration sets a model that could
// not be resolved (prepareAttempt).
func (c *instanceModelCaller) unusableFor(scratch string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return scratch == c.scratch && c.unusable
}

// checked is selected with the service's copy checked again before the
// call: a copy replaced or corrupted during the attempt is not run; that
// call and the attempt's later ones run the executable it was taken from,
// with opencode_copy_unused, as at the attempt's start. The digest is
// remembered for the file's size, change time and inode, so an unchanged
// copy costs a stat.
func (c *instanceModelCaller) checked(scratch string) opencode.Config {
	c.mu.Lock()
	defer c.mu.Unlock()
	if scratch != c.scratch {
		return opencode.Config{}
	}
	if rec := c.copy; rec != nil && c.caller.Executable == rec.Path {
		if err := instance.VerifyOpenCodeCopy(rec); err != nil {
			c.caller.Executable, c.caller.CopyUnused, c.copy = rec.SourcePath, true, nil
		}
	}
	return c.caller
}

// selectedWithCopy is selected with the service's copy when the attempt's
// calls run it (nil otherwise).
func (c *instanceModelCaller) selectedWithCopy(scratch string) (opencode.Config, *instance.OpenCodeCopy) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if scratch != c.scratch {
		return opencode.Config{}, nil
	}
	if rec := c.copy; rec != nil && c.caller.Executable == rec.Path {
		return c.caller, rec
	}
	return c.caller, nil
}

// Exploration answers from the configuration the attempt in scratch selected
// (prepareAttempt), the one its Review calls use; an attempt it did not
// prepare has no model and does not explore.
func (c *instanceModelCaller) Exploration(scratch, role string) (bool, explore.Budget) {
	return c.selected(scratch).Exploration(scratch, role)
}

// ReviewOptions answers from the configuration the attempt in scratch
// selected, as Exploration does; an attempt it did not prepare has every
// option off.
func (c *instanceModelCaller) ReviewOptions(scratch string) opencode.ReviewOptions {
	return c.selected(scratch).ReviewOptions(scratch)
}

var _ review.OptionsCaller = (*instanceModelCaller)(nil)

// selected is the configuration of the attempt in scratch (zero: no model).
func (c *instanceModelCaller) selected(scratch string) opencode.Config {
	c.mu.Lock()
	defer c.mu.Unlock()
	if scratch != c.scratch {
		return opencode.Config{}
	}
	return c.caller
}

func (c *instanceModelCaller) prepareAttempt(scratch string) []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.scratch == scratch {
		return c.protected
	}
	c.scratch, c.caller, c.copy, c.unusable, c.version = scratch, opencode.Config{}, nil, false, ""
	defer c.readVersion()
	c.protected = nil
	if c.settings == nil {
		c.protected = append(c.protected, c.static.ConfigFile, c.static.CredentialFile, c.static.RelayFile)
		c.protected = append(c.protected, sharedLoginPaths(c.static.Login, c.static.DataDir, c.static.AccountHome, c.static.DataDir, "")...)
		c.caller = c.static
		if c.static.ConfigFile != "" {
			if name, _, err := opencode.NativeSelection(c.static.ConfigFile, c.static.Model, c.static.CredentialFile, c.static.Offline, c.static.NativeHome); err == nil {
				c.caller.Model = name
			}
		}
		c.pinNative(c.static.ConfigFile, c.caller.Model, c.static.NativeHome)
		return c.protected
	}
	c.protected = append(c.protected, c.settings.InstancePath)
	cfg, err := instance.LoadForStateDir(c.settings.InstancePath, knownTools(), c.settings.StateDir)
	// OpenCode's own credential store is never an analysis source, and a
	// shared login adds the directories its calls read and write. This is
	// the list of what an analysed project folder may not be or contain; it
	// is separate from the executor's protected roots of a call.
	c.protected = append(c.protected, c.settings.OpenCodeAuth)
	switch {
	case err != nil:
		// The login mode is unknown: protect what any shared mode reads.
		c.protected = append(c.protected, sharedLoginPaths(executor.LoginHome, "", c.settings.Home, c.settings.OpenCodeDataHome, c.settings.OpenCodeConfig)...)
	case cfg.Agent.Model != nil:
		c.protected = append(c.protected, sharedLoginPaths(cfg.Agent.Model.OpenCodeLogin, cfg.Agent.Model.OpenCodeDataDir,
			c.settings.Home, c.settings.OpenCodeDataHome, c.settings.OpenCodeConfig)...)
	}
	if err != nil || filepath.Clean(cfg.StateDir) != c.settings.StateDir {
		c.unusable = true
		c.protected = append(c.protected, c.nativePath)
		c.protected = append(c.protected, c.nativeRefs...)
		return c.protected
	}
	// The running agent's offline and CA policy applies until it is restarted.
	cfg.Offline, cfg.CABundle = c.offline, c.caBundle
	env := instance.ModelEnv{Home: c.settings.Home, Executable: c.settings.Executable,
		ConfigFile: c.settings.OpenCodeConfig, AuthFile: c.settings.OpenCodeAuth, DataHome: c.settings.OpenCodeDataHome}
	if m := cfg.Agent.Model; m != nil {
		c.protected = append(c.protected, m.ConfigFile, m.CredentialFile, m.RelayFile)
	}
	model, err := instance.ResolveModel(cfg, instance.Layout{Root: c.settings.StateDir}, env)
	if err == nil && model != nil {
		c.caller = model.Caller()
		if use := model.OpenCodeCopy; use.Copy != nil && !use.Unused && model.OpenCode == use.Copy.Path {
			c.copy = use.Copy
		}
		c.protected = append(c.protected, model.CredentialFile)
		c.pinNative(model.ConfigFile, model.ID, env.Home)
	} else if m := cfg.Agent.Model; m != nil {
		// A file with registered models and no default is a model not
		// chosen yet, as on the setup page; so is a model entry that only
		// holds budgets.
		set := m.Name != "" || m.ConfigFile != "" || m.CredentialFile != "" || m.RelayFile != "" || m.OpenCodeLogin != ""
		c.unusable = err != nil && set && !errors.Is(err, opencode.ErrNativeModelUnset)
		c.pinNative(m.ConfigFile, m.Name, env.Home)
	} else {
		c.nativePath, c.nativeRefs = "", nil
	}
	return c.protected
}

// readVersion reads the release of the attempt's OpenCode when its review
// path is auto, the default (opencode.DirectReviewChoice needs it): the
// release of the executable the calls use, that is the kept copy's
// recorded release, else the release read from the executable once per
// worker. Called with c.mu held, before the attempt's source is acquired,
// never while a plan is made.
func (c *instanceModelCaller) readVersion() {
	if opencode.NormalReviewPath(c.caller.ReviewPath) != "" || c.caller.Executable == "" {
		return
	}
	if c.copy != nil && c.caller.Executable == c.copy.Path && c.copy.Version != "" {
		c.version = c.copy.Version
		return
	}
	if v, ok := c.versions[c.caller.Executable]; ok {
		c.version = v
		return
	}
	found := readOpenCodeVersions(context.Background(), []string{c.caller.Executable})
	if c.versions == nil {
		c.versions = map[string]string{}
	}
	if len(found) == 1 {
		c.version = found[0].Version
	}
	c.versions[c.caller.Executable] = c.version
}

// readOpenCodeVersions reads releases as the setup page does; tests
// replace it.
var readOpenCodeVersions = instance.DetectOpenCode

// ReviewPath answers from the configuration the attempt in scratch selected
// and its OpenCode release (prepareAttempt): an attempt it did not prepare
// runs the excerpt path.
func (c *instanceModelCaller) ReviewPath(scratch string) opencode.PathChoice {
	c.mu.Lock()
	defer c.mu.Unlock()
	if scratch != c.scratch {
		return opencode.DirectReviewChoice(opencode.Config{ReviewPath: opencode.ReviewPathExcerpt}, "")
	}
	return opencode.DirectReviewChoice(c.caller, c.version)
}

// OpenReviewSession opens a session of the configuration the attempt's
// calls use (checked, as Review).
func (c *instanceModelCaller) OpenReviewSession(runner executor.Runner, scratch, snapshotDigest, role string, protected []string) (review.ReviewSession, error) {
	if c.unusableFor(scratch) {
		return unusableSession{}, nil
	}
	return c.checked(scratch).OpenSession(runner, scratch, snapshotDigest, role, protected)
}

// unusableSession answers every message of an attempt whose configuration
// sets a model that could not be resolved, as Review does.
type unusableSession struct{}

func (unusableSession) Send(context.Context, opencode.Message) opencode.Reply {
	return opencode.Reply{Reason: opencode.ReasonConfigurationUnusable, Cleanup: executor.CleanupNotStarted}
}

func (unusableSession) Close() executor.Cleanup { return executor.CleanupConfirmed }

var _ review.SessionCaller = (*instanceModelCaller)(nil)

// sharedLoginPaths are the places a shared OpenCode login reads and writes,
// which an analysed project must not be or contain: for store the OpenCode
// directory of the data home, for home also the account's OpenCode
// configuration, state and installation directories. Empty for managed.
func sharedLoginPaths(mode, dataDir, home, dataHome, configFile string) []string {
	var out []string
	switch mode {
	case executor.LoginStore:
		if dataDir != "" {
			dataHome = dataDir
		}
		if dataHome != "" {
			out = append(out, filepath.Join(dataHome, "opencode"))
		}
	case executor.LoginHome:
		if dataHome != "" {
			out = append(out, filepath.Join(dataHome, "opencode"))
		}
		if configFile != "" {
			out = append(out, filepath.Dir(configFile))
		}
		if home != "" {
			out = append(out, filepath.Join(home, ".local", "share", "opencode"), filepath.Join(home, ".config", "opencode"),
				filepath.Join(home, ".local", "state", "opencode"), filepath.Join(home, ".cache", "opencode"), filepath.Join(home, ".opencode"))
		}
	}
	return out
}

// servesOneAtATime reports whether the model the attempt in scratch resolved
// (prepareAttempt) is a budget relay, which serves one request at a time.
// An attempt it did not prepare counts as one: the pairs then run in order.
func (c *instanceModelCaller) servesOneAtATime(scratch string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.scratch != scratch || c.caller.RelayFile != ""
}

func (c *instanceModelCaller) pinNative(path, model, home string) {
	if path != c.nativePath {
		c.nativePath, c.nativeRefs = path, nil
	}
	if path == "" {
		return
	}
	digest, paths := opencode.PinNativeConfig(path, model, home)
	if digest == "" {
		c.protected = append(c.protected, c.nativeRefs...)
		c.caller = opencode.Config{}
		return
	}
	c.nativeRefs = paths
	c.protected = append(c.protected, paths...)
	c.caller.NativeConfigDigest = digest
	// A role model of the same file reads its own private files (headers
	// from files); they are protected like the model's own.
	for _, r := range c.caller.Roles {
		if r.Model == "" {
			continue
		}
		if roleDigest, rolePaths := opencode.PinNativeConfig(path, opencode.RoleModel(model, r.Model), home); roleDigest == digest {
			c.nativeRefs = append(c.nativeRefs, rolePaths...)
			c.protected = append(c.protected, rolePaths...)
		}
	}
}

// setupInstanceModel is the model step of `codeye up`: it writes
// <state>/secrets/model.json from OPENAI_API_KEY, ANTHROPIC_API_KEY or
// OPENCODE_API_KEY when one is set, resolves the model like `codeye start`
// and, unless noProbe, probes it once when the model configuration differs
// from the last probe. It prints what it did to out and never prints the
// key. A failed probe is reported and does not stop `up`: static analysis
// runs, and the report says why model review was not performed.
func setupInstanceModel(ctx context.Context, cfg *instance.Config, layout instance.Layout, noProbe bool, out io.Writer) *instance.ResolvedModel {
	return setupInstanceModelBound(ctx, cfg, layout, noProbe, 0, out)
}

// setupInstanceModelBound is setupInstanceModel with a time bound on the check
// (0: the model's own call timeout only). `codeye start` runs under a unit
// start timeout, so it bounds the check; a check the bound cut off is not
// recorded, so that the next `codeye up` makes it again.
func setupInstanceModelBound(ctx context.Context, cfg *instance.Config, layout instance.Layout, noProbe bool, bound time.Duration, out io.Writer) *instance.ResolvedModel {
	// Offline, a key from the environment is for a provider's public endpoint:
	// it is neither stored nor used, and the key file stays as it is.
	var setup instance.ModelSetup
	var err error
	if !cfg.Offline {
		setup, err = instance.WriteModelSecretFromEnv(layout, os.Getenv)
	}
	switch {
	case err != nil:
		fmt.Fprintln(out, "model: cannot store the API key:", err)
	case setup.Changed:
		fmt.Fprintf(out, "model: stored the %s API key from %s in %s (mode 0600)\n", setup.Provider, setup.EnvVar, layout.ModelSecret())
	}
	m, err := instance.ResolveModel(cfg, layout, instanceModelEnv())
	var settingsErr *opencode.SettingsError
	switch {
	case errors.As(err, &settingsErr):
		fmt.Fprintf(out, "model: role settings invalid (%s) - agent.model.%s - model review is skipped, static analysis runs\n", opencode.ReasonSettingsInvalid, settingsErr)
		return nil
	case err != nil:
		fmt.Fprintln(out, "model: not configured -", err, "- model review is skipped, static analysis runs")
		return nil
	case m == nil && cfg.Offline:
		fmt.Fprintf(out, "model: none (offline mode: use an internal endpoint in Admin → OpenCode connection or in base_url in %s) - applies to the next analysis\n", layout.ModelSecret())
		return nil
	case m == nil:
		fmt.Fprintln(out, "model: none (set up Admin → OpenCode connection for the next analysis) - static analysis only")
		if note := instanceModelEnv().OpenCodeStoreNote(); note != "" {
			fmt.Fprintln(out, "model:", note)
		}
		return nil
	}
	fmt.Fprintf(out, "model: %s (key: %s)\n", m.ID, modelSourceText(m, layout))
	if settings := roleSettingsText(m.ID, m.Effort, m.Roles, exploringRoles(m.Caller()), m.Review.Names(), m.Caller().HighEffortKind()); settings != "" {
		fmt.Fprintln(out, "model settings:", settings)
	}
	if m.Notice != "" {
		fmt.Fprintln(out, "model:", m.Notice)
	}
	if noProbe || !instance.ModelProbeDue(layout, m) {
		return m
	}
	probeCtx := ctx
	what := "one check request"
	if m.Caller().ProbesExploration() {
		what += " and one tool round trip (direct reading)"
	}
	if bound > 0 {
		var stop context.CancelFunc
		probeCtx, stop = context.WithTimeout(ctx, bound)
		defer stop()
		fmt.Fprintf(out, "model: sending %s to %s (codeye start waits at most %s; the service starts either way)\n", what, m.ID, probeWaitText(probeCtx, m.Timeout))
	} else {
		fmt.Fprintf(out, "model: sending %s to %s (it may take up to %s; codeye up --no-probe skips it)\n", what, m.ID, probeWaitText(ctx, m.Timeout))
	}
	r := probeModel(probeCtx, m.Caller())
	if bound > 0 && !r.Verified && ctx.Err() == nil && probeCtx.Err() != nil {
		fmt.Fprintf(out, "model: not verified - the check was cut off after %s and is not recorded; codeye up checks again, codeye model probe checks now\n", bound)
		return m
	}
	fmt.Fprint(out, r.text())
	if err := instance.RecordModelProbeWith(layout, m.ProbeFingerprint(), r.Verified, r.Reason, r.exploreChecked(), r.provider()); err != nil {
		fmt.Fprintln(out, "model: cannot record the probe result (the next codeye up probes again):", err)
	}
	return m
}

// probeWaitText is the longest the check request can take: the model's call
// timeout, or the time left before ctx's deadline when that comes first.
func probeWaitText(ctx context.Context, limit time.Duration) string {
	if limit <= 0 {
		limit = opencode.DefaultTimeout
	}
	if dl, ok := ctx.Deadline(); ok {
		if left := time.Until(dl); left < limit {
			limit = left
		}
	}
	limit = limit.Round(time.Second)
	if limit >= time.Minute && limit%time.Minute == 0 {
		return fmt.Sprintf("%d min", int(limit/time.Minute))
	}
	if limit < time.Second {
		limit = time.Second
	}
	return fmt.Sprintf("%d s", int(limit/time.Second))
}

func modelSourceText(m *instance.ResolvedModel, layout instance.Layout) string {
	switch m.Source {
	case instance.ModelSourceSecret:
		return layout.ModelSecret()
	case instance.ModelSourceConfig:
		return "agent.model.credential_file " + m.CredentialFile
	case instance.ModelSourceOpenCode:
		return "OpenCode " + m.CredentialFile
	case instance.ModelSourceOpenCodeConfig:
		return "OpenCode settings in " + m.ConfigFile
	case instance.ModelSourceOpenCodeLogin:
		return "the OpenCode login of the service account (" + m.Login + ")"
	case instance.ModelSourceRelay:
		return "relay " + m.RelayFile
	}
	return "none"
}

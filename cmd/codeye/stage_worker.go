package main

import (
	"context"
	"os"
	"path/filepath"

	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	analyzerpack "github.com/jihoon22-lee/CODEYE/internal/worker/analysis/pack"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/opencode"
	"github.com/jihoon22-lee/CODEYE/internal/worker/space"
	"github.com/jihoon22-lee/CODEYE/internal/worker/stages"
	"github.com/jihoon22-lee/CODEYE/internal/workerproto"
)

// newStagesHandler is the analysis by stages on top of base, the platform's
// own tasks. caller holds the conversations when it is a stages.Model; with
// any other the stages end without a model.
func newStagesHandler(base analysis.Handler, analyzers []analyzerpack.Descriptor, h *workerproto.Hello, caller any) (analysis.Handler, error) {
	model, _ := caller.(stages.Model)
	return stages.New(stages.Config{Base: base, Analyzers: analyzers, Model: model, Spaces: nodeSpaces(h)})
}

// nodeSpaces opens the isolated spaces of an attempt with this node's tools
// and registries. Whether the node can open one is asked for each attempt:
// an administrator may have changed it since the worker started.
func nodeSpaces(h *workerproto.Hello) func(context.Context, stages.SpaceRequest) (stages.Spaces, error) {
	return func(ctx context.Context, r stages.SpaceRequest) (stages.Spaces, error) {
		self, err := os.Executable()
		if err != nil {
			return nil, &space.Refusal{Code: space.ReasonInitFailed, Detail: "no executable"}
		}
		if a := space.Probe(ctx, self); !a.Available {
			return nil, &space.Refusal{Code: a.Reason, Detail: a.Detail}
		}
		cfg := space.Config{Self: self, Workspace: r.Workspace, Dir: r.Dir, Original: r.Original, Secrets: r.Secrets, ProtectedRoots: r.Protected,
			Home: h.AccountHome, Browser: h.BrowserExecutable, Tools: spaceTools(h), Hidden: append(hiddenPaths(h), r.Protected...), Registries: spaceRegistries(h), CABundle: h.CABundle, PostgresDir: packPostgres(),
			TempParent: r.Temp}
		a, err := space.NewAttempt(cfg)
		if err != nil {
			return nil, err
		}
		return stages.NodeSpaces(a), nil
	}
}

// spaceTools are the toolchains the operator configured, then the usual ones
// of the node's tool path.
func spaceTools(h *workerproto.Hello) []string {
	var out []string
	add := func(p string) {
		if p != "" {
			out = append(out, p)
		}
	}
	add(h.GoExecutable)
	for _, name := range []string{"node", "cargo", "java"} {
		add(h.AnalyzerTools[name])
	}
	managers := map[string]string{}
	if h.Dependencies != nil {
		managers = h.Dependencies.PackageManagers
	}
	for _, name := range []string{"npm", "pnpm", "yarn", "python", "uv"} {
		if p := h.TestPackageManagers[name]; p != "" {
			add(p)
			continue
		}
		add(managers[name])
	}
	return append(out, space.FindTools(h.ToolPath)...)
}

// spaceRegistries are the package sources of the dependency tasks. Without
// the operator's settings they are the public ones, and in offline mode none.
func spaceRegistries(h *workerproto.Hello) space.Registries {
	r := space.Registries{Offline: h.Offline}
	if d := h.Dependencies; d != nil {
		r.GoProxy, r.GoSumDB, r.GoPrivate, r.GoNoProxy, r.GoNoSumDB = d.GoProxy, d.GoSumDB, d.GoPrivate, d.GoNoProxy, d.GoNoSumDB
		r.NpmRegistry, r.PipIndexURL, r.MavenRepositoryURL = d.NpmRegistry, d.PipIndexURL, d.MavenRepositoryURL
	}
	return r
}

// hiddenPaths are the service's own places: its state, its settings and the
// files that hold a credential.
func hiddenPaths(h *workerproto.Hello) []string {
	out := []string{h.DataRoot, h.ScratchRoot, h.GoBuildCacheRoot, h.GitCredentialFile, h.ModelConfigFile, h.ModelCredentialFile,
		h.ModelOpenCodeDataDir, h.JavaClasspathCatalog}
	if d := h.Dependencies; d != nil {
		out = append(out, d.CacheRoot, d.AgentStateDir)
	}
	if m := h.ModelSettings; m != nil {
		out = append(out, m.InstancePath, m.StateDir, m.OpenCodeConfig, m.OpenCodeAuth, m.OpenCodeDataHome)
	}
	var kept []string
	for _, p := range out {
		if p != "" {
			kept = append(kept, p)
		}
	}
	return kept
}

// packPostgres is the PostgreSQL of the release pack beside the executable
// ("" when there is none).
func packPostgres() string {
	bin := bundledPostgresDir()
	if bin == "" {
		return ""
	}
	if st, err := os.Stat(filepath.Join(bin, "initdb")); err != nil || !st.Mode().IsRegular() {
		return ""
	}
	return filepath.Dir(bin)
}

var _ stages.Model = (*instanceModelCaller)(nil)

// ToolSessions says why the attempt's model cannot use the platform's tools
// in a conversation ("" when it can), from the configuration the attempt
// selected and the release of its OpenCode (prepareAttempt).
func (c *instanceModelCaller) ToolSessions(scratch string) (reason, rule string) {
	if c.unusableFor(scratch) {
		return opencode.ReasonConfigurationUnusable, ""
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if scratch != c.scratch {
		return opencode.ReasonNotConfigured, ""
	}
	return c.caller.ToolSessions(c.version)
}

// ConnectionDigest uses the same pinned provider as the session.
func (c *instanceModelCaller) ConnectionDigest(scratch string) string {
	return c.checked(scratch).ConnectionDigest()
}

// OpenStageSession opens the conversation of a stage with the configuration
// the attempt selected (checked).
func (c *instanceModelCaller) OpenStageSession(runner executor.Runner, scratch string, protected []string) (stages.Session, error) {
	if c.unusableFor(scratch) {
		return unusableSession{}, nil
	}
	return c.checked(scratch).OpenSession(runner, scratch, protected)
}

package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/worker/explore"
	"github.com/jihoon22-lee/CODEYE/internal/worker/opencode"
	"github.com/jihoon22-lee/CODEYE/internal/workerproto"
)

// The node half of the analysis input key (A97,
// docs/EXECUTION.md#입력이-같은-예약-실행의-생략): everything on this node
// that can change an analysis result, as the worker resolved it for one
// attempt. The worker hashes this document with the job's choices; only the
// digest leaves the node, so paths are fine here and no credential is read.

// toolFacts are the handlers' tool facts of the current registry: the
// effective hello (after a runtime path refresh), the startup probe
// version of every usable analyzer and toolchain, and the unavailable ones.
type toolFacts struct {
	hello       workerproto.Hello
	versions    map[string]string
	unavailable []string
}

// executableIdentity identifies a configured program without running it:
// the resolved file's size and modification time. A tool replaced in place
// while the worker keeps running (so its startup version is stale) changes
// it in the common cases (a new binary, a reinstalled entry script).
type executableIdentity struct {
	Path     string    `json:"path"`
	Resolved string    `json:"resolved,omitempty"`
	Size     int64     `json:"size,omitempty"`
	ModTime  time.Time `json:"mod_time,omitzero"`
	Missing  bool      `json:"missing,omitempty"`
}

func identify(path string) executableIdentity {
	id := executableIdentity{Path: path}
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		id.Missing = true
		return id
	}
	st, err := os.Stat(resolved)
	if err != nil {
		id.Missing = true
		return id
	}
	id.Resolved, id.Size, id.ModTime = resolved, st.Size(), st.ModTime().UTC()
	return id
}

// modelFacts are the effective model settings of an attempt (no credential
// value: only whether one is there).
type modelFacts struct {
	Model              string                          `json:"model"`
	Executable         executableIdentity              `json:"executable"`
	TimeoutSeconds     float64                         `json:"timeout_seconds"`
	Relay              string                          `json:"relay"`
	CredentialPresent  bool                            `json:"credential_present"`
	ConfigFile         string                          `json:"config_file"`
	NativeConfigDigest string                          `json:"native_config_digest"`
	Offline            bool                            `json:"offline"`
	CABundle           string                          `json:"ca_bundle"`
	OutputTokens       int                             `json:"output_tokens"`
	RequestBytes       int                             `json:"request_bytes"`
	Effort             string                          `json:"effort"`
	Roles              map[string]opencode.RoleSetting `json:"roles"`
	Explore            bool                            `json:"explore"`
	ExploreBudget      explore.Budget                  `json:"explore_budget"`
}

func modelFactsOf(c opencode.Config) modelFacts {
	m := modelFacts{Model: c.Model, TimeoutSeconds: c.Timeout.Seconds(), Relay: c.RelayFile, ConfigFile: c.ConfigFile, NativeConfigDigest: c.NativeConfigDigest,
		Offline: c.Offline, CABundle: c.CABundle, OutputTokens: c.OutputTokens, RequestBytes: c.RequestBytes, Effort: c.Effort, Roles: c.Roles,
		Explore: c.Explore, ExploreBudget: c.ExploreBudget}
	if c.Executable != "" {
		m.Executable = identify(c.Executable)
	}
	if c.CredentialFile != "" {
		if st, err := os.Stat(c.CredentialFile); err == nil && st.Size() > 0 {
			m.CredentialPresent = true
		}
	}
	return m
}

var (
	buildOnce   sync.Once
	buildDigest string
	buildErr    error
)

// workerBuild is the SHA-256 of this worker's executable: the analyzers'
// parsers, the review instructions and the report inputs are all compiled
// in, so a new build is a new environment.
func workerBuild() (string, error) {
	buildOnce.Do(func() {
		exe, err := os.Executable()
		if err != nil {
			buildErr = err
			return
		}
		f, err := os.Open(exe)
		if err != nil {
			buildErr = err
			return
		}
		defer f.Close()
		h := sha256.New()
		if _, err := io.Copy(h, f); err != nil {
			buildErr = err
			return
		}
		buildDigest = hex.EncodeToString(h.Sum(nil))
	})
	return buildDigest, buildErr
}

// helloPathsOf lists every program path the hello configures.
func helloPathsOf(h *workerproto.Hello) []string {
	var out []string
	add := func(p string) {
		if p != "" && !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	add(h.GitExecutable)
	add(h.GoExecutable)
	add(h.ModelExecutable)
	for _, p := range h.AnalyzerTools {
		add(p)
	}
	for _, p := range h.TestPackageManagers {
		add(p)
	}
	if d := h.Dependencies; d != nil {
		for _, p := range d.PackageManagers {
			add(p)
		}
	}
	slices.Sort(out)
	return out
}

// attemptEnvironment is workerrun.Config.AttemptEnvironment: the node facts
// of the attempt prepared in scratch.
func (s *workerRuntimePaths) attemptEnvironment(scratch string) (json.RawMessage, error) {
	if s.facts == nil {
		return nil, errors.New("handlers not built")
	}
	build, err := workerBuild()
	if err != nil {
		return nil, err
	}
	h := s.facts.hello
	// Per-worker values that change nothing in a result.
	h.Header, h.WorkerID, h.DataRoot, h.ScratchRoot, h.LeaseMarginSeconds = workerproto.Header{}, "", "", "", 0
	paths := helloPathsOf(&h)
	executables := make([]executableIdentity, 0, len(paths))
	for _, p := range paths {
		executables = append(executables, identify(p))
	}
	var model *modelFacts
	if c, ok := s.caller.(*instanceModelCaller); ok {
		m := modelFactsOf(c.selected(scratch))
		model = &m
	}
	doc := struct {
		WorkerBuild string               `json:"worker_build"`
		Hello       workerproto.Hello    `json:"hello"`
		Versions    map[string]string    `json:"versions"`
		Unavailable []string             `json:"unavailable"`
		Executables []executableIdentity `json:"executables"`
		Model       *modelFacts          `json:"model"`
	}{WorkerBuild: build, Hello: h, Versions: s.facts.versions, Unavailable: s.facts.unavailable, Executables: executables, Model: model}
	return json.Marshal(doc)
}

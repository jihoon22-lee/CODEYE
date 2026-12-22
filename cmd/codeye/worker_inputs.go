package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sync"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/worker/opencode"
	"github.com/jihoon22-lee/CODEYE/internal/workerproto"
)

// The node half of the analysis input key (A97,
// docs/EXECUTION.md#입력이-같은-예약-실행의-생략): everything on this node
// that can change an analysis result, as the worker resolved it for one
// attempt. The worker hashes this document with the job's choices; only the
// digest leaves the node, so paths are fine here. Of the model credential
// only its presence and its routing (provider, base_url, openai_compatible)
// enter, never the key.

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

// maxContentDigestBytes bounds the files hashed by content; a larger one
// counts by its identity.
const maxContentDigestBytes = 64 << 20

// fileFacts is a configuration file's content digest (or its identity when
// it is too large to read each attempt). "" path: not configured.
type fileFacts struct {
	Path     string              `json:"path"`
	SHA256   string              `json:"sha256,omitempty"`
	Identity *executableIdentity `json:"identity,omitempty"`
	Missing  bool                `json:"missing,omitempty"`
}

func fileContent(path string) *fileFacts {
	if path == "" {
		return nil
	}
	f := &fileFacts{Path: path}
	st, err := os.Stat(path)
	if err != nil || !st.Mode().IsRegular() {
		f.Missing = true
		return f
	}
	if st.Size() > maxContentDigestBytes {
		id := identify(path)
		f.Identity = &id
		return f
	}
	b, err := os.ReadFile(path)
	if err != nil {
		f.Missing = true
		return f
	}
	sum := sha256.Sum256(b)
	f.SHA256 = hex.EncodeToString(sum[:])
	return f
}

// modelRoute is where one provider's calls go, from the credential file:
// the routing fields only, never api_key nor anything derived from it.
type modelRoute struct {
	Provider         string `json:"provider"`
	BaseURL          string `json:"base_url,omitempty"`
	OpenAICompatible bool   `json:"openai_compatible,omitempty"`
	Unreadable       bool   `json:"unreadable,omitempty"`
}

// openCodeCopyMarker stands for the service's OpenCode copy in the node
// facts; openCodeCopyFacts says which release it is.
const openCodeCopyMarker = "<opencode-copy>"

type openCodeCopyFacts struct {
	Version string `json:"version"`
	SHA256  string `json:"sha256"`
}

// modelFacts are the effective model settings of an attempt: the whole
// resolved opencode.Config (paths included, no secret is in it) and what
// its files say. NativeConfigDigest already pins the native OpenCode
// configuration and the model behind an alias is in Config.Model.
type modelFacts struct {
	Config            opencode.Config    `json:"config"`
	Executable        executableIdentity `json:"executable"`
	CredentialPresent bool               `json:"credential_present"`
	Route             *modelRoute        `json:"route,omitempty"`
	CABundle          *fileFacts         `json:"ca_bundle,omitempty"`
}

// modelConfigFields says how modelFacts covers every field of
// opencode.Config; all are hashed in Config, and a file field also by what
// the file says. A field added to the config fails
// TestModelConfigFieldsDecided until it is listed here.
var modelConfigFields = map[string]string{
	"Executable":         "kept; identity in executable",
	"Model":              "kept; the native selection already resolved an alias",
	"Timeout":            "kept",
	"RelayFile":          "never set",
	"OutputTokens":       "never set",
	"RequestBytes":       "never set",
	"Roles":              "never set",
	"Explore":            "never set",
	"ExploreBudget":      "never set",
	"Options":            "never set",
	"ReviewPath":         "never set",
	"RecheckStaticOff":   "never set",
	"CredentialFile":     "kept; presence and routing in credential_present and route",
	"ConfigFile":         "kept; pinned by NativeConfigDigest",
	"NativeHome":         "kept",
	"NativeConfigDigest": "kept",
	"Offline":            "kept",
	"CABundle":           "kept; content digest in ca_bundle",
	"Effort":             "kept",
	"CopyUnused":         "kept; which executable ran is in executable",
	"Login":              "kept; the login the calls used decides what OpenCode reads, and its state is outside the digest",
	"DataDir":            "kept as a path; the login's content is not hashed (a stored key is never read here)",
	"AccountHome":        "kept as a path; the account's OpenCode files are not hashed",
	"stepLimit":          "unexported and set by tests only; the service always runs opencode.SessionStepLimit",
}

func modelFactsOf(c opencode.Config) modelFacts {
	m := modelFacts{Config: c, CABundle: fileContent(c.CABundle)}
	if c.Executable != "" {
		m.Executable = identify(c.Executable)
	}
	if c.CredentialFile != "" {
		if st, err := os.Stat(c.CredentialFile); err == nil && st.Size() > 0 {
			m.CredentialPresent = true
		}
		if p := c.Provider(); p != "" {
			m.Route = &modelRoute{Provider: p}
			if got, err := opencode.ReadCredential(c.CredentialFile, p); err != nil {
				m.Route.Unreadable = true
			} else {
				m.Route.BaseURL, m.Route.OpenAICompatible = got.BaseURL, got.OpenAICompatible
			}
		}
	}
	return m
}

var (
	buildOnce   sync.Once
	buildDigest string
	buildErr    error
)

// buildImage is the file of the running program: /proc/self/exe on Linux
// is the image the process runs even after the file on disk was replaced;
// elsewhere the executable path, read at start (primeWorkerBuild).
func buildImage() (string, error) {
	if runtime.GOOS == "linux" {
		return "/proc/self/exe", nil
	}
	return os.Executable()
}

// workerBuild is the SHA-256 of this worker's executable: the analyzers'
// parsers, the analysis guide and the report inputs are all compiled
// in, so a new build is a new environment. It is computed once, when the
// worker starts (primeWorkerBuild), so a binary replaced on disk later is
// not taken for the running one.
func workerBuild() (string, error) {
	buildOnce.Do(func() {
		path, err := buildImage()
		if err != nil {
			buildErr = err
			return
		}
		f, err := os.Open(path)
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

// primeWorkerBuild hashes the worker's own build at process start.
func primeWorkerBuild() { _, _ = workerBuild() }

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
	add(h.BrowserExecutable)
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

// helloFields says, for every field of workerproto.Hello, how the
// environment document treats it. "kept": hashed as the hello carries it.
// Anything else is the reason the value is left out or replaced. A field
// added to the hello fails TestHelloFieldsDecided until it is listed here.
var helloFields = map[string]string{
	"Header":                   "per-message envelope",
	"WorkerID":                 "per worker",
	"DataRoot":                 "per worker directory",
	"ScratchRoot":              "per worker directory",
	"TestTempRoot":             "per worker directory",
	"LeaseMarginSeconds":       "lease timing, not a result",
	"ModelExecutable":          "kept; its identity is in executables",
	"AnalyzerSlots":            "kept",
	"ModelName":                "kept",
	"ModelCredentialFile":      "kept; the resolved model facts read its routing",
	"ModelConfigFile":          "kept; the resolved model facts pin it",
	"ModelSettings":            "kept; the resolved model facts read the instance",
	"ModelTimeoutSeconds":      "kept",
	"ModelEffort":              "kept",
	"ModelCopyUnused":          "kept; which executable ran is in the model facts",
	"ModelOpenCodeLogin":       "kept; in the model facts' config",
	"ModelOpenCodeDataDir":     "kept; in the model facts' config",
	"ModelOpenCodeHome":        "kept; in the model facts' config",
	"RetiredHello":             "left out: read from an earlier agent and used for nothing",
	"GitCredentialFile":        "kept; a token decides access, not results",
	"Protocol":                 "kept",
	"Limits":                   "kept",
	"GitExecutable":            "kept; identity in executables",
	"GoExecutable":             "kept; identity in executables",
	"GoModCache":               "kept as a path; a cache of modules pinned by go.sum, so its content is not hashed. Only which of the versions the snapshot's go.sum files name it holds enters the digest, as the worker's offline module facts (A112)",
	"GoBuildCacheRoot":         "left out: a cache keyed by every input of the tools, measured to give the same results warm and cold (A105)",
	"ReclaimCache":             "left out: whether the agent can free build caches for a dependency fetch; the fetch records what it got (A105)",
	"AnalyzerTools":            "kept; identities in executables",
	"TestPackageManagers":      "kept; identities in executables",
	"Tests":                    "kept as paths; the Maven and Gradle homes are download caches, their content is not hashed (a test result that is not passed keeps no basis)",
	"BrowserExecutable":        "kept; identity in executables",
	"AccountHome":              "kept as a path; the same for every worker of the service account, what lies in it is not hashed",
	"ToolPath":                 "kept as a path list; the Rust pack's linker and the Go analyzers' cgo compilers are searched there (a cgo result is never a skip basis, A179)",
	"JavaClasspathCatalog":     "kept; its content digest is in files",
	"AdvertiseWithoutBaseline": "kept",
	"Offline":                  "kept",
	"CABundle":                 "kept; its content digest is in files",
	"Dependencies":             "kept; the cache root is a download cache, its content is not hashed",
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
	var model *modelFacts
	var keptCopy *openCodeCopyFacts
	if c, ok := s.caller.(*instanceModelCaller); ok {
		cfg, rec := c.selectedWithCopy(scratch)
		m := modelFactsOf(cfg)
		if rec != nil {
			// The service's copy counts by its release and SHA-256, not by
			// where it lies or when it was written: a refresh that takes the
			// same bytes again must not make every scheduled run analyse.
			m.Config.Executable, m.Executable = openCodeCopyMarker, executableIdentity{Path: openCodeCopyMarker}
			if h.ModelExecutable == rec.Path {
				h.ModelExecutable = openCodeCopyMarker
			}
			keptCopy = &openCodeCopyFacts{Version: rec.Version, SHA256: rec.SHA256}
		}
		model = &m
	}
	// Per-worker values that change nothing in a result (helloFields).
	h.Header, h.WorkerID, h.DataRoot, h.ScratchRoot, h.TestTempRoot, h.LeaseMarginSeconds = workerproto.Header{}, "", "", "", "", 0
	h.RetiredHello = workerproto.RetiredHello{}
	// The build cache never changes a result (helloFields).
	h.GoBuildCacheRoot, h.ReclaimCache = "", false
	paths := helloPathsOf(&h)
	executables := make([]executableIdentity, 0, len(paths))
	for _, p := range paths {
		if p == openCodeCopyMarker {
			continue
		}
		executables = append(executables, identify(p))
	}
	files := map[string]*fileFacts{}
	if f := fileContent(h.JavaClasspathCatalog); f != nil {
		files["java_classpath_catalog"] = f
	}
	if f := fileContent(h.CABundle); f != nil {
		files["ca_bundle"] = f
	}
	doc := struct {
		WorkerBuild string                `json:"worker_build"`
		Hello       workerproto.Hello     `json:"hello"`
		Versions    map[string]string     `json:"versions"`
		Unavailable []string              `json:"unavailable"`
		Executables []executableIdentity  `json:"executables"`
		Files       map[string]*fileFacts `json:"files"`
		Model       *modelFacts           `json:"model"`
		OpenCode    *openCodeCopyFacts    `json:"opencode_copy,omitempty"`
	}{WorkerBuild: build, Hello: h, Versions: s.facts.versions, Unavailable: s.facts.unavailable, Executables: executables, Files: files, Model: model, OpenCode: keptCopy}
	return json.Marshal(doc)
}

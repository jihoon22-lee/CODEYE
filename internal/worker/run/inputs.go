package run

import (
	"encoding/json"
	"errors"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/nodeproto"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/govet"
	"github.com/jihoon22-lee/CODEYE/internal/worker/source"
	"github.com/jihoon22-lee/CODEYE/internal/workerproto"
)

// Analysis inputs (A97, docs/EXECUTION.md#입력이-같은-예약-실행의-생략).
// After acquiring the source and before fixing the snapshot the worker
// reports two digests: what the source holds and everything on this node
// that can change the result. The controller decides whether the run
// analyses; a scheduled run whose inputs equal its schedule's previous run
// ends skipped without a snapshot, task or report.

// jobFields says, for every field of workerproto.Job, how the environment
// digest treats it: "kept" is hashed as the job carries it, anything else
// is why the value is left out. A field added to the job fails
// TestJobFieldsDecided until it is listed here.
var jobFields = map[string]string{
	"AllowModelReview":       "kept",
	"AllowRepositoryCode":    "kept",
	"AllowDependencyFetch":   "kept",
	"ModelReviewWithheld":    "kept",
	"RepositoryCodeWithheld": "kept",
	"RepositoryCodeFromFork": "kept",
	"Header":                 "per-message envelope",
	"Attempt":                "per attempt",
	"Profile":                "kept",
	"Scope":                  "kept",
	"Resources":              "the claim's reservation, not a result",
	"Source":                 "kept, except its protected directories (a guard that refuses a folder, not a result) and its credential kind and file (a token decides access, not results)",
	"Snapshot":               "a pinned rerun is never skipped",
	"RunVersion":             "per claim",
	"PullRequest":            "kept",
	"SourceExcerptEditions":  "kept",
	"ProjectID":              "names the node's build cache of the project, not a result (A105)",
	"Revision":               "kept",
	"StageProgress":          "how the run's progress is told, not a result (A219)",
	"GoBuildCacheRefused":    "whether the node lets the attempt use the project build cache, not a result (A105)",

	// Absent while off, so the digest of every other job stays as it was.
	"IgnoreRepositorySettings": "kept",
	"RepositorySettings":       "kept",
	"ToolSettings":             "kept",
	"ToolOptions":              "kept",
	"LimitStops":               "kept",
	"ExcludedModules":          "kept",
}

// jobInputs is the job without its per-attempt and per-claim fields
// (jobFields).
func jobInputs(job *workerproto.Job) workerproto.Job {
	j := *job
	j.Header, j.Attempt, j.Resources, j.Snapshot, j.RunVersion = workerproto.Header{}, workerproto.AttemptRef{}, nil, nil, 0
	j.Source.ProtectedDirs = nil
	j.Source.CredentialKind, j.Source.CredentialFile = "", ""
	j.ProjectID, j.GoBuildCacheRefused = "", ""
	j.StageProgress = false
	if len(j.Scope) == 0 {
		j.Scope = json.RawMessage("null")
	}
	return j
}

// environmentDigest is the SHA-256 of the canonical JSON of the node's
// facts (env, from Config.AttemptEnvironment), the job's choices and the
// offline module facts of the snapshot's Go modules (goModules).
func environmentDigest(env json.RawMessage, job *workerproto.Job, goModules []govet.OfflineModuleFacts) (string, error) {
	if len(env) == 0 {
		return "", errors.New("no environment facts")
	}
	if goModules == nil {
		goModules = []govet.OfflineModuleFacts{}
	}
	doc := struct {
		Version   int                        `json:"version"`
		Node      json.RawMessage            `json:"node"`
		Job       workerproto.Job            `json:"job"`
		GoModules []govet.OfflineModuleFacts `json:"go_modules"`
	}{Version: 3, Node: env, Job: jobInputs(job), GoModules: goModules}
	encoded, err := json.Marshal(doc)
	if err != nil {
		return "", err
	}
	canonical, err := domain.CanonicalJSON(encoded)
	if err != nil {
		return "", err
	}
	return domain.Digest(canonical), nil
}

// goModuleFacts are the offline module facts of the attempt's Go modules
// (docs/analyzers/dependencies.md#받기를-끈-노드의-없는-모듈): which module versions
// each module's go.sum names the node's operator module cache holds. The
// Go analyzers compare their module's digest after a run before they call a
// missing module a property of the node.
func (w *worker) goModuleFacts(a *attempt) ([]govet.OfflineModuleFacts, map[string]string, error) {
	var scope domain.Scope
	if len(a.job.Scope) > 0 {
		if err := json.Unmarshal(a.job.Scope, &scope); err != nil {
			return nil, nil, err
		}
	}
	cache := ""
	if w.hello != nil {
		cache = w.hello.GoModCache
	}
	facts, err := govet.AttemptModuleFacts(a.snapshot, scope, cache)
	if err != nil {
		return nil, nil, err
	}
	digests := make(map[string]string, len(facts))
	for _, f := range facts {
		d, err := f.Digest()
		if err != nil {
			return nil, nil, err
		}
		digests[f.Module] = d
	}
	return facts, digests, nil
}

// identifyInputs reports the attempt's inputs and returns whether the
// controller decided to skip. Any missing fact (no environment hook, an
// error computing a digest) sends nothing, and any failed request (a
// controller that predates the event answers invalid) analyses: a run is
// never skipped on missing information. A lost lease cancels the attempt in
// request, so the next step fails as usual.
func (w *worker) identifyInputs(a *attempt) bool {
	if w.cfg.AttemptEnvironment == nil {
		return false
	}
	src, err := source.ContentDigest(a.snapshot.Manifest)
	if err != nil {
		return false
	}
	env, err := w.cfg.AttemptEnvironment(a.scratch)
	if err != nil {
		w.log("warn", "inputs_unidentified", "")
		return false
	}
	goModules, goDigests, err := w.goModuleFacts(a)
	if err != nil {
		// The cause code (govet.FactsError) tells the operator why this
		// project's runs analyse every time.
		cause := "go_module_facts"
		var fe *govet.FactsError
		if errors.As(err, &fe) {
			cause += ":" + fe.Code + " module " + fe.Module
		}
		w.log("warn", "inputs_unidentified", cause)
		return false
	}
	digest, err := environmentDigest(env, a.job, goModules)
	if err != nil {
		w.log("warn", "inputs_unidentified", "")
		return false
	}
	resp, err := w.event(a, nodeproto.EventInputsIdentified, nodeproto.InputsIdentifiedPayload{SourceDigest: src, EnvironmentDigest: digest}, "")
	if err != nil {
		return false
	}
	// Only facts the controller recorded with the key let an analyzer call a
	// missing module the node's.
	a.goModuleFacts = goDigests
	return resp.InputsDecision != nil && *resp.InputsDecision == nodeproto.InputsSkip
}

package run

import (
	"encoding/json"
	"errors"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/nodeproto"
	"github.com/jihoon22-lee/CODEYE/internal/worker/source"
	"github.com/jihoon22-lee/CODEYE/internal/workerproto"
)

// Analysis inputs (A97, docs/EXECUTION.md#입력이-같은-예약-실행의-생략).
// After acquiring the source and before fixing the snapshot the worker
// reports two digests: what the source holds and everything on this node
// that can change the result. The controller decides whether the run
// analyses; a scheduled run whose inputs equal its schedule's previous run
// ends skipped without a snapshot, task or report.

// jobInputs are the job's analysis choices that enter the environment
// digest. The source location is hashed, never sent.
type jobInputs struct {
	Profile                string                 `json:"profile"`
	Scope                  json.RawMessage        `json:"scope"`
	AllowModelReview       bool                   `json:"allow_model_review"`
	AllowRepositoryCode    bool                   `json:"allow_repository_code"`
	AllowDependencyFetch   bool                   `json:"allow_dependency_fetch"`
	ModelReviewWithheld    bool                   `json:"model_review_withheld"`
	RepositoryCodeWithheld bool                   `json:"repository_code_withheld"`
	SourceKind             string                 `json:"source_kind"`
	SourceRoot             string                 `json:"source_root"`
	SourcePath             string                 `json:"source_path"`
	Repository             string                 `json:"repository"`
	Branch                 string                 `json:"branch"`
	PullRequest            *domain.PullRequestJob `json:"pull_request"`
	SourceExcerptEditions  []string               `json:"source_excerpt_editions"`
}

// environmentDigest is the SHA-256 of the canonical JSON of the node's
// facts (env, from Config.AttemptEnvironment) and the job's choices.
func environmentDigest(env json.RawMessage, job *workerproto.Job) (string, error) {
	if len(env) == 0 {
		return "", errors.New("no environment facts")
	}
	scope := job.Scope
	if len(scope) == 0 {
		scope = json.RawMessage("null")
	}
	doc := struct {
		Version int             `json:"version"`
		Node    json.RawMessage `json:"node"`
		Job     jobInputs       `json:"job"`
	}{Version: 1, Node: env, Job: jobInputs{Profile: job.Profile, Scope: scope, AllowModelReview: job.AllowModelReview, AllowRepositoryCode: job.AllowRepositoryCode,
		AllowDependencyFetch: job.AllowDependencyFetch, ModelReviewWithheld: job.ModelReviewWithheld, RepositoryCodeWithheld: job.RepositoryCodeWithheld,
		SourceKind: job.Source.Kind, SourceRoot: job.Source.ApprovedRoot, SourcePath: job.Source.RelativePath, Repository: job.Source.RepositoryURL,
		Branch: job.Source.Branch, PullRequest: job.PullRequest, SourceExcerptEditions: job.SourceExcerptEditions}}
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
	digest, err := environmentDigest(env, a.job)
	if err != nil {
		w.log("warn", "inputs_unidentified", "")
		return false
	}
	resp, err := w.event(a, nodeproto.EventInputsIdentified, nodeproto.InputsIdentifiedPayload{SourceDigest: src, EnvironmentDigest: digest}, "")
	if err != nil {
		return false
	}
	return resp.InputsDecision != nil && *resp.InputsDecision == nodeproto.InputsSkip
}

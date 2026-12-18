package review

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/discovery"
	"github.com/jihoon22-lee/CODEYE/internal/worker/opencode"
	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
)

// defaultChoice is the node's choice for a configuration without
// review_path (auto, the default) whose key file was verified, on version.
func defaultChoice(t *testing.T, version string) opencode.PathChoice {
	t.Helper()
	key := filepath.Join(t.TempDir(), "key.json")
	body := `{"schema_version":"0.1","provider":"openai","api_key":"` + "fake-key-" + "0123456789" + `"}`
	if err := os.WriteFile(key, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return opencode.DirectReviewChoice(opencode.Config{Model: "openai/gpt-x", CredentialFile: key}, version)
}

func plannedKeys(t *testing.T, j analysis.Job, c Caller) []string {
	t.Helper()
	h, err := discovery.Wrap(Handler{Static: vetStub{obs: gatewayObservation}, Caller: c}, discovery.Config{Observer: discovery.StaticObserver{Versions: map[string]string{"go": "1.27.4"}}})
	if err != nil {
		t.Fatal(err)
	}
	plan, err := h.Plan(WithAttemptSourceIndex(t.Context(), j), j)
	if err != nil {
		t.Fatal(err)
	}
	var keys []string
	for _, task := range plan {
		keys = append(keys, task.Key)
	}
	return keys
}

func hasSessions(keys []string) bool {
	return slices.ContainsFunc(keys, func(k string) bool { return strings.HasPrefix(k, record.TaskSessionPrefix) })
}

// TC-1577: with the default setting the plan holds the direct path's
// sessions (and the static recheck slots) on OpenCode 2.x with a verified
// provider; an explicit excerpt, OpenCode 1.x and an unknown release plan
// the excerpt path's roles, and auto's roles say why; a pull request's run
// keeps the excerpt path under auto with review_path_pull_request, while a
// configured direct path stays direct.
func TestDefaultReviewPathPlans(t *testing.T) {
	j := modulesJob(t, nil)
	def := defaultChoice(t, "2.4.5")
	if def.Setting != opencode.ReviewPathAuto || !def.Direct() {
		t.Fatalf("default choice %+v", def)
	}
	keys := plannedKeys(t, j, &pathScripted{choice: def})
	if !hasSessions(keys) || !slices.Contains(keys, record.TaskRecheckPrefix+record.StaticRecheckSlot(0)) || slices.Contains(keys, "review.investigate") {
		t.Fatalf("default plan %v", keys)
	}
	for name, choice := range map[string]opencode.PathChoice{
		"explicit excerpt": opencode.DirectReviewChoice(opencode.Config{ReviewPath: opencode.ReviewPathExcerpt, Model: "openai/gpt-x"}, "2.4.5"),
		"OpenCode 1.x":     defaultChoice(t, "1.19.5"),
		"release unknown":  defaultChoice(t, ""),
	} {
		keys := plannedKeys(t, j, &pathScripted{choice: choice})
		if hasSessions(keys) || !slices.Contains(keys, "review.investigate") {
			t.Fatalf("%s planned %v", name, keys)
		}
	}
	for version, reason := range map[string]string{"1.19.5": opencode.ReasonPathOpenCodeUnsupported, "": opencode.ReasonPathOpenCodeUnknown} {
		job := j
		job.Scratch = t.TempDir()
		runRole(t, job, vetStub{obs: gatewayObservation}, &pathScripted{scriptedCaller: scriptedCaller{script: validScript(t)}, choice: defaultChoice(t, version)}, "1.27.4")
		if lims := investigateLimitations(t, job); !slices.Contains(lims, reason) {
			t.Fatalf("release %q: investigate limitations %v", version, lims)
		}
	}
	pr := j
	pr.PullRequest = &domain.PullRequestJob{Number: 7, BaseSHA: strings.Repeat("a", 40), HeadSHA: strings.Repeat("b", 40), Changed: []string{"gateway.go"}}
	if keys := plannedKeys(t, pr, &pathScripted{choice: def}); hasSessions(keys) || !slices.Contains(keys, "review.investigate") {
		t.Fatalf("pull request under auto planned %v", keys)
	}
	if got, _ := (Handler{Caller: &pathScripted{choice: def}}).pathChoice(pr); got.Reason != opencode.ReasonPathPullRequest || got.Direct() {
		t.Fatalf("pull request choice %+v", got)
	}
	pr.Scratch = t.TempDir()
	runRole(t, pr, vetStub{obs: gatewayObservation}, &pathScripted{scriptedCaller: scriptedCaller{script: validScript(t)}, choice: def}, "1.27.4")
	if lims := investigateLimitations(t, pr); !slices.Contains(lims, opencode.ReasonPathPullRequest) {
		t.Fatalf("pull request: investigate limitations %v", lims)
	}
	if keys := plannedKeys(t, pr, &pathScripted{choice: directChoice}); !hasSessions(keys) {
		t.Fatalf("pull request under direct planned %v", keys)
	}
}

func investigateLimitations(t *testing.T, j analysis.Job) []string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(j.Scratch, "review.investigate.json"))
	if err != nil {
		t.Fatal(err)
	}
	var r record.Record
	if err := json.Unmarshal(b, &r); err != nil {
		t.Fatal(err)
	}
	return r.Limitations
}

// TC-1579: a run planned on the excerpt path before the upgrade (the old
// default) and resumed after it, when auto now chooses the direct path,
// runs the roles it planned and its records say the path changed
// (review_path_changed), not that no session could read anything. The
// other way round, a session planned on the direct path finds the excerpt
// path now and fails with review_path_changed.
func TestUpgradeResumeKeepsThePlannedPath(t *testing.T) {
	j := modulesJob(t, nil)
	j.Scratch = t.TempDir()
	c := &pathScripted{scriptedCaller: scriptedCaller{script: validScript(t)},
		choice: opencode.DirectReviewChoice(opencode.Config{ReviewPath: opencode.ReviewPathExcerpt}, "2.4.5")}
	h, err := discovery.Wrap(Handler{Static: vetStub{obs: gatewayObservation}, Caller: c}, discovery.Config{Observer: discovery.StaticObserver{Versions: map[string]string{"go": "1.27.4"}}})
	if err != nil {
		t.Fatal(err)
	}
	ctx := WithAttemptSourceIndex(t.Context(), j)
	plan, err := h.Plan(ctx, j)
	if err != nil {
		t.Fatal(err)
	}
	c.choice = defaultChoice(t, "2.4.5")
	for _, task := range plan {
		h.Run(ctx, j, task, nil)
	}
	lims := investigateLimitations(t, j)
	if !slices.Contains(lims, reasonReviewPathChanged) || slices.Contains(lims, reasonPathNoSession) {
		t.Fatalf("resumed roles' limitations %v", lims)
	}
	// Planned with sessions, resumed on the excerpt path.
	k := modulesJob(t, nil)
	k.Scratch = t.TempDir()
	s := &pathScripted{choice: defaultChoice(t, "2.4.5")}
	sh, err := discovery.Wrap(Handler{Static: vetStub{obs: gatewayObservation}, Caller: s}, discovery.Config{Observer: discovery.StaticObserver{Versions: map[string]string{"go": "1.27.4"}}})
	if err != nil {
		t.Fatal(err)
	}
	kctx := WithAttemptSourceIndex(t.Context(), k)
	plan, err = sh.Plan(kctx, k)
	if err != nil {
		t.Fatal(err)
	}
	s.choice = opencode.DirectReviewChoice(opencode.Config{ReviewPath: opencode.ReviewPathExcerpt}, "2.4.5")
	for _, task := range plan {
		if task.Key == record.TaskSessionPrefix+record.SessionSlot(0) {
			if r := sh.Run(kctx, k, task, nil); r.Status != domain.TaskFailed || r.Reason != reasonReviewPathChanged {
				t.Fatalf("session after the change: %+v", r)
			}
			return
		}
	}
	t.Fatal("no session planned")
}

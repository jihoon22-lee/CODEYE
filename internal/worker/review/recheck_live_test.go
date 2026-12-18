package review

import (
	"context"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/explore"
	"github.com/jihoon22-lee/CODEYE/internal/worker/opencode"
	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
	"github.com/jihoon22-lee/CODEYE/internal/worker/source"
)

// liveCaller runs the direct path's sessions on a real OpenCode
// configuration-file model.
type liveCaller struct {
	t   *testing.T
	cfg opencode.Config
}

func (c liveCaller) Review(context.Context, executor.Runner, opencode.Request) opencode.Reply {
	c.t.Error("a model role was called on the direct path")
	return opencode.Reply{Reason: "model_unavailable"}
}

func (liveCaller) Exploration(string, string) (bool, explore.Budget) { return false, explore.Budget{} }

func (liveCaller) ReviewPath(string) opencode.PathChoice { return directChoice }

func (c liveCaller) OpenReviewSession(_ executor.Runner, scratch, digest, role string, protected []string) (ReviewSession, error) {
	return c.cfg.OpenSession(&executor.Executor{}, scratch, digest, role, protected)
}

// TestLiveRecheck runs one real direct review session over a local source
// and rechecks its first two candidates through the product's code, on an
// OpenCode configuration-file model the operator serves (never a paid
// model). Explicit opt-in: CODEYE_TEST_OPENCODE_BIN, CODEYE_LIVE_SOURCE (a
// directory), CODEYE_LIVE_CONFIG_FILE and CODEYE_LIVE_MODEL. It logs reason
// codes and counts only, never the source, the model's text or its name.
func TestLiveRecheck(t *testing.T) {
	bin, src, conf, model := os.Getenv("CODEYE_TEST_OPENCODE_BIN"), os.Getenv("CODEYE_LIVE_SOURCE"), os.Getenv("CODEYE_LIVE_CONFIG_FILE"), os.Getenv("CODEYE_LIVE_MODEL")
	if bin == "" || src == "" || conf == "" || model == "" {
		t.Skip("live recheck not requested")
	}
	home, _ := os.UserHomeDir()
	digest, _ := opencode.PinNativeConfig(conf, model, home)
	cfg := opencode.Config{Executable: bin, Model: model, ConfigFile: conf, NativeHome: home, NativeConfigDigest: digest, Timeout: 10 * time.Minute}
	snap, err := source.AcquireLocal(t.Context(), src, ".", t.TempDir(), source.DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	j := analysis.Job{RunID: domain.NewID(), AttemptID: domain.NewID(), Epoch: 1, Profile: "deep-review", Snapshot: snap, Scratch: t.TempDir(), Scope: domain.Scope{Kind: "full"}, AllowModelReview: true}
	h := Handler{Static: vetStub{}, Caller: liveCaller{t: t, cfg: cfg}}
	stage := func(task, role string) *roleStage {
		return &roleStage{h: h, ctx: t.Context(), j: j.ReviewView(), full: &j, runner: &executor.Executor{}, task: task, role: role, screen: screenSecrets(t.Context(), h.Static, j)}
	}
	began := time.Now()
	r := stage("review.session.d01", record.StageSession).sessionTask("d01")
	rec := readSession(t, j, "d01")
	s := rec.Session
	t.Logf("session: %s %s %s in %s; tools %d (read %d, search %d, list %d, submit %d, refused %d); findings %d, candidates %d",
		r.Status, s.Outcome, s.Reason, time.Since(began).Round(time.Second), s.Tools.Calls, s.Tools.Reads, s.Tools.Searches, s.Tools.Lists, s.Tools.Submissions, s.Tools.Refused,
		len(s.Findings), len(s.Candidates))
	if len(s.Candidates) == 0 {
		t.Skip("the session made no candidate to recheck")
	}
	var wg sync.WaitGroup
	for i := range min(2, len(s.Candidates)) {
		slot := record.RecheckSlot(i)
		wg.Go(func() {
			start := time.Now()
			res := stage(record.TaskRecheckPrefix+slot, record.StageRecheck).recheckTask(slot)
			k := readRecheck(t, j, slot).Recheck
			t.Logf("%s: %s %s %s in %s, severity %s, runs %d, second run skipped %v", slot, res.Status, k.Outcome, k.Reason, time.Since(start).Round(time.Second),
				k.Target.Severity, len(k.Runs), k.SecondRunSkipped)
			for _, run := range k.Runs {
				valid := 0
				for _, c := range run.Citations {
					if c.Valid {
						valid++
					}
				}
				t.Logf("%s run %d: %s (answered %q, failure %q, retried %v, answers cut %v, follow-ups %v), questions %d, citations %d valid %d withheld %d, tools %d (read %d, search %d, list %d)",
					slot, run.Run, run.Outcome, run.Answered, run.Failure, run.Retried, run.AnswersCut, run.Followups, run.QuestionCount, len(run.Citations), valid,
					run.CitationsWithheld, run.Tools.Calls, run.Tools.Reads, run.Tools.Searches, run.Tools.Lists)
			}
		})
	}
	wg.Wait()
}

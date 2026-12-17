package postgres

import (
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/nodeproto"
)

// TC-1444: a retry of a run whose earlier attempt planned the reproduction
// tasks gets reproduction_planned, so its plan holds every task the run
// already has (a retry completes only when each of them ends); a first
// attempt and a retry of a run without them do not. Executed only with
// CODEYE_TEST_DATABASE_URL.
func TestRetryPlansTheReproductionTasksAgain(t *testing.T) {
	for _, c := range []struct {
		key  string
		want bool
	}{{"review.reproduce.r01", true}, {"review.verify", false}} {
		e := newNodeEnv(t)
		h := e.enroll("h", e.root.ID)
		e.idle(h)
		r := e.enqueue("r", deepReview)
		first := e.claimOK(h, h.workers[0], "1")
		if first.Job.ReproductionPlanned {
			t.Fatal("a first attempt has reproduction_planned")
		}
		o := owner(h, first)
		manifest := domain.Digest([]byte("m"))
		mid := e.artifact(h, o, "source_manifest", manifest)
		e.mustEvent(h, o, nodeproto.EventSnapshotFixed, nodeproto.SnapshotFixedPayload{ManifestDigest: manifest, Kind: "local", Consistency: "stable_copy_best_effort", ManifestArtifactID: mid})
		e.mustEvent(h, o, nodeproto.EventTaskCreated, nodeproto.TaskCreatedPayload{Key: c.key})
		if _, err := e.s.CompleteAttempt(e.ctx, h.id, o, Completion{Outcome: "failed", Cleanup: "confirmed"}); err != nil {
			t.Fatal(err)
		}
		got, _ := e.s.GetRun(e.ctx, e.user, r.ID)
		if _, err := e.s.Retry(e.ctx, e.user, r.ID, got.Version); err != nil {
			t.Fatal(err)
		}
		e.idle(h)
		retry := e.claimOK(h, h.workers[1], "2")
		if retry.Lease.RunID != r.ID || retry.Job.ReproductionPlanned != c.want {
			t.Fatalf("%s: retry of %s has reproduction_planned %v", c.key, retry.Lease.RunID, retry.Job.ReproductionPlanned)
		}
	}
}

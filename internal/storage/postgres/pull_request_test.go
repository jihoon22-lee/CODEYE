package postgres

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/nodeproto"
)

func testPullRequestPin(head string, comment bool) domain.PullRequest {
	return domain.PullRequest{Host: "github.com", Repository: "acme/widget", Number: 7, URL: "https://github.com/acme/widget/pull/7", Title: "Fix", State: "open",
		BaseRef: "main", BaseSHA: strings.Repeat("1", 40), HeadRef: "fix", HeadSHA: head, HeadRepository: "fork/widget",
		ResolvedAt: time.Date(2026, 11, 18, 0, 0, 0, 0, time.UTC), ChangedFiles: 2,
		Files: []domain.PullRequestFile{{Path: "a.go", Status: "modified", LinesKnown: true, Lines: [][2]int{{3, 4}}}, {Path: "gone.go", Status: "removed"}}, Comment: comment}
}

const prBody = `{"profile":"deep-review","source_policy":"latest_at_acquire","scope":{"kind":"full"},"pull_request":{"number":7}}`

// A pull-request run stores its pin once: the request and pin must agree,
// the pin must be of the project's repository, the claimed job carries the
// pull request without the file list's lines, the pin cannot change, the
// same key replays the run and a retry keeps the pin.
func TestPullRequestRunPinAndJob(t *testing.T) {
	s := testStore(t)
	ctx, user, root, prov := registered(t, s)
	p, err := s.RegisterProject(ctx, user, ProjectRegistration{Source: domain.Source{Kind: domain.SourceGit, ProviderID: prov.ID, RepositoryURL: "https://github.com/Acme/widget"}})
	if err != nil {
		t.Fatal(err)
	}
	head := strings.Repeat("2", 40)
	pin := testPullRequestPin(head, false)
	// Request and pin must go together and name the same number.
	if _, err := s.EnqueuePullRequest(ctx, user, p.ID, "x1", json.RawMessage(`{"profile":"deep-review","source_policy":"latest_at_acquire","scope":{"kind":"full"}}`), pin); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("pin without a pull_request request: %v", err)
	}
	if _, err := s.Enqueue(ctx, user, p.ID, "x2", json.RawMessage(prBody)); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("pull_request request without a pin: %v", err)
	}
	other := pin
	other.Number, other.URL = 8, "https://github.com/acme/widget/pull/8"
	if _, err := s.EnqueuePullRequest(ctx, user, p.ID, "x3", json.RawMessage(prBody), other); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("number mismatch: %v", err)
	}
	foreign := pin
	foreign.Repository, foreign.URL = "acme/other", "https://github.com/acme/other/pull/7"
	if _, err := s.EnqueuePullRequest(ctx, user, p.ID, "x4", json.RawMessage(prBody), foreign); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("pin of another repository: %v", err)
	}
	r, err := s.EnqueuePullRequest(ctx, user, p.ID, "pr-1", json.RawMessage(prBody), pin)
	if err != nil {
		t.Fatal(err)
	}
	again, err := s.EnqueuePullRequest(ctx, user, p.ID, "pr-1", json.RawMessage(prBody), testPullRequestPin(strings.Repeat("3", 40), false))
	if err != nil || again.ID != r.ID {
		t.Fatalf("replay %v %v", again.ID, err)
	}
	if _, err := s.pool.Exec(ctx, "UPDATE runs SET pull_request=jsonb_set(pull_request,'{head_sha}','\"3333333333333333333333333333333333333333\"') WHERE id=$1", r.ID); err == nil {
		t.Fatal("the pin changed after creation")
	}
	v, err := s.GetRunView(ctx, user, r.ID)
	if err != nil || v.PullRequest == nil || v.PullRequest.Pin.HeadSHA != head || v.PullRequest.Comment != nil {
		t.Fatalf("run view %+v %v", v.PullRequest, err)
	}

	e := &nodeEnv{t: t, s: s, ctx: ctx, user: user, root: root, project: p}
	n := e.enroll("git")
	e.beat(n, hb(n.workers, "idle", []string{nodeproto.AnalysisCapability("deep-review"), nodeproto.GitSourceCapability("github.com")}))
	c := e.claimOK(n, n.workers[0], "k")
	j := c.Job.PullRequest
	if c.Lease.RunID != r.ID || j == nil || j.Number != 7 || j.HeadSHA != head || j.BaseSHA != pin.BaseSHA || len(j.Changed) != 1 || j.Changed[0] != "a.go" || c.Job.Source.Branch != "" {
		t.Fatalf("claimed job %+v source %+v", j, c.Job.Source)
	}
	if _, err := s.CompleteAttempt(ctx, n.id, owner(n, c), Completion{Outcome: "failed", Cleanup: "confirmed"}); err != nil {
		t.Fatal(err)
	}
	retried, how, err := s.RetryRun(ctx, user, r.ID)
	if err != nil {
		t.Fatal(err)
	}
	var kept []byte
	if err := s.pool.QueryRow(ctx, "SELECT pull_request FROM runs WHERE id=$1", retried.ID).Scan(&kept); err != nil {
		t.Fatal(err)
	}
	if got, err := domain.ParsePullRequest(kept); err != nil || got.HeadSHA != head {
		t.Fatalf("retry (%s) pin %s %v", how, kept, err)
	}

}

// TC-1758: a pull-request run by stages is claimed by a node that offers the
// staged analysis, as the pinned pull request.
func TestStagedPullRequestRunIsClaimed(t *testing.T) {
	s := testStore(t)
	ctx, user, root, prov := registered(t, s)
	p, err := s.RegisterProject(ctx, user, ProjectRegistration{Source: domain.Source{Kind: domain.SourceGit, ProviderID: prov.ID, RepositoryURL: "https://github.com/Acme/widget"}})
	if err != nil {
		t.Fatal(err)
	}
	head := strings.Repeat("2", 40)
	body := strings.Replace(prBody, domain.ProfileDeepReview, domain.ProfileStages, 1)
	r, err := s.EnqueuePullRequest(ctx, user, p.ID, "staged-pr", json.RawMessage(body), testPullRequestPin(head, true))
	if err != nil {
		t.Fatal(err)
	}
	e := &nodeEnv{t: t, s: s, ctx: ctx, user: user, root: root, project: p}
	n := e.enroll("git")
	e.beat(n, hb(n.workers, "idle", []string{nodeproto.AnalysisCapability(domain.ProfileDeepReview), nodeproto.GitSourceCapability("github.com")}))
	e.noClaim(n, n.workers[0], "k0")
	e.beat(n, hb(n.workers, "idle", []string{nodeproto.AnalysisCapability(domain.ProfileStages), nodeproto.GitSourceCapability("github.com")}))
	c := e.claimOK(n, n.workers[0], "k")
	if j := c.Job.PullRequest; c.Lease.RunID != r.ID || c.Job.Profile != domain.ProfileStages || j == nil || j.Number != 7 || j.HeadSHA != head || j.BaseSHA != strings.Repeat("1", 40) {
		t.Fatalf("claimed job %+v pull request %+v", c.Job, c.Job.PullRequest)
	}
}

// TC-246 with TC-227: a recovery_required pull-request run keeps its pull request through the
// operator confirmation: on the held snapshot it is the same run, and when
// the holder went silent the new run carries the same pinned head, request
// and comment choice (the claim rebuilds the same pull-request job). A plain
// retry of a failed pull-request run keeps the comment choice too.
func TestRecoveredPullRequestRunKeepsItsPin(t *testing.T) {
	s := testStore(t)
	ctx, user, root, prov := registered(t, s)
	p, err := s.RegisterProject(ctx, user, ProjectRegistration{Source: domain.Source{Kind: domain.SourceGit, ProviderID: prov.ID, RepositoryURL: "https://github.com/Acme/widget"}})
	if err != nil {
		t.Fatal(err)
	}
	head := strings.Repeat("2", 40)
	e := &nodeEnv{t: t, s: s, ctx: ctx, user: user, root: root, project: p}
	caps := []string{nodeproto.AnalysisCapability("deep-review"), nodeproto.GitSourceCapability("github.com")}
	pinOf := func(runID string) (domain.PullRequest, string) {
		t.Helper()
		var pin, request []byte
		if err := s.pool.QueryRow(ctx, "SELECT pull_request,request FROM runs WHERE id=$1", runID).Scan(&pin, &request); err != nil || pin == nil {
			t.Fatalf("run %s pin %s %v", runID, pin, err)
		}
		got, err := domain.ParsePullRequest(pin)
		if err != nil {
			t.Fatal(err)
		}
		return got, string(request)
	}
	// expired claims the pull-request run on n, fixes its git snapshot and
	// lets the lease expire into recovery_required.
	expired := func(n testNode, key string) Run {
		t.Helper()
		r, err := s.EnqueuePullRequest(ctx, user, p.ID, key, json.RawMessage(prBody), testPullRequestPin(head, true))
		if err != nil {
			t.Fatal(err)
		}
		e.beat(n, hb(n.workers, "idle", caps))
		o := owner(n, e.claimOK(n, n.workers[0], "claim-"+key))
		manifest := domain.Digest([]byte("manifest-" + key))
		mid := e.artifact(n, o, "source_manifest", manifest)
		sha := head
		e.mustEvent(n, o, nodeproto.EventSnapshotFixed, nodeproto.SnapshotFixedPayload{ManifestDigest: manifest, Kind: "git", Consistency: "git_commit", SourceSHA: &sha, ManifestArtifactID: mid})
		sqlExec(t, s, "UPDATE attempts SET expires_at=clock_timestamp()-interval '1 second' WHERE id=$1", o.AttemptID)
		if moved, err := s.SweepExpiredAttempts(ctx); err != nil || moved != 1 {
			t.Fatalf("sweep %d %v", moved, err)
		}
		return r
	}
	var wantRequest string

	// A live holder: the same run is queued again with its pin unchanged.
	a := e.enroll("git-a")
	r1 := expired(a, "pr-live")
	_, wantRequest = pinOf(r1.ID)
	e.beat(a, hb(a.workers, "idle", caps))
	rec, err := s.ConfirmRecovery(ctx, UserPrincipal(user), r1.ID)
	if err != nil || rec.Requeued == nil || rec.How != RetrySameRun || rec.Requeued.ID != r1.ID {
		t.Fatalf("live holder %+v %v", rec, err)
	}
	if got, req := pinOf(r1.ID); got.HeadSHA != head || !got.Comment || req != wantRequest {
		t.Fatalf("same run pin %+v request %s", got, req)
	}
	c := e.claimOK(a, a.workers[0], "claim-again")
	if j := c.Job.PullRequest; c.Lease.RunID != r1.ID || j == nil || j.Number != 7 || j.HeadSHA != head {
		t.Fatalf("requeued job %+v", c.Job.PullRequest)
	}
	if _, err := s.CompleteAttempt(ctx, a.id, owner(a, c), Completion{Outcome: "failed", Cleanup: "confirmed"}); err != nil {
		t.Fatal(err)
	}

	// A silent holder: the operator CLI's confirmation queues a new run of the
	// same pull request on the same head, with the comment still asked for.
	b := e.enroll("git-b")
	r2 := expired(b, "pr-silent")
	sqlExec(t, s, "UPDATE nodes SET last_heartbeat_at=clock_timestamp()-interval '10 minutes' WHERE id=$1", b.id)
	rec, err = s.ConfirmRecovery(ctx, OperatorPrincipal(), r2.ID)
	if err != nil || rec.Requeued == nil || rec.How != RetryNewRun || rec.Requeued.ID == r2.ID {
		t.Fatalf("silent holder %+v %v", rec, err)
	}
	if got, req := pinOf(rec.Requeued.ID); got.HeadSHA != head || got.BaseSHA != strings.Repeat("1", 40) || !got.Comment || len(got.Files) != 2 || req != wantRequest {
		t.Fatalf("new run pin %+v request %s", got, req)
	}
	v, err := s.GetRunView(ctx, user, rec.Requeued.ID)
	if err != nil || v.PullRequest == nil || v.PullRequest.Pin.HeadSHA != head || !v.PullRequest.Pin.Comment {
		t.Fatalf("new run view %+v %v", v.PullRequest, err)
	}

	// A plain retry of the failed first run keeps the comment choice as well.
	retried, how, err := s.RetryRun(ctx, user, r1.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := pinOf(retried.ID); got.HeadSHA != head || !got.Comment {
		t.Fatalf("retry (%s) pin %+v", how, got)
	}
}

// The comment outbox: a run that asked for a comment queues one row when
// its report is published; due rows are leased; a newer posted run of the
// same pull request supersedes an older one; outcomes are recorded.
func TestPullRequestCommentOutbox(t *testing.T) {
	s := testStore(t)
	ctx, user, _, prov := registered(t, s)
	p, err := s.RegisterProject(ctx, user, ProjectRegistration{Source: domain.Source{Kind: domain.SourceGit, ProviderID: prov.ID, RepositoryURL: "https://github.com/acme/widget"}})
	if err != nil {
		t.Fatal(err)
	}
	older, err := s.EnqueuePullRequest(ctx, user, p.ID, "c1", json.RawMessage(prBody), testPullRequestPin(strings.Repeat("2", 40), true))
	if err != nil {
		t.Fatal(err)
	}
	newer, err := s.EnqueuePullRequest(ctx, user, p.ID, "c2", json.RawMessage(prBody), testPullRequestPin(strings.Repeat("3", 40), true))
	if err != nil {
		t.Fatal(err)
	}
	silent, err := s.EnqueuePullRequest(ctx, user, p.ID, "c3", json.RawMessage(prBody), testPullRequestPin(strings.Repeat("4", 40), false))
	if err != nil {
		t.Fatal(err)
	}
	queue := func(run string, revision int) {
		t.Helper()
		if _, err := transaction(ctx, s, func(tx pgx.Tx) (bool, error) { return true, queuePullRequestComment(ctx, tx, run, revision) }); err != nil {
			t.Fatal(err)
		}
	}
	for _, r := range []string{older.ID, newer.ID, silent.ID} {
		queue(r, 1)
	}
	var rows int
	if err := s.pool.QueryRow(ctx, "SELECT count(*) FROM pull_request_comments").Scan(&rows); err != nil || rows != 2 {
		t.Fatalf("%d comment rows (the run without a comment queued one?) %v", rows, err)
	}
	jobs, err := s.DuePullRequestComments(ctx, 10, time.Minute)
	if err != nil || len(jobs) != 2 || jobs[0].Attempts != 1 || jobs[0].Pin.Number != 7 || jobs[0].ProjectID != p.ID {
		t.Fatalf("due %+v %v", jobs, err)
	}
	if again, _ := s.DuePullRequestComments(ctx, 10, time.Minute); len(again) != 0 {
		t.Fatal("leased rows taken again")
	}
	versions := map[string]int64{}
	for _, j := range jobs {
		versions[j.RunID] = j.Version
	}
	if versions[newer.ID] <= versions[older.ID] {
		t.Fatalf("versions %v", versions)
	}
	if err := s.FinishPullRequestComment(ctx, newer.ID, CommentOutcome{State: CommentPosted, CommentID: 99, CommentURL: "https://github.com/acme/widget/pull/7#issuecomment-99"}); err != nil {
		t.Fatal(err)
	}
	if superseded, err := s.NewerPullRequestCommentPosted(ctx, older.ID); err != nil || !superseded {
		t.Fatalf("older run not superseded: %v %v", superseded, err)
	}
	if superseded, _ := s.NewerPullRequestCommentPosted(ctx, newer.ID); superseded {
		t.Fatal("the newest run is superseded")
	}
	other, err := s.RegisterProject(ctx, user, ProjectRegistration{Source: domain.Source{Kind: domain.SourceGit, ProviderID: prov.ID, RepositoryURL: "https://github.com/acme/widget"}})
	if err != nil {
		t.Fatal(err)
	}
	otherRun, err := s.EnqueuePullRequest(ctx, user, other.ID, "c1", json.RawMessage(prBody), testPullRequestPin(strings.Repeat("3", 40), true))
	if err != nil {
		t.Fatal(err)
	}
	queue(otherRun.ID, 1)
	if err := s.FinishPullRequestComment(ctx, otherRun.ID, CommentOutcome{State: CommentPosted, CommentID: 100}); err != nil {
		t.Fatal(err)
	}
	if superseded, err := s.NewerPullRequestCommentPosted(ctx, newer.ID); err != nil || superseded {
		t.Fatalf("a different project superseded the run: %v, %v", superseded, err)
	}
	retryAt := time.Now().Add(time.Hour).UTC().Truncate(time.Microsecond)
	if err := s.FinishPullRequestComment(ctx, older.ID, CommentOutcome{State: CommentPending, Reason: "github_rate_limited", RetryAt: retryAt}); err != nil {
		t.Fatal(err)
	}
	v, err := s.GetRunView(ctx, user, older.ID)
	if c := v.PullRequest.Comment; err != nil || c == nil || c.State != CommentPending || *c.Reason != "github_rate_limited" || !c.NextAttemptAt.Equal(retryAt) || c.Attempts != 1 {
		t.Fatalf("pending view %+v %v", v.PullRequest.Comment, err)
	}
	if err := s.FinishPullRequestComment(ctx, older.ID, CommentOutcome{State: CommentSuperseded, Reason: "newer_run_posted"}); err != nil {
		t.Fatal(err)
	}
	// A later report revision re-arms a posted row, never a superseded one.
	queue(older.ID, 2)
	queue(newer.ID, 2)
	for run, want := range map[string]string{older.ID: CommentSuperseded, newer.ID: CommentPending} {
		var state string
		if err := s.pool.QueryRow(ctx, "SELECT state FROM pull_request_comments WHERE run_id=$1", run).Scan(&state); err != nil || state != want {
			t.Fatalf("%s after a new revision: %s %v", run, state, err)
		}
	}
	if err := s.FinishPullRequestComment(ctx, older.ID, CommentOutcome{State: CommentFailed, Reason: "x"}); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("finishing an ended row: %v", err)
	}
	if _, err := s.PullRequestCommentPreview(ctx, user, older.ID, 0); err != nil {
		t.Fatal(err)
	}
	branchRun, err := s.Enqueue(ctx, user, p.ID, "b1", json.RawMessage(`{"profile":"deep-review","source_policy":"latest_at_acquire","scope":{"kind":"full"}}`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.PullRequestCommentPreview(ctx, user, branchRun.ID, 0); !errors.Is(err, domain.ErrUnsupported) {
		t.Fatalf("preview of a branch run: %v", err)
	}
}

// TC-1352: a Git project registered without choices stores build scripts on;
// a run its owner starts while not an administrator gets an offer without
// build scripts (others_build_scripts is off by default); for an
// administrator, a pull request whose head is in a fork still gets no build
// scripts and its job says head_fork, while a head in the base repository
// follows the project's choice and the offer.
func TestBuildScriptsOfferForOtherUsersAndForkHeads(t *testing.T) {
	s := testStore(t)
	ctx, user, root, prov := registered(t, s)
	p, err := s.RegisterProject(ctx, user, ProjectRegistration{Source: domain.Source{Kind: domain.SourceGit, ProviderID: prov.ID, RepositoryURL: "https://github.com/Acme/widget"}})
	if err != nil {
		t.Fatal(err)
	}
	e := &nodeEnv{t: t, s: s, ctx: ctx, user: user, root: root, project: p}
	n := e.enroll("git")
	e.beat(n, hb(n.workers, "idle", []string{nodeproto.AnalysisCapability("deep-review"), nodeproto.GitSourceCapability("github.com")}))
	claim := func(key string, enqueue func() error) *nodeproto.ClaimResponse {
		t.Helper()
		if err := enqueue(); err != nil {
			t.Fatalf("enqueue %s: %v", key, err)
		}
		c := e.claimOK(n, n.workers[0], key)
		if _, err := s.CompleteAttempt(ctx, n.id, owner(n, c), Completion{Outcome: "failed", Cleanup: "confirmed"}); err != nil {
			t.Fatalf("complete %s: %v", key, err)
		}
		// The worker reports itself idle again before the next claim.
		e.beat(n, hb(n.workers, "idle", []string{nodeproto.AnalysisCapability("deep-review"), nodeproto.GitSourceCapability("github.com")}))
		return c
	}
	branch := claim("b", func() error { _, err := s.Enqueue(ctx, user, p.ID, "branch", []byte(deepReview)); return err })
	if a := branch.Job.Analysis; a == nil || !a.RunBuildScripts || branch.Job.Offered == nil || branch.Job.Offered.BuildScripts || branch.Job.PullRequest != nil {
		t.Fatalf("another user's run: analysis %+v offer %+v", branch.Job.Analysis, branch.Job.Offered)
	}
	sqlExec(t, s, "UPDATE users SET is_admin=true WHERE id=$1", user)
	head := strings.Repeat("2", 40)
	fork := claim("f", func() error {
		_, err := s.EnqueuePullRequest(ctx, user, p.ID, "fork", json.RawMessage(prBody), testPullRequestPin(head, false))
		return err
	})
	if j := fork.Job.PullRequest; j == nil || !j.HeadFork || fork.Job.Offered.BuildScripts || !fork.Job.Offered.ModelReview {
		t.Fatalf("fork head: pull request %+v offer %+v", fork.Job.PullRequest, fork.Job.Offered)
	}
	own := testPullRequestPin(strings.Repeat("3", 40), false)
	own.HeadRepository = "ACME/Widget"
	same := claim("s", func() error {
		_, err := s.EnqueuePullRequest(ctx, user, p.ID, "same", json.RawMessage(prBody), own)
		return err
	})
	if j := same.Job.PullRequest; j == nil || j.HeadFork || !same.Job.Offered.BuildScripts {
		t.Fatalf("head in the base repository: pull request %+v offer %+v", same.Job.PullRequest, same.Job.Offered)
	}
}

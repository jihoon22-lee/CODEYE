package postgres

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jihoon22-lee/CODEYE/internal/checklist"
	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/nodeproto"
	"github.com/jihoon22-lee/CODEYE/internal/report"
)

// The checklist a project keeps between analyses, over real PostgreSQL.
// Skips (NOT executed) without CODEYE_TEST_DATABASE_URL.

const (
	stagesRun       = `{"profile":"stages","source_policy":"latest_at_acquire","scope":{"kind":"full"}}`
	stagesNarrowRun = `{"profile":"stages","source_policy":"latest_at_acquire","scope":{"kind":"paths","paths":["src"]}}`
)

type checklistEnv struct {
	*nodeEnv
	n    testNode
	runs int
}

func newChecklistEnv(t *testing.T) *checklistEnv {
	e := &checklistEnv{nodeEnv: newStageEnv(t)}
	e.n = e.enroll("a", e.root.ID)
	e.ready()
	return e
}

func (e *checklistEnv) ready() {
	e.t.Helper()
	e.beat(e.n, hb(e.n.workers, "idle", capable(e.root.ID)))
}

// started is a run a worker has claimed.
type started struct {
	o   Ownership
	run string
}

func (e *checklistEnv) start(worker int, body string) started {
	e.t.Helper()
	e.runs++
	e.enqueue(fmt.Sprintf("run-%d", e.runs), body)
	c := e.claimOK(e.n, e.n.workers[worker], domain.NewID())
	return started{owner(e.n, c), c.Lease.RunID}
}

func (e *checklistEnv) fix(r started, manifest string) {
	e.t.Helper()
	digest := domain.Digest([]byte(manifest))
	mid := e.artifact(e.n, r.o, "source_manifest", digest)
	e.mustEvent(e.n, r.o, nodeproto.EventSnapshotFixed, nodeproto.SnapshotFixedPayload{ManifestDigest: digest, Kind: "local", Consistency: "stable_copy_best_effort", ManifestArtifactID: mid})
}

// end finishes the run and publishes its report with res.
func (e *checklistEnv) end(r started, res *ChecklistResult) {
	e.t.Helper()
	tasks := e.plan(e.n, r.o, true, taskDecl{key: "stage.checklist", stage: string(domain.StageChecklist)})
	e.move(e.n, r.o, tasks["stage.checklist"], "running", "")
	e.move(e.n, r.o, tasks["stage.checklist"], "succeeded", "")
	e.mustEvent(e.n, r.o, nodeproto.EventRunAdvance, nodeproto.RunAdvancePayload{Status: "finalizing"})
	e.complete(e.n, r.o, "succeeded")
	body := []byte(`{"run":"` + r.run + `"}`)
	if _, _, err := e.s.PublishReport(e.ctx, ReportPublication{ReportID: domain.NewID(), RunID: r.run, AttemptID: r.o.AttemptID, Epoch: r.o.Epoch, InputDigest: domain.Digest(body), Revision: 1,
		SchemaVersion: report.SchemaVersion, BuilderVersion: report.BuilderVersion, Status: "completed", QualityVerdict: "inconclusive", Body: body, ExpectRunStatus: domain.RunFinalizing, ResultManifestID: e.resultManifest(r.o), Checklist: res}); err != nil {
		e.t.Fatal(err)
	}
	e.ready()
}

// again is what a further report of the same run (a retried attempt) does
// with the list.
func (e *checklistEnv) again(r started, res *ChecklistResult) {
	e.t.Helper()
	if _, err := transaction(e.ctx, e.s, func(tx pgx.Tx) (bool, error) {
		run, err := lockRun(e.ctx, tx, r.run)
		if err != nil {
			return false, err
		}
		return true, saveAnalysisChecklist(e.ctx, tx, run, *res)
	}); err != nil {
		e.t.Fatal(err)
	}
}

func (e *checklistEnv) analyse(manifest string, res *ChecklistResult) started {
	e.t.Helper()
	r := e.start(0, stagesRun)
	e.fix(r, manifest)
	e.end(r, res)
	return r
}

func (e *checklistEnv) saved() Checklist {
	e.t.Helper()
	c, err := e.s.ProjectChecklist(e.ctx, e.user, e.project.ID)
	if err != nil {
		e.t.Fatal(err)
	}
	return c
}

func (e *checklistEnv) pin(run string) (revision, user int64) {
	e.t.Helper()
	if err := e.s.pool.QueryRow(e.ctx, "SELECT COALESCE(checklist_revision,-1),COALESCE(checklist_user_revision,-1) FROM runs WHERE id=$1", run).Scan(&revision, &user); err != nil {
		e.t.Fatal(err)
	}
	return revision, user
}

func result(complete bool, ids ...string) *ChecklistResult {
	r := &ChecklistResult{Complete: complete}
	for i, id := range ids {
		r.Items = append(r.Items, checklist.Item{ID: id, Kind: "feature", Name: "name of " + id, HowToCheck: "run it", Location: fmt.Sprintf("src/a.go:%d", i+1)})
	}
	return r
}

// editOf is the edit that leaves c as it is.
func editOf(c Checklist) checklist.Edit {
	var e checklist.Edit
	for _, x := range c.Content.Items {
		e.Items = append(e.Items, checklist.EditItem{ID: x.ID, Kind: x.Kind, Name: x.Name, HowToCheck: x.HowToCheck})
	}
	for _, x := range c.Content.Removed {
		e.Removed = append(e.Removed, checklist.EditRemoved{ID: x.ID, Reason: x.Reason})
	}
	return e
}

func (e *checklistEnv) rename(id, name string) Checklist {
	e.t.Helper()
	now := e.saved()
	edit := editOf(now)
	for i := range edit.Items {
		if edit.Items[i].ID == id {
			edit.Items[i].Name = name
		}
	}
	c, faults, err := e.s.SaveProjectChecklist(e.ctx, e.user, e.project.ID, now.Revision, edit)
	if err != nil || len(faults) > 0 {
		e.t.Fatalf("rename %s: %v %v", id, faults, err)
	}
	return c
}

func itemIDs(c Checklist) string {
	out := ""
	for _, x := range c.Content.Items {
		out += x.ID + " "
	}
	return out
}

// TC-1729: the report of an analysis adds a revision with the run as its
// author, once per run and only when something changed; a person's edit adds
// one with the person as its author and is audited; the list an analysis
// started from is pinned at the first claim.
func TestChecklistRevisions(t *testing.T) {
	e := newChecklistEnv(t)
	if c := e.saved(); c.Revision != 0 || c.Content.Items == nil || c.Content.Removed == nil || c.Content.Recipes == nil || c.CheckedRunID != nil {
		t.Fatalf("before any analysis %+v", c)
	}
	first := e.analyse("one", result(true, "sign-in", "export"))
	if rev, user := e.pin(first.run); rev != 0 || user != 0 {
		t.Fatalf("pin of the first run %d %d", rev, user)
	}
	c := e.saved()
	if c.Revision != 1 || itemIDs(c) != "sign-in export " || c.AuthorRunID == nil || *c.AuthorRunID != first.run || c.AuthorUserID != nil || *c.CheckedRunID != first.run || c.CreatedAt.IsZero() {
		t.Fatalf("after the first analysis %+v", c)
	}
	if n := e.auditCount(AuditProjectChecklistSaved, e.project.ID); n != 0 {
		t.Fatalf("an analysis left %d audit rows", n)
	}

	// The same result makes no revision, only a new last analysis.
	second := e.analyse("two", result(false, "sign-in", "export"))
	if rev, user := e.pin(second.run); rev != 1 || user != 0 {
		t.Fatalf("pin of the second run %d %d", rev, user)
	}
	if c = e.saved(); c.Revision != 1 || *c.AuthorRunID != first.run || *c.CheckedRunID != second.run {
		t.Fatalf("after the same result %+v", c)
	}
	if h, err := e.s.AttemptChecklist(e.ctx, second.o.AttemptID); err != nil || h == nil || h.Complete {
		t.Fatalf("a stage that did not end done: %+v %v", h, err)
	}

	// A person's edit: a new revision, audited; the last analysis stays.
	c = e.rename("export", "내보내기")
	if c.Revision != 2 || c.AuthorRunID != nil || c.AuthorUserID == nil || *c.AuthorUserID != e.user || *c.CheckedRunID != second.run || !c.Content.Items[1].Edited {
		t.Fatalf("after an edit %+v", c)
	}
	if n := e.auditCount(AuditProjectChecklistSaved, e.project.ID); n != 1 {
		t.Fatalf("audit rows %d", n)
	}
	// Saving what is there adds nothing; an edit of an older revision is a
	// conflict; a refused part saves nothing.
	if same, faults, err := e.s.SaveProjectChecklist(e.ctx, e.user, e.project.ID, 2, editOf(c)); err != nil || len(faults) > 0 || same.Revision != 2 {
		t.Fatalf("the same list %+v %v %v", same, faults, err)
	}
	if _, _, err := e.s.SaveProjectChecklist(e.ctx, e.user, e.project.ID, 1, editOf(c)); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("an edit of an older revision: %v", err)
	}
	wrong := editOf(c)
	wrong.Items[0].Name = ""
	if _, faults, err := e.s.SaveProjectChecklist(e.ctx, e.user, e.project.ID, 2, wrong); err != nil || len(faults) != 1 || faults[0].Reason != checklist.FaultRequired {
		t.Fatalf("an empty name: %v %v", faults, err)
	}
	if c = e.saved(); c.Revision != 2 || e.auditCount(AuditProjectChecklistSaved, e.project.ID) != 1 {
		t.Fatalf("after refused edits %+v", c)
	}

	// Who may: everyone in the project reads, owner and manager write.
	for role, want := range map[domain.Role]error{domain.RoleViewer: domain.ErrForbidden, domain.RoleRunner: domain.ErrForbidden, domain.RoleManager: nil} {
		who := e.member(role)
		if got, err := e.s.ProjectChecklist(e.ctx, who, e.project.ID); err != nil || got.Revision != 2 {
			t.Fatalf("%s reads %+v %v", role, got, err)
		}
		if _, _, err := e.s.SaveProjectChecklist(e.ctx, who, e.project.ID, 2, editOf(c)); !errors.Is(err, want) {
			t.Fatalf("%s writes: %v", role, err)
		}
	}
	stranger := e.newUser()
	if _, err := e.s.ProjectChecklist(e.ctx, stranger, e.project.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("a stranger reads: %v", err)
	}
	if _, _, err := e.s.SaveProjectChecklist(e.ctx, stranger, e.project.ID, 2, editOf(c)); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("a stranger writes: %v", err)
	}
}

// TC-1729: an analysis that ran while a person edited keeps the edit; one
// overtaken by a later analysis saves nothing; a second report of a run does
// not touch what came after the first; an analysis that did not go through
// the whole list has nothing to save and other profiles pin nothing.
func TestChecklistOfConcurrentAnalyses(t *testing.T) {
	e := newChecklistEnv(t)
	e.analyse("one", result(true, "sign-in", "export"))

	run := e.start(0, stagesRun)
	e.fix(run, "two")
	e.rename("sign-in", "로그인")
	e.end(run, result(true, "sign-in", "export", "search"))
	c := e.saved()
	if c.Revision != 3 || itemIDs(c) != "sign-in export search " || c.Content.Items[0].Name != "로그인" || *c.AuthorRunID != run.run {
		t.Fatalf("an edit made during the analysis %+v", c)
	}
	if rev, user := e.pin(run.run); rev != 1 || user != 0 {
		t.Fatalf("pin moved to %d %d", rev, user)
	}

	// A person renames an item after the analysis; a second report of the
	// same run leaves that alone.
	e.rename("search", "찾기")
	e.again(run, result(true, "sign-in"))
	if c = e.saved(); c.Revision != 4 || itemIDs(c) != "sign-in export search " || c.Content.Items[2].Name != "찾기" {
		t.Fatalf("after a second report of the run %+v", c)
	}

	// Two at once: the later one saves first, the earlier one then adds
	// nothing, whether or not the later one made a revision.
	for round, ids := range [][]string{{"sign-in", "export", "search", "late"}, {"sign-in", "export", "search", "late"}} {
		early, late := e.start(0, stagesRun), e.start(1, stagesRun)
		e.fix(early, fmt.Sprint("early", round))
		e.fix(late, fmt.Sprint("late", round))
		e.end(late, result(true, ids...))
		before := e.saved()
		e.end(early, result(true, "sign-in", "export", "search", "early"))
		if c = e.saved(); c.Revision != before.Revision || itemIDs(c) != "sign-in export search late " || *c.CheckedRunID != late.run {
			t.Fatalf("round %d: after the overtaken analysis %+v", round, c)
		}
	}

	before := e.saved()
	e.analyse("three", nil)
	if c = e.saved(); c.Revision != before.Revision || *c.CheckedRunID != *before.CheckedRunID {
		t.Fatalf("an analysis with nothing for the list %+v", c)
	}
}

// TC-1729: the newest revision and the 20 before it stay, and the one a
// working run started from.
func TestChecklistOldRevisions(t *testing.T) {
	e := newChecklistEnv(t)
	e.analyse("one", result(true, "sign-in"))
	run := e.start(0, stagesRun)
	e.fix(run, "two")
	for i := range 30 {
		e.rename("sign-in", fmt.Sprintf("이름 %d", i))
	}
	if n := e.count("SELECT count(*) FROM project_checklists WHERE project_id=$1", e.project.ID); n != 22 {
		t.Fatalf("%d revisions while a run works on the first", n)
	}
	if h, err := e.s.AttemptChecklist(e.ctx, run.o.AttemptID); err != nil || h == nil || h.Revision != 1 || h.Content.Items[0].Name != "name of sign-in" {
		t.Fatalf("the list the run started from %+v %v", h, err)
	}
	e.end(run, result(true, "sign-in", "export"))
	c := e.saved()
	if c.Revision != 32 || c.Content.Items[0].Name != "이름 29" || itemIDs(c) != "sign-in export " {
		t.Fatalf("after the run %+v", c)
	}
	e.rename("export", "내보내기")
	if n, least := e.count("SELECT count(*) FROM project_checklists WHERE project_id=$1", e.project.ID), e.count("SELECT min(revision) FROM project_checklists WHERE project_id=$1", e.project.ID); n != 21 || least != 13 {
		t.Fatalf("%d revisions from %d", n, least)
	}
}

// TC-1729: two people saving the same revision, and an analysis publishing
// meanwhile: one of the people gets a conflict and no revision is lost.
func TestChecklistConcurrentEdits(t *testing.T) {
	e := newChecklistEnv(t)
	e.analyse("one", result(true, "sign-in", "export"))
	now := e.saved()
	var wg sync.WaitGroup
	errs := make([]error, 4)
	for i := range errs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			edit := editOf(now)
			edit.Items[0].Name = fmt.Sprintf("이름 %d", i)
			_, _, errs[i] = e.s.SaveProjectChecklist(e.ctx, e.user, e.project.ID, now.Revision, edit)
		}()
	}
	wg.Wait()
	saved := 0
	for _, err := range errs {
		switch {
		case err == nil:
			saved++
		case !errors.Is(err, domain.ErrConflict):
			t.Fatalf("an edit: %v", err)
		}
	}
	if c := e.saved(); saved != 1 || c.Revision != 2 {
		t.Fatalf("%d of the edits saved, revision %d", saved, c.Revision)
	}
}

// TC-1731: a run's worker gets the revision the run started from, with the
// file lists of the two sources to compare, or none when no analysis has
// gone through the list.
func TestAttemptChecklist(t *testing.T) {
	e := newChecklistEnv(t)
	first := e.start(0, stagesRun)
	if h, err := e.s.AttemptChecklist(e.ctx, first.o.AttemptID); err != nil || h != nil {
		t.Fatalf("nothing is saved: %+v %v", h, err)
	}
	e.fix(first, "one")
	e.end(first, result(true, "sign-in"))
	for manifest, same := range map[string]bool{"one": true, "two": false} {
		r := e.start(0, stagesRun)
		e.fix(r, manifest)
		h, err := e.s.AttemptChecklist(e.ctx, r.o.AttemptID)
		if err != nil || h == nil || h.Revision != 1 || !h.Complete || h.SameSource != same || h.Before == nil || h.Before.RunID != first.run || h.Now == nil || h.Now.RunID != r.run || h.Before.StorageKey == "" {
			t.Fatalf("%s: %+v %v", manifest, h, err)
		}
		e.end(r, nil)
	}
	// A list only a person has written: nothing to compare with.
	other := e.secondProject("other")
	if _, faults, err := e.s.SaveProjectChecklist(e.ctx, e.user, other.ID, 0, checklist.Edit{Items: []checklist.EditItem{{Kind: "feature", Name: "Sign in", HowToCheck: "로그인해 본다"}}}); err != nil || len(faults) > 0 {
		t.Fatal(faults, err)
	}
	r, err := e.s.Enqueue(e.ctx, e.user, other.ID, "k", []byte(stagesRun))
	if err != nil {
		t.Fatal(err)
	}
	o := started{owner(e.n, e.claimOK(e.n, e.n.workers[0], domain.NewID())), r.ID}
	e.fix(o, "other")
	if h, err := e.s.AttemptChecklist(e.ctx, o.o.AttemptID); err != nil || h == nil || h.Revision != 1 || h.Complete || h.Before != nil || h.SameSource || itemIDs(Checklist{Content: h.Content}) != "sign-in " {
		t.Fatalf("a person's list %+v %v", h, err)
	}
}

// TC-1890: a run of the whole source also gets the newest report of the
// analysis that last went through the list, also when there is no source to
// compare yet. A run of some folders and one of a pull request get none.
// TC-1916: with the report come the latest judgements people made of the
// project's findings.
func TestAttemptChecklistReport(t *testing.T) {
	e := newChecklistEnv(t)
	report := func(r started) *ReportRecord {
		t.Helper()
		h, err := e.s.AttemptChecklist(e.ctx, r.o.AttemptID)
		if err != nil || h == nil || h.Revision != 1 {
			t.Fatalf("%+v %v", h, err)
		}
		return h.Report
	}
	first := e.analyse("one", result(true, "sign-in"))
	fingerprint := "fp2:" + strings.Repeat("a", 64)
	for i, disposition := range []string{"false_positive", "open", "suppressed"} {
		if _, _, err := e.s.SetFindingReview(e.ctx, e.user, e.project.ID, ReviewRequest{Fingerprint: fingerprint, Disposition: disposition, Reason: "사유", RunID: first.run, ReportRevision: 1, FindingID: "problem_a",
			Expected: int64(i), Key: disposition, Digest: strings.Repeat("a", 64), Verify: func([]byte, string) error { return nil }}); err != nil {
			t.Fatal(err)
		}
	}
	whole := e.start(0, stagesRun)
	if h, err := e.s.AttemptChecklist(e.ctx, whole.o.AttemptID); err != nil || len(h.Reviews) != 1 || h.Reviews[0].Fingerprint != fingerprint || h.Reviews[0].Version != 3 || h.Reviews[0].Disposition != "suppressed" || time.Since(h.ReadAt).Abs() > time.Hour {
		t.Fatalf("%+v %v", h, err)
	}
	for _, fixed := range []bool{false, true} {
		if fixed {
			e.fix(whole, "two")
		}
		if r := report(whole); r == nil || r.RunID != first.run || r.Revision != 1 || string(r.Body) != `{"run":"`+first.run+`"}` || domain.Digest(r.Body) != r.BodySHA256 {
			t.Fatalf("source fixed %v: %+v", fixed, r)
		}
	}
	e.end(whole, nil)
	part := e.start(0, stagesNarrowRun)
	e.fix(part, "one")
	if r := report(part); r != nil {
		t.Fatalf("a run of some folders: %+v", r)
	}
	if h, err := e.s.AttemptChecklist(e.ctx, part.o.AttemptID); err != nil || len(h.Reviews) != 0 {
		t.Fatalf("a run of some folders: %+v %v", h, err)
	}
	e.end(part, nil)

	prov, _, err := e.s.EnsureProvider(e.ctx, "github.com")
	if err != nil {
		t.Fatal(err)
	}
	if e.project, err = e.s.RegisterProject(e.ctx, e.user, ProjectRegistration{Source: domain.Source{Kind: domain.SourceGit, ProviderID: prov.ID, RepositoryURL: "https://github.com/Acme/widget"}}); err != nil {
		t.Fatal(err)
	}
	e.n = e.enroll("git")
	ready := func() {
		e.beat(e.n, hb(e.n.workers, "idle", append(capable(), nodeproto.GitSourceCapability("github.com"))))
	}
	fix := func(r started, sha string) {
		digest := domain.Digest([]byte(sha))
		mid := e.artifact(e.n, r.o, "source_manifest", digest)
		e.mustEvent(e.n, r.o, nodeproto.EventSnapshotFixed, nodeproto.SnapshotFixedPayload{ManifestDigest: digest, Kind: "git", Consistency: "git_commit", SourceSHA: &sha, ManifestArtifactID: mid})
	}
	ready()
	first = e.start(0, stagesRun)
	fix(first, strings.Repeat("1", 40))
	e.end(first, result(true, "sign-in"))
	ready()
	head := strings.Repeat("2", 40)
	if _, err := e.s.EnqueuePullRequest(e.ctx, e.user, e.project.ID, "pr", json.RawMessage(prBody), testPullRequestPin(head, false)); err != nil {
		t.Fatal(err)
	}
	c := e.claimOK(e.n, e.n.workers[0], domain.NewID())
	pr := started{owner(e.n, c), c.Lease.RunID}
	fix(pr, head)
	if h, err := e.s.AttemptChecklist(e.ctx, pr.o.AttemptID); err != nil || h == nil || h.Before == nil || h.Report != nil {
		t.Fatalf("a pull request: %+v %v", h, err)
	}
}

// TC-1736: a scheduled run is not skipped once a person changed the saved
// checklist, also while the last analysis ran, and the run after it is again.
// The revisions an analysis saves are no reason to analyse twice.
func TestPersonsEditOfTheChecklistAnalysesAgain(t *testing.T) {
	c := newChecklistEnv(t)
	sc, err := c.s.CreateSchedule(c.ctx, c.user, c.project.ID, domain.NewID(), ScheduleInput{Cron: "0 3 * * *", Timezone: "UTC", Overlap: "queue", Misfire: "latest_once", Run: json.RawMessage(stagesRun)})
	if err != nil {
		t.Fatal(err)
	}
	e := &skipEnv{nodeEnv: c.nodeEnv, n: c.n, sc: sc, fires: ts("2030-01-01T03:00:00Z")}
	fire := func() (Ownership, string) { c.ready(); return e.fire() }

	o, first := fire()
	e.inputs(o, sourceA, envA)
	e.analyse(o, first, "succeeded", "", report.BuilderVersion)
	c.again(started{run: first}, result(true, "sign-in"))
	o, _ = fire()
	if got := decision(e.inputs(o, sourceA, envA)); got != "skip "+first {
		t.Fatalf("nothing changed: %s", got)
	}
	e.skipped(o)

	c.rename("sign-in", "첫 이름")
	o, second := fire()
	if got := decision(e.inputs(o, sourceA, envA)); got != "analyse" || e.why(second) != "inputs_changed:checklist" {
		t.Fatalf("a person's edit: %s, %s", got, e.why(second))
	}
	c.rename("sign-in", "둘째 이름") // while it runs
	e.analyse(o, second, "succeeded", "", report.BuilderVersion)
	o, third := fire()
	if got := decision(e.inputs(o, sourceA, envA)); got != "analyse" || e.why(third) != "inputs_changed:checklist" {
		t.Fatalf("an edit during the last run: %s, %s", got, e.why(third))
	}
	e.analyse(o, third, "succeeded", "", report.BuilderVersion)
	o, _ = fire()
	if got := decision(e.inputs(o, sourceA, envA)); got != "skip "+third {
		t.Fatalf("after it was analysed: %s", got)
	}
}

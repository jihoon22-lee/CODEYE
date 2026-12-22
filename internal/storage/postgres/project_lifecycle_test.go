package postgres

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
)

// Project rename, archive, delete and the run list over real PostgreSQL
// (docs/API.md#프로젝트-관리, TC-360..TC-363). Skips (NOT executed) without
// CODEYE_TEST_DATABASE_URL.

func (e *nodeEnv) auditCount(action, project string) int {
	e.t.Helper()
	return e.count("SELECT count(*) FROM audit_events WHERE action=$1 AND project_id=$2", action, project)
}

func (e *nodeEnv) listNames(actor string, f ProjectFilter) []string {
	e.t.Helper()
	page, err := e.s.ListProjectsFiltered(e.ctx, actor, f, "", 100)
	if err != nil {
		e.t.Fatal(err)
	}
	var out []string
	for _, p := range page.Items {
		out = append(out, p.Name)
	}
	return out
}

func boolp(b bool) *bool { return &b }

// TC-360: rename and archive follow the manage permission, are audited, and
// an archived project leaves the default list and takes no new run from any
// entry point; unarchiving restores both.
func TestRenameArchiveAndListFilters(t *testing.T) {
	e := newStageEnv(t)
	p := e.project.ID
	viewer, runner, manager, stranger := e.member(domain.RoleViewer), e.member(domain.RoleRunner), e.member(domain.RoleManager), e.newUser()
	for who, want := range map[string]error{viewer: domain.ErrForbidden, runner: domain.ErrForbidden, stranger: domain.ErrNotFound} {
		if err := e.s.RenameProject(e.ctx, who, p, "x"); !errors.Is(err, want) {
			t.Fatalf("rename by %s: %v, want %v", who, err, want)
		}
		if _, err := e.s.SetProjectArchived(e.ctx, who, p, true); !errors.Is(err, want) {
			t.Fatalf("archive by %s: %v, want %v", who, err, want)
		}
	}
	for _, bad := range []string{"", "   ", "a\x00b", "tab\tname", strings.Repeat("가", 201)} {
		if err := e.s.RenameProject(e.ctx, manager, p, bad); !errors.Is(err, domain.ErrInvalid) {
			t.Fatalf("name %q: %v", bad, err)
		}
	}
	// The registration rule: up to 200 characters, however many bytes.
	long := strings.Repeat("가", 200)
	if err := e.s.RenameProject(e.ctx, manager, p, long); err != nil {
		t.Fatalf("200-character name: %v", err)
	}
	if err := e.s.RenameProject(e.ctx, manager, p, "  결제 서비스  "); err != nil {
		t.Fatal(err)
	}
	if err := e.s.RenameProject(e.ctx, manager, p, "결제 서비스"); err != nil {
		t.Fatal(err)
	}
	got, err := e.s.GetProjectSummary(e.ctx, viewer, p)
	if err != nil || got.Name != "결제 서비스" || got.ArchivedAt != nil {
		t.Fatalf("renamed %+v %v", got, err)
	}
	if n := e.auditCount(AuditProjectRenamed, p); n != 2 {
		t.Fatalf("rename audit rows %d (the same name again records nothing)", n)
	}
	other := e.secondProject("100%_done")
	// The name filter is a literal, case-insensitive substring.
	if names := e.listNames(e.user, ProjectFilter{Name: "%_"}); len(names) != 1 || names[0] != "100%_done" {
		t.Fatalf("literal filter %v", names)
	}
	if names := e.listNames(e.user, ProjectFilter{Name: "DONE"}); len(names) != 1 {
		t.Fatalf("case-insensitive filter %v", names)
	}

	// A run accepted before archiving keeps its key; a schedule is due.
	before := e.enqueue("before", deepReview)
	if _, err := e.s.Cancel(e.ctx, e.user, before.ID); err != nil {
		t.Fatal(err)
	}
	sc := e.schedule("0 9 * * *", "UTC", "skip", "")
	due := ts("2030-01-02T09:00:00Z")
	e.setNext(sc.ID, due)

	changed, err := e.s.SetProjectArchived(e.ctx, manager, p, true)
	if err != nil || !changed {
		t.Fatalf("archive %v %v", changed, err)
	}
	if changed, err = e.s.SetProjectArchived(e.ctx, manager, p, true); err != nil || changed {
		t.Fatalf("archive again %v %v", changed, err)
	}
	if n := e.auditCount(AuditProjectArchived, p); n != 1 {
		t.Fatalf("archive audit rows %d", n)
	}
	if names := e.listNames(e.user, ProjectFilter{Archived: boolp(false)}); len(names) != 1 || names[0] != other.Name {
		t.Fatalf("default list %v", names)
	}
	if names := e.listNames(e.user, ProjectFilter{Archived: boolp(true)}); len(names) != 1 || names[0] != "결제 서비스" {
		t.Fatalf("archived list %v", names)
	}
	if names := e.listNames(e.user, ProjectFilter{}); len(names) != 2 {
		t.Fatalf("unfiltered list %v", names)
	}
	// Reading stays open.
	if got, err = e.s.GetProjectSummary(e.ctx, viewer, p); err != nil || got.ArchivedAt == nil {
		t.Fatalf("archived read %+v %v", got, err)
	}
	if _, err := e.s.GetRunView(e.ctx, viewer, before.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.Enqueue(e.ctx, runner, p, "after", json.RawMessage(deepReview)); !errors.Is(err, ErrProjectArchived) {
		t.Fatalf("enqueue in an archived project: %v", err)
	}
	if again, err := e.s.Enqueue(e.ctx, e.user, p, "before", json.RawMessage(deepReview)); err != nil || again.ID != before.ID {
		t.Fatalf("repeated key: %+v %v", again, err)
	}
	if _, _, err := e.s.RetryRun(e.ctx, runner, before.ID); !errors.Is(err, ErrProjectArchived) {
		t.Fatalf("retry in an archived project: %v", err)
	}
	e.materializeAt(due.Add(time.Second))
	e.wantOccurrences(sc.ID, "2030-01-02T09:00:00Z skipped/project_archived")
	// A run already accepted can still be cancelled; archiving cancels nothing.
	if _, err := e.s.Cancel(e.ctx, e.user, before.ID); err != nil {
		t.Fatalf("cancel after archiving: %v", err)
	}
	// Schedules: none created and none switched on while archived; switching
	// one off still works (archived is read-only for new work).
	if _, err := e.s.CreateSchedule(e.ctx, e.user, p, "archived-new", ScheduleInput{Cron: "0 9 * * *", Timezone: "UTC", Run: json.RawMessage(scheduleRun)}); !errors.Is(err, ErrProjectArchived) {
		t.Fatalf("schedule created in an archived project: %v", err)
	}
	off, on := false, true
	paused, err := e.s.UpdateSchedule(e.ctx, e.user, p, sc.ID, sc.Version, SchedulePatch{Enabled: &off})
	if err != nil {
		t.Fatalf("switch a schedule off while archived: %v", err)
	}
	if _, err := e.s.UpdateSchedule(e.ctx, e.user, p, sc.ID, paused.Version, SchedulePatch{Enabled: &on}); !errors.Is(err, ErrProjectArchived) {
		t.Fatalf("schedule switched on in an archived project: %v", err)
	}

	if changed, err = e.s.SetProjectArchived(e.ctx, e.user, p, false); err != nil || !changed {
		t.Fatalf("unarchive %v %v", changed, err)
	}
	if n := e.auditCount(AuditProjectUnarchived, p); n != 1 {
		t.Fatalf("unarchive audit rows %d", n)
	}
	if _, err := e.s.Enqueue(e.ctx, runner, p, "after", json.RawMessage(deepReview)); err != nil {
		t.Fatalf("enqueue after unarchive: %v", err)
	}
}

// TC-362: the run list is newest first, paged, readable by every member and
// hidden from non-members; each row carries the stored trigger, times,
// source revision and the newest report's verdict.
func TestListProjectRuns(t *testing.T) {
	e := newHistoryEnv(t)
	p := e.project.ID
	viewer, stranger := e.member(domain.RoleViewer), e.newUser()
	done := e.runWithReport(p, "r1", deepReview, "3", func(run string) []byte { return reportBody(t, run, "3", "succeeded", []string{"a.go"}) })
	queued := e.enqueue("r2", deepReview)
	sc := e.schedule("0 9 * * *", "UTC", "queue", "")
	due := ts("2030-01-02T09:00:00Z")
	e.setNext(sc.ID, due)
	e.materializeAt(due.Add(time.Second))
	scheduled := e.scheduledRun(sc.ID, due)

	if _, err := e.s.ListProjectRuns(e.ctx, stranger, p, "", 10); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("stranger: %v", err)
	}
	first, err := e.s.ListProjectRuns(e.ctx, viewer, p, "", 2)
	if err != nil || len(first.Items) != 2 || first.NextCursor == "" {
		t.Fatalf("first page %+v %v", first, err)
	}
	second, err := e.s.ListProjectRuns(e.ctx, viewer, p, first.NextCursor, 2)
	if err != nil || len(second.Items) != 1 || second.NextCursor != "" {
		t.Fatalf("second page %+v %v", second, err)
	}
	items := append(first.Items, second.Items...)
	if items[0].ID != scheduled || items[1].ID != queued.ID || items[2].ID != done {
		t.Fatalf("order %s %s %s", items[0].ID, items[1].ID, items[2].ID)
	}
	// TC-1775: each row names the kind of analysis its request asked for; a
	// request that names none leaves it unknown.
	for _, it := range items {
		if it.Profile == nil || *it.Profile != "deep-review" {
			t.Fatalf("profile of %s: %v", it.ID, it.Profile)
		}
	}
	bare := e.enqueue("r3", `{"source_policy":"latest_at_acquire","scope":{"kind":"full"}}`)
	if page, err := e.s.ListProjectRuns(e.ctx, viewer, p, "", 1); err != nil || page.Items[0].ID != bare.ID || page.Items[0].Profile != nil {
		t.Fatalf("a request without a profile: %+v %v", page, err)
	}
	if o := items[0].Origin; o == nil || o.ScheduleID != sc.ID || !o.ScheduledFor.Equal(due) {
		t.Fatalf("schedule origin %+v", o)
	}
	if q := items[1]; q.Origin != nil || q.StartedAt != nil || q.FinishedAt != nil || q.ReportRevision != nil || q.QualityVerdict != nil || q.SourceRevision != nil {
		t.Fatalf("queued row %+v", q)
	}
	d := items[2]
	var digest string
	if err := e.s.pool.QueryRow(e.ctx, "SELECT s.digest FROM runs r JOIN snapshots s ON s.id=r.snapshot_id WHERE r.id=$1", done).Scan(&digest); err != nil {
		t.Fatal(err)
	}
	if !d.Status.Terminal() || d.StartedAt == nil || d.FinishedAt == nil || d.FinishedAt.Before(*d.StartedAt) || d.StartedAt.Before(d.CreatedAt) ||
		d.ReportRevision == nil || *d.ReportRevision != 1 || d.QualityVerdict == nil || *d.QualityVerdict != "inconclusive" || d.SourceRevision == nil || *d.SourceRevision != digest {
		t.Fatalf("finished row %+v", d)
	}
	for _, bad := range []string{"!", "e30", strings.Repeat("a", 300)} {
		if _, err := e.s.ListProjectRuns(e.ctx, viewer, p, bad, 2); !errors.Is(err, domain.ErrInvalid) {
			t.Fatalf("cursor %q: %v", bad, err)
		}
	}
}

// TC-362: a run retried on its own snapshot reports the times of the attempt
// that produced its result: started_at is that attempt's lease, so the
// duration leaves out earlier attempts and the time spent queued between.
func TestRunHistoryTimesComeFromTheLastAttempt(t *testing.T) {
	e := newNodeEnv(t)
	a := e.enroll("a", e.root.ID)
	r, o := e.expiredOnNode(a, "r1")
	if _, err := e.s.ConfirmCleanupNode(e.ctx, a.id, o); err != nil {
		t.Fatal(err)
	}
	e.idle(a)
	if next, how, err := e.s.RetryRun(e.ctx, e.user, r.ID); err != nil || how != RetrySameRun || next.ID != r.ID {
		t.Fatalf("%v %v %v", next, how, err)
	}
	o2 := owner(a, e.claimOK(a, a.workers[0], "pinned"))
	if _, err := e.s.CompleteAttempt(e.ctx, a.id, o2, Completion{Outcome: "failed", Cleanup: "confirmed"}); err != nil {
		t.Fatal(err)
	}
	var first, last time.Time
	if err := e.s.pool.QueryRow(e.ctx, "SELECT min(created_at),max(created_at) FROM events WHERE run_id=$1 AND type='attempt.leased'", r.ID).Scan(&first, &last); err != nil || !last.After(first) {
		t.Fatalf("fixture: leases %v %v %v", first, last, err)
	}
	page, err := e.s.ListProjectRuns(e.ctx, e.user, e.project.ID, "", 5)
	if err != nil || len(page.Items) != 1 {
		t.Fatalf("%+v %v", page, err)
	}
	if got := page.Items[0].StartedAt; got == nil || !got.Equal(last) {
		t.Fatalf("started_at %v, want the last lease %v (first %v)", got, last, first)
	}
	// The run screen reads the same start as the history.
	view, err := e.s.GetRunView(e.ctx, e.user, r.ID)
	if err != nil || view.StartedAt == nil || !view.StartedAt.Equal(last) || view.StartedAt.Location() != time.UTC {
		t.Fatalf("run view started_at %v, want the last lease %v (%v)", view.StartedAt, last, err)
	}
}

// TC-360: in an archived project a recovery confirmation stands (the attempt
// and its reservation are released and the run fails) but the work is not
// queued again: RequeueError is ErrProjectArchived.
func TestArchivedProjectConfirmsRecoveryWithoutRequeue(t *testing.T) {
	e := newNodeEnv(t)
	a := e.enroll("a", e.root.ID)
	r, _ := e.expiredOnNode(a, "r1")
	if _, err := e.s.SetProjectArchived(e.ctx, e.user, e.project.ID, true); err != nil {
		t.Fatal(err)
	}
	e.idle(a)
	rec, err := e.s.ConfirmRecovery(e.ctx, UserPrincipal(e.user), r.ID)
	if err != nil || rec.Confirmed.Status != domain.RunFailed || rec.Requeued != nil || !errors.Is(rec.RequeueError, ErrProjectArchived) {
		t.Fatalf("%+v %v", rec, err)
	}
	if n := e.count("SELECT count(*) FROM runs WHERE project_id=$1", e.project.ID); n != 1 {
		t.Fatalf("runs %d after a refused requeue", n)
	}
}

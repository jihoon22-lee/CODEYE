package postgres

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/report"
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
	for _, bad := range []string{"", "   ", "a\x00b", "tab\tname", strings.Repeat("가", 67)} {
		if err := e.s.RenameProject(e.ctx, manager, p, bad); !errors.Is(err, domain.ErrInvalid) {
			t.Fatalf("name %q: %v", bad, err)
		}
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
	if n := e.auditCount(AuditProjectRenamed, p); n != 1 {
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

// TC-361: only the owner deletes; a run that can still change blocks it;
// deletion removes every row of the project in one transaction, frees only
// the contents no other project references, keeps the audit log and adds a
// project.deleted row; another project is untouched.
func TestDeleteProjectRemovesEverything(t *testing.T) {
	e := newHistoryEnv(t)
	p := e.project.ID
	f := reportFinding("f1", "a.go", 5)
	run := e.runWithReport(p, "r1", deepReview, "3", func(run string) []byte { return reportBody(t, run, "3", "succeeded", []string{"a.go"}, f) })
	verify := func(body []byte) error {
		var r report.Report
		if json.Unmarshal(body, &r) != nil || len(r.Findings) == 0 {
			return domain.ErrInvalid
		}
		return nil
	}
	if _, _, err := e.s.SetFindingReview(e.ctx, e.user, p, ReviewRequest{Fingerprint: f.Fingerprint, Disposition: "false_positive", Reason: "사유", RunID: run, ReportRevision: 1,
		FindingID: "f1", Key: "k", Digest: domain.Digest([]byte("k")), Verify: verify}); err != nil {
		t.Fatal(err)
	}
	viewer, manager, stranger := e.member(domain.RoleViewer), e.member(domain.RoleManager), e.newUser()
	// A schedule whose occurrence made a run.
	sc := e.schedule("0 9 * * *", "UTC", "skip", "")
	due := ts("2030-01-02T09:00:00Z")
	e.setNext(sc.ID, due)
	e.materializeAt(due.Add(time.Second))
	scheduled := e.scheduledRun(sc.ID, due)
	// A run a node is working on, which holds a reservation and gets a
	// cancel command.
	e.idle(e.node)
	o, working := e.startRun(e.node, e.node.workers[0])
	if working == scheduled {
		e.endRun(scheduled)
	}
	shared := domain.Digest([]byte("shared stdout"))
	own := domain.Digest([]byte("own stdout"))
	e.artifact(e.node, o, "stdout", shared)
	e.artifact(e.node, o, "stdout", own)
	// Another project holds the shared content.
	other := e.secondProject("other")
	e.enqueueIn(other.ID, "o1")
	e.idle(e.node)
	o2, _ := e.startRun(e.node, e.node.workers[1])
	e.artifact(e.node, o2, "stdout", shared)
	// Pull-request comment and webhook delivery rows of the project.
	sqlExec(t, e.s, `INSERT INTO pull_request_comments(run_id,project_id,repository,number,head_sha,state) VALUES($1,$2,'github.com/acme/widget',7,$3,'pending')`, run, p, strings.Repeat("2", 40))
	sqlExec(t, e.s, `INSERT INTO github_webhook_deliveries(project_id,delivery_id,digest,event,actor_id,repository_id,repository,source_host,pull_number,head_sha,comment_id,commenter,commenter_id,request_id,status,run_id)
		VALUES($1,$2,$3,'pull_request',$4,1,'acme/widget','github.com',7,$5,0,'',0,'req_000000000000000000000000','enqueued',$6)`, p, domain.NewID(), strings.Repeat("a", 64), e.user, strings.Repeat("2", 40), run)

	for who, want := range map[string]error{viewer: domain.ErrForbidden, manager: domain.ErrForbidden, stranger: domain.ErrNotFound} {
		if _, err := e.s.DeleteProject(e.ctx, who, p); !errors.Is(err, want) {
			t.Fatalf("delete by %s: %v, want %v", who, err, want)
		}
	}
	if _, err := e.s.DeleteProject(e.ctx, e.user, p); !errors.Is(err, ErrProjectBusy) {
		t.Fatalf("delete with a running run: %v", err)
	}
	if _, err := e.s.Cancel(e.ctx, e.user, working); err != nil {
		t.Fatal(err)
	}
	e.idle(e.node) // the heartbeat delivers the cancel command
	if _, err := e.s.CompleteAttempt(e.ctx, e.node.id, o, Completion{Outcome: "cancelled", Cleanup: "confirmed"}); err != nil {
		t.Fatal(err)
	}
	for _, r := range []string{scheduled, working} {
		if v, err := e.s.GetRun(e.ctx, e.user, r); err == nil && !v.Status.Terminal() {
			e.endRun(r)
		}
	}
	auditBefore := e.count("SELECT count(*) FROM audit_events WHERE project_id=$1", p)
	runsBefore := e.count("SELECT count(*) FROM runs WHERE project_id=$1", p)
	if e.count("SELECT count(*) FROM node_commands c JOIN attempts a ON a.id=c.attempt_id JOIN runs r ON r.id=a.run_id WHERE r.project_id=$1", p) == 0 {
		t.Fatal("fixture: no node command to delete")
	}

	d, err := e.s.DeleteProject(e.ctx, e.user, p)
	if err != nil {
		t.Fatal(err)
	}
	if d.Name != e.project.Name || d.Runs != int64(runsBefore) || runsBefore < 2 {
		t.Fatalf("deletion %+v", d)
	}
	freed := map[string]bool{}
	for _, b := range d.FreedBlobs {
		freed[b.SHA256] = true
	}
	if !freed[own] || freed[shared] {
		t.Fatalf("freed %v", freed)
	}
	for table, q := range map[string]string{
		"projects":                  "SELECT count(*) FROM projects WHERE id=$1",
		"project_revisions":         "SELECT count(*) FROM project_revisions WHERE project_id=$1",
		"project_members":           "SELECT count(*) FROM project_members WHERE project_id=$1",
		"project_dispatch":          "SELECT count(*) FROM project_dispatch WHERE project_id=$1",
		"runs":                      "SELECT count(*) FROM runs WHERE project_id=$1",
		"artifacts":                 "SELECT count(*) FROM artifacts WHERE project_id=$1",
		"evidence":                  "SELECT count(*) FROM evidence WHERE project_id=$1",
		"reports":                   "SELECT count(*) FROM reports WHERE project_id=$1",
		"finding_reviews":           "SELECT count(*) FROM finding_reviews WHERE project_id=$1",
		"schedules":                 "SELECT count(*) FROM schedules WHERE project_id=$1",
		"snapshots":                 "SELECT count(*) FROM snapshots WHERE project_id=$1",
		"pull_request_comments":     "SELECT count(*) FROM pull_request_comments WHERE project_id=$1",
		"github_webhook_deliveries": "SELECT count(*) FROM github_webhook_deliveries WHERE project_id=$1",
	} {
		if n := e.count(q, p); n != 0 {
			t.Errorf("%s: %d rows left", table, n)
		}
	}
	// Rows keyed by run, attempt or schedule: nothing refers to a missing parent.
	for table, q := range map[string]string{
		"attempts":              "SELECT count(*) FROM attempts a WHERE NOT EXISTS(SELECT 1 FROM runs r WHERE r.id=a.run_id)",
		"events":                "SELECT count(*) FROM events x WHERE NOT EXISTS(SELECT 1 FROM runs r WHERE r.id=x.run_id)",
		"tasks":                 "SELECT count(*) FROM tasks x WHERE NOT EXISTS(SELECT 1 FROM runs r WHERE r.id=x.run_id)",
		"report_rejections":     "SELECT count(*) FROM report_rejections x WHERE NOT EXISTS(SELECT 1 FROM runs r WHERE r.id=x.run_id)",
		"schedule_occurrences":  "SELECT count(*) FROM schedule_occurrences x WHERE NOT EXISTS(SELECT 1 FROM schedules s WHERE s.id=x.schedule_id)",
		"node_commands":         "SELECT count(*) FROM node_commands x WHERE x.attempt_id IS NOT NULL AND NOT EXISTS(SELECT 1 FROM attempts a WHERE a.id=x.attempt_id)",
		"capacity_reservations": "SELECT count(*) FROM capacity_reservations x WHERE NOT EXISTS(SELECT 1 FROM attempts a WHERE a.id=x.attempt_id)",
		"attempt_client_events": "SELECT count(*) FROM attempt_client_events x WHERE NOT EXISTS(SELECT 1 FROM attempts a WHERE a.id=x.attempt_id)",
		"snapshot_locations":    "SELECT count(*) FROM snapshot_locations x WHERE NOT EXISTS(SELECT 1 FROM snapshots s WHERE s.id=x.snapshot_id)",
	} {
		if n := e.count(q); n != 0 {
			t.Errorf("%s: %d orphan rows", table, n)
		}
	}
	// The audit log keeps every row and records the deletion.
	if n := e.count("SELECT count(*) FROM audit_events WHERE project_id=$1", p); n != auditBefore+1 {
		t.Fatalf("audit rows %d, want %d", n, auditBefore+1)
	}
	var actor, name string
	if err := e.s.pool.QueryRow(e.ctx, "SELECT actor_user_id::text,detail->>'name' FROM audit_events WHERE action='project.deleted' AND target_id=$1", p).Scan(&actor, &name); err != nil || actor != e.user || name != e.project.Name {
		t.Fatalf("deletion audit %s %s %v", actor, name, err)
	}
	if _, err := e.s.GetProjectSummary(e.ctx, e.user, p); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("deleted project read: %v", err)
	}
	if _, err := e.s.DeleteProject(e.ctx, e.user, p); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("second delete: %v", err)
	}
	// The other project and its shared content stay.
	if n := e.count("SELECT count(*) FROM artifacts WHERE sha256=$1", shared); n != 1 {
		t.Fatalf("shared artifact rows %d", n)
	}
	if _, err := e.s.GetProjectSummary(e.ctx, e.user, other.ID); err != nil {
		t.Fatal(err)
	}
	// Outside a purge the immutable tables still refuse a delete.
	if _, err := e.s.pool.Exec(e.ctx, "DELETE FROM events"); err == nil {
		t.Fatal("events deleted outside a purge")
	}
	if _, err := e.s.pool.Exec(e.ctx, "DELETE FROM audit_events"); err == nil {
		t.Fatal("audit rows deleted")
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

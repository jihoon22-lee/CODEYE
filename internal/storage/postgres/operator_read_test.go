package postgres

import (
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/nodeproto"
)

// TC-375: the operator CLI lists and reads runs and exports reports of
// projects it is not a member of; an export is audited as operator_cli, an
// unknown run or project is not found, and a deleted project is hidden.
func TestOperatorReadsRunsAndReports(t *testing.T) {
	e := newNodeEnv(t)
	n := e.enroll("a", e.root.ID)
	e.idle(n)
	sa := string(domain.StageStaticAnalysis)

	e.enqueue("done", deepReview)
	o, done := e.startRun(n, n.workers[0])
	tasks := e.plan(n, o, true, taskDecl{"vet", sa})
	e.move(n, o, tasks["vet"], "running", "")
	e.move(n, o, tasks["vet"], "succeeded", "")
	e.mustEvent(n, o, nodeproto.EventRunAdvance, nodeproto.RunAdvancePayload{Status: "finalizing"})
	e.complete(n, o, "succeeded")
	e.publish(o, done, "partial")
	queued := e.enqueue("queued", deepReview)

	// The operator is no member of the project and is not a user at all.
	runs, err := e.s.OperatorRuns(e.ctx, "", 10)
	if err != nil || len(runs) != 2 || runs[0].ID != queued.ID || runs[1].ID != done {
		t.Fatalf("%+v %v", runs, err)
	}
	if runs[0].ReportRevision != nil || runs[1].ReportRevision == nil || *runs[1].ReportRevision != 1 || runs[1].ProjectName != e.project.Name {
		t.Fatalf("report columns %+v %+v", runs[0], runs[1])
	}
	if one, err := e.s.OperatorRuns(e.ctx, e.project.ID, 1); err != nil || len(one) != 1 || one[0].ID != queued.ID {
		t.Fatalf("limit: %+v %v", one, err)
	}
	if _, err := e.s.OperatorRuns(e.ctx, domain.NewID(), 10); err != domain.ErrNotFound {
		t.Fatalf("unknown project: %v", err)
	}
	if _, err := e.s.OperatorRuns(e.ctx, "", 0); err != domain.ErrInvalid {
		t.Fatalf("limit 0: %v", err)
	}

	v, name, err := e.s.OperatorRunView(e.ctx, done)
	if err != nil || v.ID != done || name != e.project.Name || v.LatestReport == nil || v.TotalTasks != 1 || v.CompletedTasks != 1 {
		t.Fatalf("%+v %q %v", v, name, err)
	}
	if _, _, err := e.s.OperatorRunView(e.ctx, domain.NewID()); err != domain.ErrNotFound {
		t.Fatalf("unknown run: %v", err)
	}

	rec, err := e.s.OperatorReport(e.ctx, done, 0)
	if err != nil || rec.Revision != 1 || rec.RunID != done {
		t.Fatalf("%+v %v", rec, err)
	}
	if e.count("SELECT count(*) FROM audit_events WHERE action='report.exported'") != 0 {
		t.Fatal("reading a report is audited before it was delivered")
	}
	if err := e.s.OperatorAuditExport(e.ctx, rec, ReportExport{Format: "markdown"}); err != nil {
		t.Fatal(err)
	}
	if e.count("SELECT count(*) FROM audit_events WHERE action='report.exported' AND actor_kind='operator_cli' AND target_id=$1 AND detail->>'format'='markdown' AND detail->>'include_code'='false'", rec.ID) != 1 {
		t.Fatal("the export is not audited as the operator")
	}
	if _, err := e.s.OperatorReport(e.ctx, done, 2); err != domain.ErrNotFound {
		t.Fatalf("unknown revision: %v", err)
	}
	if _, err := e.s.OperatorReport(e.ctx, queued.ID, 0); err != domain.ErrNotFound {
		t.Fatalf("run without a report: %v", err)
	}

	sqlExec(t, e.s, "UPDATE projects SET deleted_at=clock_timestamp() WHERE id=$1", e.project.ID)
	if runs, err := e.s.OperatorRuns(e.ctx, "", 10); err != nil || len(runs) != 0 {
		t.Fatalf("deleted project listed: %+v %v", runs, err)
	}
	if _, _, err := e.s.OperatorRunView(e.ctx, done); err != domain.ErrNotFound {
		t.Fatalf("deleted project's run: %v", err)
	}
	if _, err := e.s.OperatorReport(e.ctx, done, 0); err != domain.ErrNotFound {
		t.Fatalf("deleted project's report: %v", err)
	}
}

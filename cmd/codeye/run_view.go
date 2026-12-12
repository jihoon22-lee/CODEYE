package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"text/tabwriter"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/httpapi"
	"github.com/jihoon22-lee/CODEYE/internal/nodeproto"
	"github.com/jihoon22-lee/CODEYE/internal/report"
	"github.com/jihoon22-lee/CODEYE/internal/storage/postgres"
)

// `codeye run list|status|report` (docs/OPERATIONS.md#실행-보기): the operator
// on the service machine reads runs and reports of every project through the
// installation's database (--config, default as for codeye status) without a
// browser session. A report is exported through httpapi.RenderReport, the
// same validation and rendering as GET /runs/{id}/report.

const (
	defaultRunListLimit = 20
	maxRunListLimit     = 1000
)

// runViewCommand handles run list, status and report; args follow the word
// "run" (args[0] is the subcommand).
func runViewCommand(ctx context.Context, args []string, out, stderr io.Writer) int {
	ctx, rest, ok := withConfigArg(ctx, args[1:], stderr)
	if !ok {
		return 2
	}
	switch args[0] {
	case "list":
		return runList(ctx, rest, out, stderr)
	case "status":
		return runStatus(ctx, rest, out, stderr)
	default:
		return runReport(ctx, rest, out, stderr)
	}
}

// runArgument splits "RUN_ID [flags]" and checks the ID.
func runArgument(name string, args []string, stderr io.Writer) (id string, flags []string, ok bool) {
	if len(args) == 0 || strings.HasPrefix(args[0], "-") {
		fmt.Fprintf(stderr, "usage: codeye run %s RUN_ID [options]; use codeye --help\n", name)
		return "", nil, false
	}
	if !domain.ValidID(args[0]) {
		fmt.Fprintln(stderr, "RUN_ID must be a run ID (codeye run list shows them)")
		return "", nil, false
	}
	return args[0], args[1:], true
}

func runList(ctx context.Context, args []string, out, stderr io.Writer) int {
	var project, format string
	limit := defaultRunListLimit
	if !parse("run list", args, stderr, func(fs *flag.FlagSet) {
		fs.StringVar(&project, "project", "", "")
		fs.IntVar(&limit, "limit", defaultRunListLimit, "")
		fs.StringVar(&format, "format", "text", "")
	}) {
		return 2
	}
	if format != "text" && format != "json" {
		fmt.Fprintln(stderr, "--format must be text or json")
		return 2
	}
	if limit < 1 || limit > maxRunListLimit || (project != "" && !domain.ValidID(project)) {
		fmt.Fprintf(stderr, "--limit must be 1..%d and --project a project ID\n", maxRunListLimit)
		return 2
	}
	return withStore(ctx, stderr, func(ctx context.Context, s *postgres.Store) int {
		runs, err := s.OperatorRuns(ctx, project, limit)
		if err != nil {
			return runReadError(err, "project", stderr)
		}
		if format == "json" {
			items := make([]map[string]any, 0, len(runs))
			for _, r := range runs {
				items = append(items, map[string]any{"id": r.ID, "project_id": r.ProjectID, "project_name": r.ProjectName, "status": string(r.Status),
					"created_at": r.CreatedAt, "report_revision": r.ReportRevision, "quality_verdict": r.QualityVerdict, "basis_run_id": r.BasisRunID})
			}
			_ = printJSON(out, map[string]any{"items": items})
			return 0
		}
		if len(runs) == 0 {
			fmt.Fprintln(out, "no runs")
			return 0
		}
		w := tabwriter.NewWriter(out, 0, 2, 2, ' ', 0)
		fmt.Fprintln(w, "RUN\tSTATUS\tPROJECT\tCREATED\tREPORT")
		for _, r := range runs {
			rep := "-"
			if r.ReportRevision != nil {
				rep = fmt.Sprintf("r%d %s", *r.ReportRevision, *r.QualityVerdict)
			} else if r.BasisRunID != nil {
				// A skipped run: the earlier run's report stands.
				rep = "same as " + *r.BasisRunID
			}
			fmt.Fprintf(w, "%s\t%s\t%s (%s)\t%s\t%s\n", r.ID, r.Status, r.ProjectName, r.ProjectID, r.CreatedAt.Format("2006-01-02 15:04:05Z"), rep)
		}
		_ = w.Flush()
		return 0
	})
}

func runStatus(ctx context.Context, args []string, out, stderr io.Writer) int {
	id, flags, ok := runArgument("status", args, stderr)
	if !ok {
		return 2
	}
	var format string
	if !parse("run status", flags, stderr, func(fs *flag.FlagSet) { fs.StringVar(&format, "format", "text", "") }) {
		return 2
	}
	if format != "text" && format != "json" {
		fmt.Fprintln(stderr, "--format must be text or json")
		return 2
	}
	return withStore(ctx, stderr, func(ctx context.Context, s *postgres.Store) int {
		v, project, err := s.OperatorRunView(ctx, id)
		if err != nil {
			return runReadError(err, "run", stderr)
		}
		if format == "json" {
			_ = printJSON(out, httpapi.RunDocument(v))
			return 0
		}
		printRunStatus(out, v, project)
		return 0
	})
}

// recoveryStateText says what the node that ran an attempt answered to the
// operator's confirmation of its recovery (A110), with how it verified.
func recoveryStateText(state string, code, verification *string, alive int) string {
	why, how := "", ""
	if code != nil {
		why = *code
	}
	if verification != nil {
		how = *verification
	}
	switch state {
	case nodeproto.RecoveryPending:
		return "the node has not acknowledged the confirmation yet; its working copy stays protected until it does"
	case nodeproto.RecoveryAcknowledged:
		return "acknowledged by the node (verification " + how + "): " + verificationNote(how) + "; its working copy is no longer kept (retention removes it a full period after the confirmation)"
	case nodeproto.RecoveryProcessesAlive:
		return fmt.Sprintf("recovery_processes_alive: %d recorded process(es) of the attempt are still alive on the node; its working copy stays protected (the node checks again every minute)", alive)
	case nodeproto.RecoveryUnverifiable:
		return "unverifiable (" + why + "): the node cannot verify this attempt on its own and keeps protecting its working copy; check by hand on the node, then codeye cleanup --close-recovered-attempt ATTEMPT_ID --operator-checked"
	}
	return "rejected by the node (" + why + "): it did not run this attempt as recorded; its working copy stays protected"
}

// recoveryCauseText says why a recovery_required run waits (A139).
func recoveryCauseText(cause string) string {
	switch cause {
	case postgres.RecoveryCauseLeaseExpired:
		return "the node stopped answering and the attempt's lease expired; whether its processes ended is unknown"
	case postgres.RecoveryCauseCleanupUnconfirmed:
		return "the node reported the attempt's end but could not confirm that every process it started had ended"
	}
	return "cause " + cause
}

// recoveryOnConfirmText says what codeye run recover --confirm-cleanup does
// to the run (A140).
func recoveryOnConfirmText(on string) string {
	switch on {
	case postgres.RecoveryOnConfirmFinish:
		return "the run finished its tasks; confirming ends the run with its report and nothing runs again. The report is published while the run waits, or after the confirmation when the result manifest did not record the uncertain cleanup"
	case postgres.RecoveryOnConfirmRetry:
		return "the run is marked failed and queued again"
	}
	return on
}

// cleanupNoteText says what a cleanup note code means.
func cleanupNoteText(code string) string {
	switch code {
	case "escaped_descendant_alive":
		return "a descendant that left the process group was still alive after the wait; it is never signalled"
	case "output_pipe_held_open":
		return "something still held the output pipe open after the process group was empty"
	case "main_process_not_reaped":
		return "the main process could not be reaped"
	case "process_group_still_present":
		return "processes of the group were still alive after the main process was reaped"
	case "processes_remain_after_kill":
		return "processes remained after the forced kill"
	case "proc_scan_failed":
		return "/proc could not be read to check the process tree"
	case "containment_query_failed":
		return "the process group could not be checked after the main process exited"
	case "termination_not_confirmed":
		return "termination was not confirmed"
	case "terminate_job_failed", "job_query_failed", "job_processes_remain_after_kill", "job_processes_remain", "suspended_process_not_reaped":
		return "the Windows job object could not be confirmed empty"
	case nodeproto.CleanupNoteSourceAcquireUnfinished:
		return "the source acquisition was started but its end was never recorded"
	case nodeproto.CleanupNoteSourceAcquireUncertain:
		return "the source acquisition ended without confirming its Git processes gone"
	case nodeproto.CleanupNoteProcessEndNotRecorded:
		return "a started process has no recorded end"
	case nodeproto.CleanupNoteJournalTorn:
		return "the node's journal had a torn tail; records may be missing"
	case nodeproto.CleanupNoteNotRecorded:
		return "the process ended uncertain without a recorded reason"
	}
	return "unknown code"
}

// verificationNote says what the verification of an acknowledgement covered
// and, when it was less than a full check, what it did not.
func verificationNote(v string) string {
	switch v {
	case nodeproto.VerifiedIdentityAndGroup:
		return "every recorded process of the attempt and its worker is gone and their process groups are empty"
	case nodeproto.VerifiedIdentityWindowsJob:
		return "every recorded process of the attempt and its worker is gone; descendants inside the job object were not checked (it cannot be listed after the agent restarted)"
	case nodeproto.VerifiedOperatorAsserted:
		return "an operator asserted on the node that they checked by hand; the node did not verify it"
	case nodeproto.VerifiedAlreadyConfirmed:
		return "the attempt was already closed (by the node's own confirmation or an earlier operator confirmation)"
	}
	return "verification not described"
}

// printRunStatus is the text form of codeye run status.
func printRunStatus(out io.Writer, v postgres.RunView, project string) {
	fmt.Fprintf(out, "run      %s\nproject  %s (%s)\nstatus   %s\ncreated  %s\n", v.ID, project, v.ProjectID, v.Status, v.CreatedAt.Format("2006-01-02 15:04:05Z"))
	if v.TotalTasks > 0 {
		fmt.Fprintf(out, "tasks    %d of %d finished\n", v.CompletedTasks, v.TotalTasks)
	}
	if v.WaitingReason != nil {
		fmt.Fprintf(out, "waiting  %s\n", *v.WaitingReason)
	}
	switch o := v.Origin; {
	case o == nil:
	case o.Webhook:
		fmt.Fprintln(out, "trigger  webhook")
	default:
		fmt.Fprintf(out, "trigger  schedule %s\n", o.ScheduleID)
		// Why a scheduled run analysed instead of skipping as unchanged.
		if v.InputsReason != nil {
			fmt.Fprintf(out, "inputs   analysed, not skipped: %s\n", *v.InputsReason)
		}
	}
	if rec := v.Recovery; rec != nil {
		fmt.Fprintf(out, "recovery attempt %s: %s\n", rec.AttemptID, recoveryCauseText(rec.Cause))
		if rec.Cause == postgres.RecoveryCauseCleanupUnconfirmed && len(rec.CleanupNotes) == 0 {
			fmt.Fprintln(out, "         reason not recorded (a node that predates cleanup notes)")
		}
		for _, n := range rec.CleanupNotes {
			task := "attempt"
			if n.TaskKey != "" {
				task = "task " + n.TaskKey
			}
			fmt.Fprintf(out, "         %s: %s (%s)\n", task, n.Code, cleanupNoteText(n.Code))
		}
		fmt.Fprintf(out, "         on confirm: %s\n", recoveryOnConfirmText(rec.OnConfirm))
	}
	for _, o := range v.OperatorRecoveries {
		node := o.NodeID
		if o.NodeName != nil {
			node = *o.NodeName
		}
		fmt.Fprintf(out, "recovery attempt %s on node %s: %s\n", o.AttemptID, node, recoveryStateText(o.NodeState, o.NodeCode, o.Verification, o.ProcessesAlive))
	}
	switch k := v.Skip; {
	case v.LatestReport != nil:
		r := v.LatestReport
		fmt.Fprintf(out, "report   revision %d, %s, quality %s (codeye run report %s --format markdown)\n", r.Revision, r.Status, r.QualityVerdict, v.ID)
	case k != nil:
		// Skipped: nothing that could change the result changed since
		// the basis run, whose report stands.
		fmt.Fprintf(out, "skipped  %s; run %s", k.Reason, k.BasisRunID)
		if k.BasisReportRevision != nil {
			fmt.Fprintf(out, " report revision %d stands (codeye run report %s --format markdown)\n", *k.BasisReportRevision, k.BasisRunID)
		} else {
			fmt.Fprintln(out, " has no report any more")
		}
		fmt.Fprintln(out, "report   none (skipped)")
	case v.Status.Terminal():
		fmt.Fprintln(out, "report   none")
	default:
		fmt.Fprintln(out, "report   none yet")
	}
}

func runReport(ctx context.Context, args []string, out, stderr io.Writer) int {
	id, flags, ok := runArgument("report", args, stderr)
	if !ok {
		return 2
	}
	var format, output, detail string
	var revision int
	var includeCode bool
	if !parse("run report", flags, stderr, func(fs *flag.FlagSet) {
		fs.StringVar(&format, "format", report.FormatMarkdown, "")
		fs.StringVar(&output, "output", "", "")
		fs.StringVar(&detail, "detail", report.DetailSummary, "")
		fs.IntVar(&revision, "revision", 0, "")
		fs.BoolVar(&includeCode, "include-code", false, "")
	}) {
		return 2
	}
	if format != report.FormatJSON && format != report.FormatMarkdown && format != report.FormatHTML && format != report.FormatSARIF {
		fmt.Fprintln(stderr, "--format must be markdown, html, json or sarif")
		return 2
	}
	if !report.ValidDetail(detail) || revision < 0 || revision > 1_000_000 {
		fmt.Fprintln(stderr, "--detail must be summary or full and --revision a positive integer")
		return 2
	}
	return withStore(ctx, stderr, func(ctx context.Context, s *postgres.Store) int {
		rec, err := s.OperatorReport(ctx, id, revision)
		if err != nil {
			return runReadError(err, "report", stderr)
		}
		doc, err := httpapi.RenderReport(rec, format, includeCode, detail)
		if err != nil {
			fmt.Fprintln(stderr, "the stored report failed validation or could not be rendered; nothing was written")
			return 1
		}
		if code := emitReport(out, stderr, output, doc, rec.Revision); code != 0 {
			return code
		}
		// The export is audited once it has been delivered; a report that
		// failed validation, or an output file that was refused, leaves no row.
		if err := s.OperatorAuditExport(ctx, rec, postgres.ReportExport{Format: format, IncludeCode: includeCode}); err != nil {
			fmt.Fprintln(stderr, "the report was written, but the export could not be recorded in the audit log:", err)
			return 1
		}
		return 0
	})
}

// emitReport writes the rendered report to out, or to the file output. The
// file may hold source code (--include-code) or findings: it is created 0600
// and an existing file is never replaced.
func emitReport(out, stderr io.Writer, output string, doc httpapi.RenderedReport, revision int) int {
	if output == "" {
		if _, err := out.Write(doc.Body); err != nil {
			fmt.Fprintln(stderr, "cannot write the report")
			return 1
		}
		return 0
	}
	f, err := os.OpenFile(output, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		if errors.Is(err, os.ErrExist) {
			fmt.Fprintf(stderr, "%s already exists; choose another --output or remove it\n", output)
		} else {
			fmt.Fprintf(stderr, "cannot create %s\n", output)
		}
		return 1
	}
	if _, err := f.Write(doc.Body); err != nil {
		_ = f.Close()
		_ = os.Remove(output)
		fmt.Fprintf(stderr, "cannot write %s\n", output)
		return 1
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(output)
		fmt.Fprintf(stderr, "cannot write %s\n", output)
		return 1
	}
	fmt.Fprintf(out, "wrote %s (report revision %d, sha256 %s)\n", output, revision, doc.Digest)
	return 0
}

// runReadError prints why a read of what ("run", "project", "report") failed.
func runReadError(err error, what string, stderr io.Writer) int {
	switch {
	case errors.Is(err, domain.ErrNotFound):
		if what == "report" {
			fmt.Fprintln(stderr, "no such run, or it has no published report revision")
		} else {
			fmt.Fprintf(stderr, "%s not found\n", what)
		}
	case errors.Is(err, domain.ErrInvalid):
		fmt.Fprintf(stderr, "invalid %s\n", what)
	default:
		fmt.Fprintln(stderr, "cannot read:", err)
	}
	return 1
}

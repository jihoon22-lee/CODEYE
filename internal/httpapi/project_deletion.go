package httpapi

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/storage/postgres"
)

// Background project deletion (docs/API.md#프로젝트-관리, decision A98).

// deletionView is one deletion and its progress.
type deletionView struct {
	ProjectID   string    `json:"project_id"`
	ProjectName string    `json:"project_name"`
	RequestedAt time.Time `json:"requested_at"`
	// State is running, failed or completed; Phase the step it is in.
	State string `json:"state"`
	Phase string `json:"phase"`
	// Step and Steps: the table being deleted in phase deleting_rows.
	Step         int     `json:"step"`
	Steps        int     `json:"steps"`
	RunsTotal    int64   `json:"runs_total"`
	RowsDeleted  int64   `json:"rows_deleted"`
	FilesTotal   int64   `json:"files_total"`
	FilesRemoved int64   `json:"files_removed"`
	FilesKept    int64   `json:"files_kept"`
	FilesFailed  int64   `json:"files_failed"`
	Retries      int     `json:"retries"`
	Waiting      *string `json:"waiting_reason"`
	Failure      *string `json:"failure_reason"`
	// ConflictTable names the table whose new row made the row phase start
	// again (failure rows_keep_appearing names the writer that kept adding).
	ConflictTable *string `json:"conflict_table"`
	// BlockingRuns wait for a recovery confirmation (waiting_reason
	// run_recovery_required).
	BlockingRuns []string   `json:"blocking_runs"`
	UpdatedAt    time.Time  `json:"updated_at"`
	FinishedAt   *time.Time `json:"finished_at"`
}

func viewDeletion(d postgres.ProjectDeletion) deletionView {
	runs := d.BlockingRuns
	if runs == nil {
		runs = []string{}
	}
	return deletionView{ProjectID: d.ProjectID, ProjectName: d.ProjectName, RequestedAt: d.RequestedAt, State: d.State, Phase: d.Phase,
		Step: d.Step, Steps: d.Steps, RunsTotal: d.RunsTotal, RowsDeleted: d.RowsDeleted, FilesTotal: d.FilesTotal, FilesRemoved: d.FilesRemoved,
		FilesKept: d.FilesKept, FilesFailed: d.FilesFailed, Retries: d.Retries, Waiting: d.WaitingReason, Failure: d.FailureReason,
		ConflictTable: d.ConflictTable, BlockingRuns: runs, UpdatedAt: d.UpdatedAt, FinishedAt: d.FinishedAt}
}

// deleteProject is DELETE /projects/{id} (owner only). It marks the project
// as being deleted (hidden at once, no new run), cancels its runs and
// answers 202 with the deletion; the rows and files go in the background
// (deletionLoop). The same request again answers the same deletion.
func (s *Server) deleteProject(q *request) {
	ctx, cancel := q.ctx()
	defer cancel()
	d, created, err := s.store.RequestProjectDeletion(ctx, q.session.UserID, q.params[0])
	if err != nil {
		s.storeError(q, err)
		return
	}
	if created {
		// Deliveries for the project stop now (its configuration file goes).
		s.removeWebhookConfig(d.ProjectID)
	}
	s.kickDeletions()
	writeJSON(q.w, http.StatusAccepted, viewDeletion(d))
}

// listProjectDeletions is GET /project-deletions: the deletions of projects
// the user owns or asked to delete (an administrator sees all).
func (s *Server) listProjectDeletions(q *request) {
	if !onlyQuery(q) {
		return
	}
	ctx, cancel := q.ctx()
	defer cancel()
	list, err := s.store.ProjectDeletions(ctx, q.session.UserID, q.session.IsAdmin)
	if err != nil {
		s.storeError(q, err)
		return
	}
	items := make([]deletionView, 0, len(list))
	for _, d := range list {
		items = append(items, viewDeletion(d))
	}
	writeJSON(q.w, http.StatusOK, map[string]any{"items": items})
}

// getProjectDeletion is GET /project-deletions/{id}.
func (s *Server) getProjectDeletion(q *request) {
	ctx, cancel := q.ctx()
	defer cancel()
	d, err := s.store.ProjectDeletionOf(ctx, q.session.UserID, q.params[0], q.session.IsAdmin)
	if err != nil {
		s.storeError(q, err)
		return
	}
	writeJSON(q.w, http.StatusOK, viewDeletion(d))
}

// retryProjectDeletion is POST /project-deletions/{id}/retry: a failed
// deletion runs again from where it stopped.
func (s *Server) retryProjectDeletion(q *request) {
	ctx, cancel := q.ctx()
	defer cancel()
	d, err := s.store.RetryProjectDeletion(ctx, q.session.UserID, q.params[0], q.session.IsAdmin)
	if err != nil {
		s.storeError(q, err)
		return
	}
	s.kickDeletions()
	writeJSON(q.w, http.StatusOK, viewDeletion(d))
}

// kickDeletions asks the deletion loop for an early pass (non-blocking).
func (s *Server) kickDeletions() {
	if s.deletionKick == nil {
		return
	}
	select {
	case s.deletionKick <- struct{}{}:
	default:
	}
}

// deletionPass bounds one pass of the deletion loop: units run back to back
// until none is left or the pass has run this long, so a small project goes
// in one pass and a large one in many without holding anything between.
const deletionPass = 3 * time.Second

// removeArtifact deletes one stored content (nil without an artifact store).
func (s *Server) removeArtifact() postgres.FileRemover {
	if s.artifacts == nil {
		return nil
	}
	return s.artifacts.Remove
}

// deletionLoop advances project deletions until ctx ends. Every unit is
// its own short transaction on a row lock (postgres.AdvanceProjectDeletion),
// so several controllers may run it and a restart resumes.
func (s *Server) deletionLoop(ctx context.Context) {
	t := time.NewTicker(s.deletionEvery)
	defer t.Stop()
	for {
		s.deletionPass(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-s.deletionKick:
		}
	}
}

func (s *Server) deletionPass(ctx context.Context) {
	end := time.Now().Add(deletionPass)
	waiting := map[string]bool{}
	for time.Now().Before(end) && ctx.Err() == nil {
		uctx, cancel := context.WithTimeout(ctx, storeTimeout)
		u, err := s.store.AdvanceProjectDeletion(uctx, s.removeArtifact())
		cancel()
		if err != nil {
			if ctx.Err() == nil && !errors.Is(err, context.Canceled) {
				s.log.Warn("project deletion unit failed", "project_id", u.ProjectID, "phase", u.Phase, "error_class", errorClass(err))
			}
			return
		}
		switch {
		case !u.Worked:
			return
		case u.Finished:
			s.log.Info("project deleted", "project_id", u.ProjectID)
		case u.Failed != "":
			s.log.Warn("project deletion failed", "project_id", u.ProjectID, "reason", u.Failed)
		case u.Waiting != "":
			// Every running deletion waiting: nothing more to do this pass.
			if waiting[u.ProjectID] {
				return
			}
			waiting[u.ProjectID] = true
		}
	}
}

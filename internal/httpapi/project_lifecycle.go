package httpapi

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/storage/postgres"
)

// Project rename, archive, delete and the run list (docs/API.md#프로젝트-관리).

// deleteTimeout bounds a project deletion: it removes every row of the
// project in one transaction, which takes longer than an ordinary request
// for a project with many runs (still inside the server's write timeout).
const deleteTimeout = 25 * time.Second

// lifecycleError writes the reasons the lifecycle routes and run requests
// state on their own, and the usual mapping otherwise.
func (s *Server) lifecycleError(q *request, err error) {
	switch {
	case errors.Is(err, postgres.ErrProjectArchived):
		writeError(q.w, q.r, http.StatusConflict, "PROJECT_ARCHIVED", "the project is archived and takes no new run; unarchive it first", false)
	case errors.Is(err, postgres.ErrProjectBusy):
		writeError(q.w, q.r, http.StatusConflict, "PROJECT_HAS_ACTIVE_RUNS", "the project has a run that has not finished; cancel it or wait until it ends", false)
	default:
		s.storeError(q, err)
	}
}

// renameProject is PATCH /projects/{id}: {"name": "..."} (owner or manager).
func (s *Server) renameProject(q *request) {
	body, ok := q.readBody()
	if !ok {
		return
	}
	var in struct {
		Name *string `json:"name"`
	}
	if domain.DecodeStrict(body, &in) != nil || in.Name == nil {
		writeError(q.w, q.r, http.StatusBadRequest, "INVALID_REQUEST", "body must be an object with a name", false)
		return
	}
	ctx, cancel := q.ctx()
	defer cancel()
	if err := s.store.RenameProject(ctx, q.session.UserID, q.params[0], *in.Name); err != nil {
		if errors.Is(err, domain.ErrInvalid) {
			writeError(q.w, q.r, http.StatusUnprocessableEntity, "VALIDATION_FAILED", "name must not be blank, at most 200 bytes, without control characters", false)
			return
		}
		s.storeError(q, err)
		return
	}
	s.getProject(q)
}

// archiveProject is PUT /projects/{id}/archived: {"archived": true|false}
// (owner or manager). It answers the project in its new state.
func (s *Server) archiveProject(q *request) {
	body, ok := q.readBody()
	if !ok {
		return
	}
	var in struct {
		Archived *bool `json:"archived"`
	}
	if domain.DecodeStrict(body, &in) != nil || in.Archived == nil {
		writeError(q.w, q.r, http.StatusBadRequest, "INVALID_REQUEST", "body must be {\"archived\": true|false}", false)
		return
	}
	ctx, cancel := q.ctx()
	defer cancel()
	if _, err := s.store.SetProjectArchived(ctx, q.session.UserID, q.params[0], *in.Archived); err != nil {
		s.storeError(q, err)
		return
	}
	s.getProject(q)
}

// deletionView answers DELETE /projects/{id}: what went, and whether every
// freed artifact file was removed from this controller's store.
type deletionView struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Runs int64  `json:"runs"`
	// ArtifactFilesRemoved and ArtifactFilesLeft count the stored contents
	// no other project references; a left file failed to delete (logged).
	ArtifactFilesRemoved int `json:"artifact_files_removed"`
	ArtifactFilesLeft    int `json:"artifact_files_left"`
}

// deleteProject is DELETE /projects/{id} (owner only). The database rows go
// in one transaction; the freed artifact files and the project's webhook
// configuration file are removed after the commit.
func (s *Server) deleteProject(q *request) {
	ctx, cancel := context.WithTimeout(q.r.Context(), deleteTimeout)
	defer cancel()
	d, err := s.store.DeleteProject(ctx, q.session.UserID, q.params[0])
	if err != nil {
		s.lifecycleError(q, err)
		return
	}
	out := deletionView{ID: q.params[0], Name: d.Name, Runs: d.Runs}
	for _, b := range d.FreedBlobs {
		// Empty contents free nothing and are shared by many runs; a content
		// uploaded again since the commit stays.
		if s.artifacts == nil || b.Size == 0 {
			continue
		}
		present, err := s.store.ContentPresent(ctx, b.SHA256)
		if err != nil {
			out.ArtifactFilesLeft++
			continue
		}
		if present {
			continue
		}
		switch err := s.artifacts.Remove(b.SHA256); {
		case err == nil:
			out.ArtifactFilesRemoved++
		case errors.Is(err, os.ErrNotExist):
		default:
			out.ArtifactFilesLeft++
		}
	}
	if out.ArtifactFilesLeft > 0 {
		s.log.Warn("project deleted; some artifact files were not removed", "project_id", out.ID, "files_left", out.ArtifactFilesLeft)
	}
	s.removeWebhookConfig(out.ID)
	writeJSON(q.w, http.StatusOK, out)
}

// removeWebhookConfig deletes the deleted project's webhook configuration
// (<state>/secrets/github-webhooks/<id>.json, docs/GITHUB.md) when there is one.
func (s *Server) removeWebhookConfig(project string) {
	if s.inst == nil || s.inst.StateDir == "" || !domain.ValidID(project) {
		return
	}
	state, err := os.OpenRoot(s.inst.StateDir)
	if err != nil {
		return
	}
	defer state.Close()
	if err := state.Remove(filepath.Join("secrets", "github-webhooks", project+".json")); err != nil && !errors.Is(err, os.ErrNotExist) {
		s.log.Warn("project deleted; its webhook configuration file was not removed", "project_id", project)
	}
}

// runListItem is one row of GET /projects/{id}/runs.
type runListItem struct {
	ID      string      `json:"id"`
	Status  string      `json:"status"`
	Trigger triggerView `json:"trigger"`
	// PullRequest is the pinned pull request's number for a pull-request run.
	PullRequest *int       `json:"pull_request"`
	CreatedAt   time.Time  `json:"created_at"`
	StartedAt   *time.Time `json:"started_at"`
	FinishedAt  *time.Time `json:"finished_at"`
	// DurationSeconds is finished_at - started_at, only when both are known.
	DurationSeconds *int64  `json:"duration_seconds"`
	SourceRevision  *string `json:"source_revision"`
	QualityVerdict  *string `json:"quality_verdict"`
	HasReport       bool    `json:"has_report"`
	ReportRevision  *int    `json:"report_revision"`
}

// listProjectRuns is GET /projects/{id}/runs (anyone who may read the project).
func (s *Server) listProjectRuns(q *request) {
	if !onlyQuery(q, "limit", "cursor") {
		return
	}
	limit, ok := pageLimit(q)
	if !ok {
		return
	}
	cursor := q.r.URL.Query().Get("cursor")
	if len(cursor) > 400 {
		writeError(q.w, q.r, http.StatusBadRequest, "INVALID_REQUEST", "invalid cursor", false)
		return
	}
	ctx, cancel := q.ctx()
	defer cancel()
	page, err := s.store.ListProjectRuns(ctx, q.session.UserID, q.params[0], cursor, limit)
	if err != nil {
		if errors.Is(err, domain.ErrInvalid) {
			writeError(q.w, q.r, http.StatusBadRequest, "INVALID_REQUEST", "invalid cursor", false)
		} else {
			s.storeError(q, err)
		}
		return
	}
	items := make([]runListItem, 0, len(page.Items))
	for _, r := range page.Items {
		it := runListItem{ID: r.ID, Status: string(r.Status), Trigger: triggerView{Kind: postgres.TriggerManual}, CreatedAt: r.CreatedAt,
			StartedAt: r.StartedAt, FinishedAt: r.FinishedAt, SourceRevision: r.SourceRevision, QualityVerdict: r.QualityVerdict,
			HasReport: r.ReportRevision != nil, ReportRevision: r.ReportRevision}
		if o := r.Origin; o != nil {
			if o.Webhook {
				it.Trigger = triggerView{Kind: postgres.TriggerWebhook}
			} else {
				id, at := o.ScheduleID, o.ScheduledFor
				it.Trigger = triggerView{Kind: postgres.TriggerSchedule, ScheduleID: &id, ScheduledFor: &at}
			}
		}
		if r.PullRequest > 0 {
			n := r.PullRequest
			it.PullRequest = &n
		}
		if r.StartedAt != nil && r.FinishedAt != nil && !r.FinishedAt.Before(*r.StartedAt) {
			secs := int64(r.FinishedAt.Sub(*r.StartedAt) / time.Second)
			it.DurationSeconds = &secs
		}
		items = append(items, it)
	}
	var next *string
	if page.NextCursor != "" {
		next = &page.NextCursor
	}
	writeJSON(q.w, http.StatusOK, map[string]any{"items": items, "next_cursor": next})
}

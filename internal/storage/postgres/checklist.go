package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jihoon22-lee/CODEYE/internal/checklist"
	"github.com/jihoon22-lee/CODEYE/internal/domain"
)

// The checklist and the run recipes a project keeps between analyses
// (project_checklists, A221): revisions are only added, by the report of an
// analysis (saveAnalysisChecklist, inside PublishReport) or by a person
// (SaveProjectChecklist). Both hold the project row, a person's edit FOR
// UPDATE and a publication FOR SHARE, so they never read the same newest
// revision; of two publications that do, the second finds its number taken
// and is tried again (ErrConflict).

// checklistRevisionsKept is how many revisions stay behind the newest one.
const checklistRevisionsKept = 20

// Checklist is the newest revision of a project's checklist. Revision 0
// means nothing is saved yet.
type Checklist struct {
	Revision  int64
	Content   checklist.Content
	CreatedAt time.Time
	// Author is who made it: AuthorRunID for an analysis, AuthorUserID and
	// AuthorName for a person.
	AuthorRunID, AuthorUserID *string
	AuthorName                string
	// CheckedRunID is the last analysis that went through the list.
	CheckedRunID *string
}

// ChecklistResult is what a finished analysis gives the project's checklist.
type ChecklistResult struct {
	checklist.Result
	// Complete: its checklist stage ended done.
	Complete bool
}

type checklistRow struct {
	revision, analysisRevision, userRevision int64
	content                                  checklist.Content
	authorRun, authorUser                    *string
	checkedRun, checkedSnapshot              *string
	checkedComplete                          bool
	createdAt                                time.Time
}

const checklistColumns = "revision,analysis_revision,user_revision,content,author_run_id::text,author_user_id::text,checked_run_id::text,checked_snapshot_id::text,checked_complete,created_at"

// readChecklist reads one revision; nil when there is none.
func readChecklist(row pgx.Row) (*checklistRow, error) {
	var c checklistRow
	var body []byte
	err := row.Scan(&c.revision, &c.analysisRevision, &c.userRevision, &body, &c.authorRun, &c.authorUser, &c.checkedRun, &c.checkedSnapshot, &c.checkedComplete, &c.createdAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(body, &c.content); err != nil {
		return nil, err
	}
	c.content, c.createdAt = c.content.Whole(), c.createdAt.UTC()
	return &c, nil
}

func newestChecklist(ctx context.Context, tx pgx.Tx, project, lock string) (*checklistRow, error) {
	return readChecklist(tx.QueryRow(ctx, "SELECT "+checklistColumns+" FROM project_checklists WHERE project_id=$1 ORDER BY revision DESC LIMIT 1 "+lock, project))
}

// ProjectChecklist is the newest revision for anyone who may read the
// project.
func (s *Store) ProjectChecklist(ctx context.Context, actor, project string) (Checklist, error) {
	if !validIDs(actor, project) {
		return Checklist{}, domain.ErrInvalid
	}
	return transaction(ctx, s, func(tx pgx.Tx) (Checklist, error) {
		if err := requireProject(ctx, tx, actor, project, false, false); err != nil {
			return Checklist{}, err
		}
		row, err := newestChecklist(ctx, tx, project, "")
		if err != nil {
			return Checklist{}, err
		}
		return row.view(ctx, tx)
	})
}

func (c *checklistRow) view(ctx context.Context, tx pgx.Tx) (Checklist, error) {
	if c == nil {
		return Checklist{Content: checklist.Content{}.Whole()}, nil
	}
	out := Checklist{Revision: c.revision, Content: c.content, CreatedAt: c.createdAt, AuthorRunID: c.authorRun, AuthorUserID: c.authorUser, CheckedRunID: c.checkedRun}
	if c.authorUser == nil {
		return out, nil
	}
	return out, tx.QueryRow(ctx, "SELECT COALESCE(NULLIF(display_name,''),username,'') FROM users WHERE id=$1", *c.authorUser).Scan(&out.AuthorName)
}

// SaveProjectChecklist puts a person's edit of the revision they read on
// record as a new one (owner or manager). ErrConflict: there is a newer
// revision. Faults are the parts of the edit that were refused, and nothing
// is saved then. An edit that changes nothing makes no revision.
func (s *Store) SaveProjectChecklist(ctx context.Context, actor, project string, read int64, edit checklist.Edit) (Checklist, []checklist.Fault, error) {
	if !validIDs(actor, project) || read < 0 {
		return Checklist{}, nil, domain.ErrInvalid
	}
	type result struct {
		c      Checklist
		faults []checklist.Fault
	}
	out, err := transaction(ctx, s, func(tx pgx.Tx) (result, error) {
		if err := requireProject(ctx, tx, actor, project, true, false); err != nil {
			return result{}, err
		}
		row, err := newestChecklist(ctx, tx, project, "")
		if err != nil {
			return result{}, err
		}
		var newest checklistRow
		if row != nil {
			newest = *row
		}
		if newest.revision != read {
			return result{}, domain.ErrConflict
		}
		next, faults := edit.Apply(newest.content)
		if len(faults) > 0 {
			return result{faults: faults}, nil
		}
		if next.Same(newest.content) {
			c, err := row.view(ctx, tx)
			return result{c: c}, err
		}
		newest.content, newest.authorRun, newest.authorUser = next, nil, &actor
		newest.revision++
		newest.userRevision = newest.revision
		if row, err = addChecklist(ctx, tx, project, newest); err != nil {
			return result{}, err
		}
		if err := writeAudit(ctx, tx, userAudit(ctx, actor, AuditProjectChecklistSaved).target("project", project).in(project).with(map[string]any{"revision": row.revision})); err != nil {
			return result{}, err
		}
		c, err := row.view(ctx, tx)
		return result{c: c}, err
	})
	return out.c, out.faults, err
}

// addChecklist adds a revision and removes the ones too far behind it. A
// revision a working run started from stays: what a person changed since is
// read against it when the run's report is published.
func addChecklist(ctx context.Context, tx pgx.Tx, project string, c checklistRow) (*checklistRow, error) {
	body, err := c.content.Encode()
	if err != nil {
		return nil, err
	}
	row, err := readChecklist(tx.QueryRow(ctx, `INSERT INTO project_checklists(project_id,revision,content,author_run_id,author_user_id,analysis_revision,user_revision,checked_run_id,checked_snapshot_id,checked_complete)
		VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10) RETURNING `+checklistColumns,
		project, c.revision, string(body), c.authorRun, c.authorUser, c.analysisRevision, c.userRevision, c.checkedRun, c.checkedSnapshot, c.checkedComplete))
	if err != nil {
		return nil, err
	}
	_, err = tx.Exec(ctx, `DELETE FROM project_checklists WHERE project_id=$1 AND revision<$2 AND revision NOT IN (
		SELECT checklist_revision FROM runs WHERE project_id=$1 AND checklist_revision IS NOT NULL AND status NOT IN ('completed','partial','failed','cancelled','skipped'))`,
		project, c.revision-checklistRevisionsKept)
	return row, err
}

// pinChecklist fixes the revision run starts from, at its first claim: a
// retry of the same run goes on with it. 0 means nothing was saved. The
// caller holds the project and the run.
func pinChecklist(ctx context.Context, tx pgx.Tx, run string) error {
	_, err := tx.Exec(ctx, `UPDATE runs r SET checklist_revision=COALESCE(c.revision,0),checklist_user_revision=COALESCE(c.user_revision,0)
		FROM (SELECT 1) one LEFT JOIN LATERAL (SELECT k.revision,k.user_revision FROM project_checklists k JOIN runs x ON x.project_id=k.project_id AND x.id=$1 ORDER BY k.revision DESC LIMIT 1) c ON true
		WHERE r.id=$1 AND r.checklist_revision IS NULL`, run)
	return err
}

// saveAnalysisChecklist puts the result of run's analysis on top of the
// newest revision, in the transaction that publishes its report. It saves
// nothing when the run already has, when an analysis that knows more has (one
// that started later, or that saved after this one started), and when there
// is nothing new to save: then only the last analysis is recorded.
func saveAnalysisChecklist(ctx context.Context, tx pgx.Tx, run Run, res ChecklistResult) error {
	var pin *int64
	if err := tx.QueryRow(ctx, "SELECT checklist_revision FROM runs WHERE id=$1", run.ID).Scan(&pin); err != nil {
		return err
	}
	if pin == nil || run.SnapshotID == nil {
		return nil
	}
	row, err := newestChecklist(ctx, tx, run.ProjectID, "FOR UPDATE")
	if err != nil {
		return err
	}
	var newest checklistRow
	var base *checklist.Content
	if row != nil {
		newest = *row
		var known bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM project_checklists WHERE project_id=$1 AND author_run_id=$2)
			OR EXISTS(SELECT 1 FROM runs c WHERE c.id=$3 AND (c.id=$2 OR (c.created_at,c.id)>($4,$2::uuid)))`, run.ProjectID, run.ID, newest.checkedRun, run.CreatedAt).Scan(&known); err != nil {
			return err
		}
		if known || newest.analysisRevision > *pin {
			return nil
		}
	}
	if *pin > 0 {
		started, err := readChecklist(tx.QueryRow(ctx, "SELECT "+checklistColumns+" FROM project_checklists WHERE project_id=$1 AND revision=$2", run.ProjectID, *pin))
		if err != nil || started == nil {
			return err
		}
		base = &started.content
	}
	merged := checklist.Merge(base, &newest.content, res.Result)
	if body, err := merged.Encode(); err != nil || len(body) > checklist.MaxBytes {
		return err
	}
	if merged.Same(newest.content) {
		_, err := tx.Exec(ctx, "UPDATE project_checklists SET checked_run_id=$3,checked_snapshot_id=$4,checked_complete=$5 WHERE project_id=$1 AND revision=$2", run.ProjectID, newest.revision, run.ID, *run.SnapshotID, res.Complete)
		return err
	}
	newest.content, newest.authorRun, newest.authorUser = merged, &run.ID, nil
	newest.checkedRun, newest.checkedSnapshot, newest.checkedComplete = &run.ID, run.SnapshotID, res.Complete
	newest.revision++
	newest.analysisRevision = newest.revision
	_, err = addChecklist(ctx, tx, run.ProjectID, newest)
	return err
}

// RunChecklist is the revision a run starts from, for its worker, with the
// file lists that show what changed since the analysis that last went through
// it, and the report of that analysis.
type RunChecklist struct {
	Revision int64
	Content  checklist.Content
	// Complete: that analysis's checklist stage ended done.
	Complete bool
	// SameSource: the run's source is that analysis's, file for file.
	SameSource bool
	// Before and Now are the source manifests to compare, nil when one is
	// not there.
	Before, Now *ArtifactRecord
	// Report is the newest report of that analysis, nil when it is not there
	// and for a run of some folders or of a pull request, which does not go
	// on from an analysis of the whole.
	Report *ReportRecord
	// Reviews are the latest judgements people made of the project's findings,
	// for the ones of Report, as of ReadAt.
	Reviews []FindingReview
	ReadAt  time.Time
}

// AttemptChecklist answers nil when the attempt's run started without a
// saved list. It performs no ACL check (controller service).
func (s *Store) AttemptChecklist(ctx context.Context, attempt string) (*RunChecklist, error) {
	if !validIDs(attempt) {
		return nil, domain.ErrInvalid
	}
	return transaction(ctx, s, func(tx pgx.Tx) (*RunChecklist, error) {
		var run, project string
		if err := tx.QueryRow(ctx, "SELECT r.id::text,r.project_id::text FROM attempts a JOIN runs r ON r.id=a.run_id WHERE a.id=$1", attempt).Scan(&run, &project); err != nil {
			return nil, err
		}
		row, err := readChecklist(tx.QueryRow(ctx, "SELECT "+checklistColumns+" FROM project_checklists WHERE (project_id,revision)=(SELECT project_id,checklist_revision FROM runs WHERE id=$1)", run))
		if err != nil || row == nil {
			return nil, err
		}
		out := &RunChecklist{Revision: row.revision, Content: row.content, Complete: row.checkedComplete}
		if row.checkedRun == nil {
			return out, nil
		}
		last, err := readReport(tx.QueryRow(ctx, "SELECT "+reportColumns+` FROM reports WHERE run_id=$1
			AND EXISTS(SELECT 1 FROM runs WHERE id=$2 AND pull_request IS NULL AND request->'scope'->>'kind'='full') ORDER BY revision DESC LIMIT 1`, *row.checkedRun, run))
		if err == nil {
			out.Report = &last
			if out.Reviews, err = latestReviews(ctx, tx, project); err != nil {
				return nil, err
			}
			err = tx.QueryRow(ctx, "SELECT clock_timestamp()").Scan(&out.ReadAt)
		}
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return nil, err
		}
		if out.Now, err = sourceManifest(ctx, tx, run); err != nil || out.Now == nil {
			return out, err
		}
		if out.Before, err = sourceManifest(ctx, tx, *row.checkedRun); err != nil {
			return nil, err
		}
		out.SameSource = out.Before != nil && out.Before.SHA256 == out.Now.SHA256
		return out, nil
	})
}

// sourceManifest is the finalized source manifest of run's snapshot, nil
// when there is none.
func sourceManifest(ctx context.Context, tx pgx.Tx, run string) (*ArtifactRecord, error) {
	var a ArtifactRecord
	err := tx.QueryRow(ctx, `SELECT a.id::text,a.run_id::text,a.attempt_id::text,a.role,a.media_type,a.sha256,a.storage_key,a.size_bytes
		FROM artifacts a JOIN runs r ON r.id=a.run_id JOIN snapshots s ON s.id=r.snapshot_id AND s.manifest_digest=a.sha256
		WHERE a.run_id=$1 AND a.role='source_manifest' AND a.finalized ORDER BY a.created_at LIMIT 1`, run).
		Scan(&a.ID, &a.RunID, &a.AttemptID, &a.Role, &a.MediaType, &a.SHA256, &a.StorageKey, &a.SizeBytes)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return &a, err
}

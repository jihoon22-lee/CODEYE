package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/checklist"
	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/history"
	"github.com/jihoon22-lee/CODEYE/internal/report"
	"github.com/jihoon22-lee/CODEYE/internal/storage/postgres"
	"github.com/jihoon22-lee/CODEYE/internal/worker/source"
)

// The checklist and the run recipes a project keeps between analyses
// (docs/API.md#점검-목록): everyone who reads the project sees the newest
// revision, whoever changes its settings writes a new one.

// maxChecklistBody bounds a checklist edit: a whole list, whose text grows
// when it is escaped.
const maxChecklistBody = 2 * checklist.MaxBytes

type checklistView struct {
	// Revision is 0 when nothing is saved yet; an edit names it.
	Revision  int64            `json:"revision"`
	CreatedAt *time.Time       `json:"created_at"`
	Author    *checklistAuthor `json:"author"`
	checklist.Content
	LastAnalysis *checklistAnalysis `json:"last_analysis"`
}

type checklistAuthor struct {
	Kind   string  `json:"kind"`
	RunID  *string `json:"run_id"`
	UserID *string `json:"user_id"`
	Name   string  `json:"name"`
}

// checklistAnalysis is what the last analysis that went through the list
// made of its items.
type checklistAnalysis struct {
	RunID string             `json:"run_id"`
	Items []checklistChecked `json:"items"`
}

type checklistChecked struct {
	ID       string `json:"id"`
	Level    string `json:"level"`
	Test     string `json:"test"`
	Errors   string `json:"errors"`
	Security string `json:"security"`
	App      string `json:"app"`
	Problems int    `json:"problems"`
}

func (s *Server) getChecklist(q *request) {
	ctx, cancel := q.ctx()
	defer cancel()
	c, err := s.store.ProjectChecklist(ctx, q.session.UserID, q.params[0])
	if err != nil {
		s.storeError(q, err)
		return
	}
	s.writeChecklist(q, ctx, c)
}

// putChecklist takes the whole list as a person left it, with the revision
// they read. A newer one is a 409; the parts that are refused are named in
// the details of a 422, never with their values.
func (s *Server) putChecklist(q *request) {
	raw, ok := q.readBodyUpTo(maxChecklistBody)
	if !ok {
		return
	}
	var in struct {
		Revision *int64 `json:"revision"`
		checklist.Edit
	}
	if domain.DecodeStrict(raw, &in) != nil || in.Revision == nil || *in.Revision < 0 || in.Items == nil || in.Removed == nil || in.Recipes == nil {
		writeError(q.w, q.r, http.StatusBadRequest, "INVALID_REQUEST", "expected the revision that was read and the whole list: items, removed and recipes", false)
		return
	}
	ctx, cancel := q.ctx()
	defer cancel()
	c, faults, err := s.store.SaveProjectChecklist(ctx, q.session.UserID, q.params[0], *in.Revision, in.Edit)
	if err != nil {
		s.storeError(q, err)
		return
	}
	if len(faults) > 0 {
		writeErrorDetails(q.w, q.r, http.StatusUnprocessableEntity, "VALIDATION_FAILED", "parts of the list were refused; nothing was saved", false, map[string]any{"faults": faults})
		return
	}
	s.writeChecklist(q, ctx, c)
}

func (s *Server) writeChecklist(q *request, ctx context.Context, c postgres.Checklist) {
	v := checklistView{Revision: c.Revision, Content: c.Content}
	if c.Revision > 0 {
		v.CreatedAt = &c.CreatedAt
		v.Author = &checklistAuthor{Kind: checklist.ByUser, RunID: c.AuthorRunID, UserID: c.AuthorUserID, Name: c.AuthorName}
		if c.AuthorRunID != nil {
			v.Author.Kind = checklist.ByAnalysis
		}
	}
	if c.CheckedRunID != nil {
		items, err := s.lastChecked(ctx, q.session.UserID, *c.CheckedRunID)
		if err != nil {
			s.storeError(q, err)
			return
		}
		if items != nil {
			v.LastAnalysis = &checklistAnalysis{RunID: *c.CheckedRunID, Items: items}
		}
	}
	writeJSON(q.w, http.StatusOK, v)
}

// lastChecked reads what run's newest report says of each item; nil when
// there is no report that can be read, which hides the results and not the
// list.
func (s *Server) lastChecked(ctx context.Context, user, run string) ([]checklistChecked, error) {
	rec, err := s.store.GetReport(ctx, user, run, 0)
	if errors.Is(err, domain.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var doc struct {
		Analysis struct {
			Results   report.AnalysisResults   `json:"results"`
			Checklist []report.AnalysisChecked `json:"checklist"`
		} `json:"analysis"`
	}
	if report.CheckStoredDigest(rec.Body, rec.BodySHA256) != nil || json.Unmarshal(rec.Body, &doc) != nil {
		s.log.Error("stored report failed validation", "report_id", rec.ID, "reason", "checklist")
		return nil, nil
	}
	// The problems the result lists: not those found wrong or fixed, nor the
	// ones a person put aside.
	listed := map[string]bool{}
	for _, item := range report.ProblemItems {
		x := doc.Analysis.Results.Of(item)
		for _, id := range slices.Concat(x.FindingIDs, x.OutsideFindingIDs) {
			listed[id] = true
		}
	}
	out := []checklistChecked{}
	for _, x := range doc.Analysis.Checklist {
		problems := slices.DeleteFunc(x.FindingIDs, func(id string) bool { return !listed[id] })
		out = append(out, checklistChecked{ID: x.ID, Level: x.Level, Test: x.Test.Result, Errors: x.CodeReview.Errors.Result, Security: x.CodeReview.Security.Result, App: x.App.Result, Problems: len(problems)})
	}
	return out, nil
}

// savedChecklist is the saved list a run starts from, for its worker, nil
// when there is none, with what the analysis that last went through it left.
// A report or a file list that cannot be read is left out: the analysis then
// starts from the list alone, or looks at the whole source again.
func (s *Server) savedChecklist(ctx context.Context, attempt string) (*checklist.Saved, error) {
	c, err := s.store.AttemptChecklist(ctx, attempt)
	if err != nil || c == nil {
		return nil, err
	}
	out := &checklist.Saved{Revision: c.Revision, Content: c.Content, Complete: c.Complete, Compared: c.SameSource, Changes: []checklist.FileChange{}}
	if !c.SameSource && c.Before != nil && c.Now != nil {
		before, err := s.sourceFiles(*c.Before)
		if err == nil {
			var now map[string]string
			if now, err = s.sourceFiles(*c.Now); err == nil {
				out.Compared = true
				out.Changes, out.MoreChanges = checklist.Compare(before, now)
			}
		}
		if err != nil {
			s.log.Warn("the sources of two analyses were not compared", "attempt_id", attempt, "error", err)
		}
	}
	if e := s.earlierAnalysis(c); e != nil {
		out.Carry(*e)
	}
	return out, nil
}

// earlierAnalysis is what the analysis that last went through the list left
// for the next one, nil when that is nothing or its report cannot be read. The
// judgements people made of its findings are today's.
func (s *Server) earlierAnalysis(c *postgres.RunChecklist) *checklist.Earlier {
	rec := c.Report
	if rec == nil {
		return nil
	}
	reviews := map[string]history.Review{}
	for _, r := range c.Reviews {
		reviews[r.Fingerprint] = reviewOf(r)
	}
	hidden := func(f report.Finding, matches int) bool {
		r, ok := reviews[f.Fingerprint]
		if !ok {
			return false
		}
		d, _ := history.Effective(&r, f, history.Side{RunID: rec.RunID, Revision: rec.Revision}, matches, c.ReadAt)
		return report.HiddenDisposition(d)
	}
	err := report.CheckStoredDigest(rec.Body, rec.BodySHA256)
	if err == nil {
		var e *checklist.Earlier
		if e, err = report.EarlierAnalysis(rec.Body, hidden); err == nil {
			return e
		}
	}
	s.log.Error("stored report failed validation", "report_id", rec.ID, "reason", "earlier_analysis")
	return nil
}

// sourceFiles are the files of a source manifest with the hashes of their
// contents.
func (s *Server) sourceFiles(a postgres.ArtifactRecord) (map[string]string, error) {
	if s.artifacts == nil {
		return nil, domain.ErrUnavailable
	}
	f, err := s.artifacts.Open(a.StorageKey)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, a.SizeBytes+1))
	if err != nil {
		return nil, err
	}
	if domain.Digest(b) != a.SHA256 {
		return nil, source.ErrIntegrity
	}
	m, err := source.DecodeManifest(b)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, e := range m.Entries {
		if e.SHA256 != "" && e.ExcludedReason == "" {
			out[e.Path] = e.SHA256
		}
	}
	return out, nil
}

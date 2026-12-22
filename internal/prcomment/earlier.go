package prcomment

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/jihoon22-lee/CODEYE/internal/github"
	"github.com/jihoon22-lee/CODEYE/internal/history"
	"github.com/jihoon22-lee/CODEYE/internal/report"
	"github.com/jihoon22-lee/CODEYE/internal/storage/postgres"
)

// The line comments of earlier runs that may be closed
// (docs/GITHUB.md#결과-댓글): the result comment names them, CODEYE closes none.

const (
	// maxEarlierRuns is how many earlier runs are read, the newest ones.
	maxEarlierRuns = 5
	// maxEarlierListed is how many comments the line names.
	maxEarlierListed = 10
)

// EarlierComment is a line comment of an earlier run: the place it was made
// on and its address.
type EarlierComment struct {
	Path string
	Line int
	URL  string
}

// notFoundAgain are the line comments of earlier runs whose lines changed
// since and whose problem this analysis by stages did not find again, oldest
// first. A model that says nothing proves little, so all of it must hold: the
// comment was made on another commit, GitHub no longer shows its lines in the
// change (as of the analyzed head, so not once it moved on), the stage that had found the problem ended done with the same model
// and guide, and nothing it found now may be the same problem. Whatever
// cannot be read, or not within ctx, the time of the line comments, leaves
// the comments out; it never fails the result comment.
func (p *Poster) notFoundAgain(ctx context.Context, c *github.Client, j postgres.CommentJob, limit int, r *report.Report, head string) []EarlierComment {
	if r.Analysis == nil || limit <= 0 || head != j.Pin.HeadSHA {
		return nil
	}
	rows, err := p.Store.PullRequestInlineComments(ctx, j.RunID)
	if err != nil {
		p.earlierTrouble(j, err)
		return nil
	}
	found := map[string]bool{}
	for _, f := range r.Findings {
		found[f.Fingerprint] = true
	}
	// The rows left, by run and the newest run first.
	byRun := map[string][]postgres.InlineComment{}
	var runs []string
	for _, row := range slices.Backward(rows) {
		if row.State != postgres.InlinePosted || row.CommentID == nil || row.RunID == j.RunID || row.CommitSHA == j.Pin.HeadSHA || found[row.Fingerprint] {
			continue
		}
		if byRun[row.RunID] == nil {
			runs = append(runs, row.RunID)
		}
		byRun[row.RunID] = append(byRun[row.RunID], row)
	}
	if len(runs) == 0 {
		return nil
	}
	now, err := p.Store.PublishedSide(ctx, j.RunID, j.ReportRevision)
	if err != nil {
		p.earlierTrouble(j, err)
		return nil
	}
	cur := historySide(now, *r)
	gone := map[string]bool{} // row IDs
	for _, run := range runs[:min(len(runs), maxEarlierRuns)] {
		if err := p.vanished(ctx, j, cur, run, byRun[run], gone); err != nil {
			p.earlierTrouble(j, err)
		}
	}
	if len(gone) == 0 {
		return nil
	}
	outdated, err := c.OutdatedLineComments(ctx, j.Pin.Repository, j.Pin.Number)
	if err != nil {
		p.earlierTrouble(j, err)
		return nil
	}
	var out []EarlierComment
	for _, row := range rows {
		if gone[row.ID] && outdated[*row.CommentID] {
			e := EarlierComment{Path: row.Path, Line: row.Line}
			if row.CommentURL != nil {
				e.URL = *row.CommentURL
			}
			out = append(out, e)
		}
	}
	return out
}

func (p *Poster) earlierTrouble(j postgres.CommentJob, err error) {
	p.log().Warn("earlier line comments not compared", "run_id", j.RunID, "error", err)
}

// vanished adds to gone the rows of an earlier run whose problem the current
// side did not find again.
func (p *Poster) vanished(ctx context.Context, j postgres.CommentJob, cur history.Side, run string, rows []postgres.InlineComment, gone map[string]bool) error {
	then, err := p.Store.PublishedSide(ctx, run, 0)
	if err != nil {
		return err
	}
	if then.RunCreatedAt.UnixMicro() >= j.Version {
		return nil
	}
	old, err := report.OpenStored(then.Body, then.BodySHA256)
	if err != nil {
		return fmt.Errorf("report of run %s: %s", run, report.OpenStoredReason(err))
	}
	if old.Analysis == nil {
		return nil
	}
	absent := map[string]bool{}
	for _, e := range history.Compare(cur, historySide(then, old)).Entries {
		absent[e.Fingerprint] = e.State == history.StateAbsentUnverified && *e.Reason == history.ReasonModelAbsence && len(e.MoveCandidates) == 0
	}
	// Several problems of one declaration share an identity, and other stages
	// may have found them: each of them has to be gone.
	for _, f := range old.Findings {
		if f.Problem == nil || !stageDone(cur.Report, f.Problem.Stage) || slices.ContainsFunc(cur.Report.Findings, func(g report.Finding) bool { return mayBeSame(f, g) }) {
			absent[f.Fingerprint] = false
		}
	}
	for _, row := range rows {
		if absent[row.Fingerprint] {
			gone[row.ID] = true
		}
	}
	return nil
}

func stageDone(r report.Report, id string) bool {
	return slices.ContainsFunc(r.Analysis.Stages, func(s report.AnalysisStage) bool { return s.ID == id && s.Status == report.StageDone })
}

func historySide(s postgres.ComparisonSide, r report.Report) history.Side {
	return history.Side{RunID: s.RunID, Revision: s.Revision, CreatedAt: s.CreatedAt, Profile: s.Profile, Scope: s.Scope, Source: s.Source, Report: r}
}

// mayBeSame reports that two problems of different identities may still be
// one: they share a file, and the result item or a declaration. The class of a
// problem is part of its identity and is the model's word, which may change
// from run to run.
func mayBeSame(a, b report.Finding) bool {
	if a.Problem == nil || b.Problem == nil || a.FingerprintBasis == nil || b.FingerprintBasis == nil {
		return false
	}
	share := func(x, y []string) bool {
		return slices.ContainsFunc(x, func(s string) bool { return slices.Contains(y, s) })
	}
	return share(a.FingerprintBasis.Paths, b.FingerprintBasis.Paths) &&
		(a.Problem.ResultItem == b.Problem.ResultItem || share(a.FingerprintBasis.Symbols, b.FingerprintBasis.Symbols))
}

// earlierLine is the result comment's line on them; "" without one.
func earlierLine(l []EarlierComment) string {
	if len(l) == 0 {
		return ""
	}
	var names []string
	for _, e := range l[:min(len(l), maxEarlierListed)] {
		name := place(e.Path, e.Line)
		if strings.HasPrefix(e.URL, "https://") && !strings.ContainsAny(e.URL, " ()<>\"\n") {
			name = "[" + name + "](" + e.URL + ")"
		}
		names = append(names, name)
	}
	line := "- " + fmt.Sprintf(msg("staged.not_found_again"), len(l)) + " " + strings.Join(names, ", ")
	if rest := len(l) - len(names); rest > 0 {
		line += " " + fmt.Sprintf(msg("staged.not_found_again_rest"), rest)
	}
	return line
}

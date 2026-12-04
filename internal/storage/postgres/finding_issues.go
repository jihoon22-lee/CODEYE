package postgres

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jihoon22-lee/CODEYE/internal/domain"
)

// FindingIssue is the GitHub issue a project made for one finding identity
// (migration 0018): state "creating" while a request holds it, "created"
// with its number and address after.
type FindingIssue struct {
	ID          string
	ProjectID   string
	Fingerprint string
	State       string
	Host        string
	Repository  string
	Number      *int64
	URL         *string
	ActorID     string
	// ActorUsername is the creator's display name or user name; "" for
	// an account with neither (the e-mail address is not shown).
	ActorUsername string
	RunID         string
	Revision      int
	FindingID     string
	IncludeCode   bool
	ClaimedAt     time.Time
	CreatedAt     *time.Time
}

// Finding issue states.
const (
	IssueCreating = "creating"
	IssueCreated  = "created"
)

// ErrIssueInProgress: another request holds the finding's issue creation.
var ErrIssueInProgress = fmt.Errorf("%w: the issue of this finding is being created", domain.ErrConflict)

const issueColumns = `i.id::text,i.project_id::text,i.fingerprint,i.state,i.host,i.repository,i.issue_number,i.issue_url,
	i.actor_id::text,COALESCE(NULLIF(u.display_name,''),u.username,''),i.run_id::text,i.report_revision,i.finding_id,i.include_code,i.claimed_at,i.created_at`

const issueFrom = ` FROM finding_issues i JOIN users u ON u.id=i.actor_id `

func scanIssue(row pgx.Row) (FindingIssue, error) {
	var i FindingIssue
	err := row.Scan(&i.ID, &i.ProjectID, &i.Fingerprint, &i.State, &i.Host, &i.Repository, &i.Number, &i.URL,
		&i.ActorID, &i.ActorUsername, &i.RunID, &i.Revision, &i.FindingID, &i.IncludeCode, &i.ClaimedAt, &i.CreatedAt)
	i.ClaimedAt = i.ClaimedAt.UTC()
	if i.CreatedAt != nil {
		t := i.CreatedAt.UTC()
		i.CreatedAt = &t
	}
	return i, err
}

// IssueView is what a project reader sees of a finding's issue: the
// created issue (nil when none) and whether the reader may create one.
type IssueView struct {
	Issue     *FindingIssue
	CanCreate bool
}

// FindingIssueOf reads the created issue of a fingerprint for a project
// reader (viewers included); a claim that has not created one yet reads as
// none.
func (s *Store) FindingIssueOf(ctx context.Context, actor, project, fingerprint string) (IssueView, error) {
	if !validIDs(actor, project) || (fingerprint != "" && !fp2Pattern.MatchString(fingerprint)) {
		return IssueView{}, domain.ErrInvalid
	}
	return transaction(ctx, s, func(tx pgx.Tx) (IssueView, error) {
		var v IssueView
		if err := requireProject(ctx, tx, actor, project, false, false); err != nil {
			return v, err
		}
		var err error
		if v.CanCreate, err = canReview(ctx, tx, actor, project); err != nil || fingerprint == "" {
			return v, err
		}
		i, err := scanIssue(tx.QueryRow(ctx, "SELECT "+issueColumns+issueFrom+"WHERE i.project_id=$1 AND i.fingerprint=$2 AND i.state='created'", project, fingerprint))
		if errors.Is(err, pgx.ErrNoRows) {
			return v, nil
		}
		if err != nil {
			return v, err
		}
		v.Issue = &i
		return v, nil
	})
}

// IssueClaimRequest names the finding an issue is made for.
type IssueClaimRequest struct {
	Fingerprint, RunID, FindingID string
	Revision                      int
	Host, Repository              string
	IncludeCode                   bool
	Key                           string
	// Lease is how long the claim keeps other requests waiting.
	Lease time.Duration
	// Verify checks that the named revision's body, with the digest stored
	// beside it, has the finding with this fingerprint.
	Verify func(body []byte, digest string) error
}

func (in IssueClaimRequest) valid() bool {
	return fp2Pattern.MatchString(in.Fingerprint) && validIDs(in.RunID) && in.Revision >= 1 && in.FindingID != "" && len(in.FindingID) <= 200 &&
		in.Host != "" && len(in.Host) <= 253 && strings.Count(in.Repository, "/") == 1 && len(in.Repository) <= 201 &&
		in.Key != "" && len(in.Key) <= 255 && in.Lease > 0 && in.Verify != nil
}

// IssueClaim is the outcome of a claim: the existing created issue (Done),
// or the held row whose ID is the issue marker. Resumed is true when an
// earlier claim of the same row lapsed: that attempt may have created the
// issue, so the row keeps what that attempt sent (run, revision, finding,
// repository, code choice, actor) and the caller looks for its marker before
// it rebinds the row to its own request (RebindFindingIssue) and creates.
type IssueClaim struct {
	Issue   FindingIssue
	Done    bool
	Resumed bool
}

// ClaimFindingIssue holds the finding's issue creation for actor (owner,
// manager or runner; viewers ErrForbidden, non-members ErrNotFound). A
// fingerprint with a created issue returns it (Done); one held by a live
// claim (or settling after an unknown outcome) is ErrIssueInProgress; a
// lapsed claim is taken over (Resumed) without changing what it records. A
// finding that is not in the named revision is ErrInvalid.
func (s *Store) ClaimFindingIssue(ctx context.Context, actor, project string, in IssueClaimRequest) (IssueClaim, error) {
	if !validIDs(actor, project) || !in.valid() {
		return IssueClaim{}, domain.ErrInvalid
	}
	return transaction(ctx, s, func(tx pgx.Tx) (IssueClaim, error) {
		// The project row lock (run permission) also serializes the claims
		// of one project.
		if err := requireProject(ctx, tx, actor, project, false, true); err != nil {
			return IssueClaim{}, err
		}
		prior, err := scanIssue(tx.QueryRow(ctx, "SELECT "+issueColumns+issueFrom+"WHERE i.project_id=$1 AND i.fingerprint=$2", project, in.Fingerprint))
		found := err == nil
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return IssueClaim{}, err
		}
		if found && prior.State == IssueCreated {
			return IssueClaim{Issue: prior, Done: true}, nil
		}
		if found {
			var live bool
			if err := tx.QueryRow(ctx, "SELECT claimed_until > clock_timestamp() FROM finding_issues WHERE id=$1", prior.ID).Scan(&live); err != nil {
				return IssueClaim{}, err
			}
			if live {
				return IssueClaim{}, ErrIssueInProgress
			}
		}
		if err := verifyIssueRevision(ctx, tx, project, in); err != nil {
			return IssueClaim{}, err
		}
		lease := in.Lease.Seconds()
		var id string
		if found {
			id = prior.ID
			_, err = tx.Exec(ctx, `UPDATE finding_issues SET claimed_until=clock_timestamp()+make_interval(secs => $2),claimed_at=clock_timestamp() WHERE id=$1`, id, lease)
		} else {
			id = domain.NewID()
			_, err = tx.Exec(ctx, `INSERT INTO finding_issues(id,project_id,fingerprint,state,host,repository,actor_id,run_id,report_revision,finding_id,include_code,idempotency_key,claimed_until)
				VALUES($1,$2,$3,'creating',$4,$5,$6,$7,$8,$9,$10,$11,clock_timestamp()+make_interval(secs => $12))`,
				id, project, in.Fingerprint, in.Host, in.Repository, actor, in.RunID, in.Revision, in.FindingID, in.IncludeCode, in.Key, lease)
		}
		if err != nil {
			return IssueClaim{}, err
		}
		held, err := scanIssue(tx.QueryRow(ctx, "SELECT "+issueColumns+issueFrom+"WHERE i.id=$1", id))
		return IssueClaim{Issue: held, Resumed: found}, err
	})
}

// verifyIssueRevision checks that the named revision of the project has the
// finding with the request's fingerprint.
func verifyIssueRevision(ctx context.Context, tx pgx.Tx, project string, in IssueClaimRequest) error {
	var body []byte
	var digest string
	if err := tx.QueryRow(ctx, "SELECT body,body_sha256 FROM reports WHERE project_id=$1 AND run_id=$2 AND revision=$3", project, in.RunID, in.Revision).Scan(&body, &digest); err != nil {
		return err
	}
	if in.Verify(body, digest) != nil {
		return domain.ErrInvalid
	}
	return nil
}

// RebindFindingIssue makes a resumed claim record this request (actor, run,
// revision, finding, repository, code choice) once the caller has found no
// issue of the earlier attempt, before it creates one: the row then says
// what the new creation sends. Only a held claim of the project can be
// rebound (ErrConflict otherwise).
func (s *Store) RebindFindingIssue(ctx context.Context, actor, project, id string, in IssueClaimRequest) (FindingIssue, error) {
	if !validIDs(actor, project, id) || !in.valid() {
		return FindingIssue{}, domain.ErrInvalid
	}
	return transaction(ctx, s, func(tx pgx.Tx) (FindingIssue, error) {
		if err := requireProject(ctx, tx, actor, project, false, true); err != nil {
			return FindingIssue{}, err
		}
		if err := verifyIssueRevision(ctx, tx, project, in); err != nil {
			return FindingIssue{}, err
		}
		tag, err := tx.Exec(ctx, `UPDATE finding_issues SET host=$3,repository=$4,actor_id=$5,run_id=$6,report_revision=$7,finding_id=$8,include_code=$9,idempotency_key=$10
			WHERE id=$1 AND project_id=$2 AND fingerprint=$11 AND state='creating' AND claimed_until > clock_timestamp()`,
			id, project, in.Host, in.Repository, actor, in.RunID, in.Revision, in.FindingID, in.IncludeCode, in.Key, in.Fingerprint)
		if err != nil {
			return FindingIssue{}, err
		}
		if tag.RowsAffected() != 1 {
			return FindingIssue{}, domain.ErrConflict
		}
		return scanIssue(tx.QueryRow(ctx, "SELECT "+issueColumns+issueFrom+"WHERE i.id=$1", id))
	})
}

// FinishFindingIssue records the created issue on the held row and audits
// it (finding_issue.created) in the same transaction.
func (s *Store) FinishFindingIssue(ctx context.Context, actor, id string, number int64, url string) (FindingIssue, error) {
	if !validIDs(actor, id) || number < 1 || !strings.HasPrefix(url, "https://") || len(url) > 2048 {
		return FindingIssue{}, domain.ErrInvalid
	}
	return transaction(ctx, s, func(tx pgx.Tx) (FindingIssue, error) {
		tag, err := tx.Exec(ctx, `UPDATE finding_issues SET state='created',issue_number=$2,issue_url=$3,created_at=clock_timestamp(),claimed_until=NULL
			WHERE id=$1 AND state='creating'`, id, number, url)
		if err != nil {
			return FindingIssue{}, err
		}
		if tag.RowsAffected() != 1 {
			return FindingIssue{}, domain.ErrConflict
		}
		i, err := scanIssue(tx.QueryRow(ctx, "SELECT "+issueColumns+issueFrom+"WHERE i.id=$1", id))
		if err != nil {
			return FindingIssue{}, err
		}
		// The title and body are report text; the audit row keeps where the
		// issue went, not what it says.
		e := userAudit(ctx, actor, AuditFindingIssueCreated).target("finding_issue", i.ID).in(i.ProjectID).with(map[string]any{
			"fingerprint": i.Fingerprint, "finding_id": truncateAudit(i.FindingID), "run_id": i.RunID, "revision": i.Revision,
			"host": i.Host, "repository": truncateAudit(i.Repository), "issue_number": number, "include_code": i.IncludeCode})
		return i, writeAudit(ctx, tx, e)
	})
}

// ReleaseFindingIssue ends a held claim that recorded no issue. drop removes
// the row (the caller knows no attempt of it can have created an issue);
// otherwise the row stays and the claim lapses after settle, so a request
// that comes sooner is told the creation is in progress and a later one
// looks for the marker first.
func (s *Store) ReleaseFindingIssue(ctx context.Context, id string, drop bool, settle time.Duration) error {
	if !validIDs(id) || settle < 0 {
		return domain.ErrInvalid
	}
	_, err := transaction(ctx, s, func(tx pgx.Tx) (bool, error) {
		var err error
		if drop {
			_, err = tx.Exec(ctx, "DELETE FROM finding_issues WHERE id=$1 AND state='creating'", id)
		} else {
			_, err = tx.Exec(ctx, "UPDATE finding_issues SET claimed_until=clock_timestamp()+make_interval(secs => $2) WHERE id=$1 AND state='creating'", id, settle.Seconds())
		}
		return true, err
	})
	return err
}

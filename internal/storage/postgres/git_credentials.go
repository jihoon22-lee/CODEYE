package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/github"
)

// Personal Git tokens (docs/GITHUB.md#개인-토큰, A128). A web user may keep
// one token per Git host on their account. The database holds what may be
// shown (host, login, kind, state, last check); the value lives only in
// <state>/secrets/github-users/<user_id>.json. A row makes the owner's
// projects on that host read with that token and nothing else.

// Personal token states (user_git_credentials.state).
const (
	GitCredentialValid    = "valid"
	GitCredentialRejected = "rejected"
)

// Source credential kinds of an attempt (attempts.source_credential).
const (
	SourceCredentialPersonal = "personal"
	SourceCredentialPlatform = "platform"
	SourceCredentialNone     = "none"
	// SourceCredentialUnknown: a node other than the service agent fetched,
	// reading its own machine's credential file, so the controller does not
	// know what it used.
	SourceCredentialUnknown = "unknown"
)

// ErrSourceOwnerOnly: only the project's owner may change where a Git
// project's source comes from (repository address or provider). The owner's
// personal token may be the one that reads it (A128).
var ErrSourceOwnerOnly = fmt.Errorf("%w: only the project owner may change the repository", domain.ErrForbidden)

// GitCredential is one personal token's metadata. It never holds the token.
type GitCredential struct {
	UserID, Host, Login string
	// TokenKind is classic or fine_grained when the value's form says so.
	TokenKind *string
	// State is GitCredentialValid or GitCredentialRejected.
	State string
	// LastCheckResult is valid, token_refused, git_rejected or a github_*
	// error kind.
	LastCheckResult                 string
	CreatedAt, UpdatedAt, CheckedAt time.Time
}

const gitCredentialColumns = "user_id::text,host,login,token_kind,state,last_check_result,created_at,updated_at,checked_at"

func scanGitCredential(row pgx.Row) (GitCredential, error) {
	var c GitCredential
	err := row.Scan(&c.UserID, &c.Host, &c.Login, &c.TokenKind, &c.State, &c.LastCheckResult, &c.CreatedAt, &c.UpdatedAt, &c.CheckedAt)
	c.CreatedAt, c.UpdatedAt, c.CheckedAt = c.CreatedAt.UTC(), c.UpdatedAt.UTC(), c.CheckedAt.UTC()
	return c, err
}

func validGitHost(host string) bool {
	return domain.ValidateHost(host) == nil && host == strings.ToLower(host)
}

// TokenKind is what the form of a GitHub token says about it: classic
// (ghp_), fine_grained (github_pat_), or "" when it does not say.
func TokenKind(token string) string {
	switch {
	case strings.HasPrefix(token, "ghp_"):
		return "classic"
	case strings.HasPrefix(token, "github_pat_"):
		return "fine_grained"
	}
	return ""
}

// requireEnabledUser locks the user row (FOR SHARE) and refuses a disabled
// or unknown account.
func requireEnabledUser(ctx context.Context, tx pgx.Tx, user string) error {
	var enabled bool
	err := tx.QueryRow(ctx, "SELECT disabled_at IS NULL FROM users WHERE id=$1 FOR SHARE", user).Scan(&enabled)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && !enabled) {
		return domain.ErrForbidden
	}
	return err
}

// GitCredentials lists the user's own personal tokens, by host.
func (s *Store) GitCredentials(ctx context.Context, user string) ([]GitCredential, error) {
	if !validIDs(user) {
		return nil, domain.ErrInvalid
	}
	return transaction(ctx, s, func(tx pgx.Tx) ([]GitCredential, error) {
		rows, err := tx.Query(ctx, "SELECT "+gitCredentialColumns+" FROM user_git_credentials WHERE user_id=$1 ORDER BY host", user)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		out := []GitCredential{}
		for rows.Next() {
			c, err := scanGitCredential(rows)
			if err != nil {
				return nil, err
			}
			out = append(out, c)
		}
		return out, rows.Err()
	})
}

// GitCredentialOf is user's token metadata for host (domain.ErrNotFound when
// there is none).
func (s *Store) GitCredentialOf(ctx context.Context, user, host string) (GitCredential, error) {
	if !validIDs(user) || !validGitHost(host) {
		return GitCredential{}, domain.ErrInvalid
	}
	return transaction(ctx, s, func(tx pgx.Tx) (GitCredential, error) {
		c, err := scanGitCredential(tx.QueryRow(ctx, "SELECT "+gitCredentialColumns+" FROM user_git_credentials WHERE user_id=$1 AND host=$2", user, host))
		if errors.Is(err, pgx.ErrNoRows) {
			return c, domain.ErrNotFound
		}
		return c, err
	})
}

// SourceCredentialOwner is who a project's Git source is read for: the
// owner, whether that account is enabled, and whether it has a personal
// token for host.
type SourceCredentialOwner struct {
	OwnerID  string
	Disabled bool
	Personal bool
}

// ProjectSourceCredential tells which credential reads project's Git source
// on host for actor (who must be able to read the project): the owner's
// personal token when the owner has one for host, else the platform's.
func (s *Store) ProjectSourceCredential(ctx context.Context, actor, project, host string) (SourceCredentialOwner, error) {
	if !validIDs(actor, project) || !validGitHost(host) {
		return SourceCredentialOwner{}, domain.ErrInvalid
	}
	return transaction(ctx, s, func(tx pgx.Tx) (SourceCredentialOwner, error) {
		if err := requireProject(ctx, tx, actor, project, false, false); err != nil {
			return SourceCredentialOwner{}, err
		}
		var o SourceCredentialOwner
		err := tx.QueryRow(ctx, `SELECT p.owner_id::text,u.disabled_at IS NOT NULL,
			EXISTS(SELECT 1 FROM user_git_credentials g WHERE g.user_id=p.owner_id AND g.host=$2)
			FROM projects p JOIN users u ON u.id=p.owner_id WHERE p.id=$1`, project, host).Scan(&o.OwnerID, &o.Disabled, &o.Personal)
		return o, err
	})
}

// GitCredentialAttempts is, per host, when the user last asked a host's API
// about a personal token (a save, failed or not, or a re-check).
func (s *Store) GitCredentialAttempts(ctx context.Context, user string) (map[string]time.Time, error) {
	if !validIDs(user) {
		return nil, domain.ErrInvalid
	}
	return transaction(ctx, s, func(tx pgx.Tx) (map[string]time.Time, error) {
		rows, err := tx.Query(ctx, "SELECT host,attempted_at FROM user_git_credential_attempts WHERE user_id=$1", user)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		out := map[string]time.Time{}
		for rows.Next() {
			var host string
			var at time.Time
			if err := rows.Scan(&host, &at); err != nil {
				return nil, err
			}
			out[host] = at.UTC()
		}
		return out, rows.Err()
	})
}

// reserveGitCredentialAttempt takes the user's one GET /user per interval
// for host, counted from the last save or re-check whether or not a token is
// stored. It returns the remaining wait when the reservation is refused.
func reserveGitCredentialAttempt(ctx context.Context, tx pgx.Tx, user, host string, interval time.Duration) (time.Duration, error) {
	var reserved bool
	err := tx.QueryRow(ctx, `INSERT INTO user_git_credential_attempts(user_id,host,attempted_at) VALUES($1,$2,clock_timestamp())
		ON CONFLICT(user_id,host) DO UPDATE SET attempted_at=clock_timestamp()
		WHERE user_git_credential_attempts.attempted_at <= clock_timestamp()-$3*interval '1 millisecond'
		RETURNING true`, user, host, interval.Milliseconds()).Scan(&reserved)
	if err == nil {
		return 0, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return 0, err
	}
	var ms float64
	if err := tx.QueryRow(ctx, `SELECT greatest(extract(epoch FROM attempted_at+$3*interval '1 millisecond'-clock_timestamp())*1000,1)
		FROM user_git_credential_attempts WHERE user_id=$1 AND host=$2`, user, host, interval.Milliseconds()).Scan(&ms); err != nil {
		return 0, err
	}
	return time.Duration(ms) * time.Millisecond, nil
}

func throttled(wait time.Duration, err error) error {
	if err != nil {
		return err
	}
	if wait > 0 {
		return &ThrottledError{RetryAfter: wait}
	}
	return nil
}

// ReserveGitCredentialCheck starts the user's re-check of their token for
// host: at most one GET /user per interval per user and host, saves
// included. A refused reservation is *ThrottledError; a host without a token
// is domain.ErrNotFound.
func (s *Store) ReserveGitCredentialCheck(ctx context.Context, user, host string, interval time.Duration) error {
	if !validIDs(user) || !validGitHost(host) || interval < time.Second {
		return domain.ErrInvalid
	}
	return throttled(transaction(ctx, s, func(tx pgx.Tx) (time.Duration, error) {
		if err := requireEnabledUser(ctx, tx, user); err != nil {
			return 0, err
		}
		var has bool
		if err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM user_git_credentials WHERE user_id=$1 AND host=$2)", user, host).Scan(&has); err != nil {
			return 0, err
		}
		if !has {
			return 0, domain.ErrNotFound
		}
		return reserveGitCredentialAttempt(ctx, tx, user, host, interval)
	}))
}

// ReserveGitCredentialSave limits saves like re-checks: a save asks the
// host's API too, and a refused token leaves no token row, so the limit is
// kept per user and host whether or not a token is stored.
func (s *Store) ReserveGitCredentialSave(ctx context.Context, user, host string, interval time.Duration) error {
	if !validIDs(user) || !validGitHost(host) || interval < time.Second {
		return domain.ErrInvalid
	}
	return throttled(transaction(ctx, s, func(tx pgx.Tx) (time.Duration, error) {
		if err := requireEnabledUser(ctx, tx, user); err != nil {
			return 0, err
		}
		return reserveGitCredentialAttempt(ctx, tx, user, host, interval)
	}))
}

// SaveGitCredential records that user saved a token for host whose GET /user
// answered for login: the row becomes valid, and the save is audited
// (account.git_credential_saved: host; never the login or the token: an
// administrator reads audit rows, and only the user sees their login).
func (s *Store) SaveGitCredential(ctx context.Context, user, host, login, tokenKind string) (GitCredential, error) {
	if !validIDs(user) || !validGitHost(host) || !github.ValidLogin(login) || (tokenKind != "" && tokenKind != "classic" && tokenKind != "fine_grained") {
		return GitCredential{}, domain.ErrInvalid
	}
	return transaction(ctx, s, func(tx pgx.Tx) (GitCredential, error) {
		if err := requireEnabledUser(ctx, tx, user); err != nil {
			return GitCredential{}, err
		}
		var kind any
		if tokenKind != "" {
			kind = tokenKind
		}
		c, err := scanGitCredential(tx.QueryRow(ctx, `INSERT INTO user_git_credentials(user_id,host,login,token_kind,state,last_check_result)
			VALUES($1,$2,$3,$4,'valid','valid')
			ON CONFLICT(user_id,host) DO UPDATE SET login=EXCLUDED.login,token_kind=EXCLUDED.token_kind,state='valid',last_check_result='valid',
				updated_at=clock_timestamp(),checked_at=clock_timestamp()
			RETURNING `+gitCredentialColumns, user, host, login, kind))
		if err != nil {
			return c, err
		}
		return c, writeAudit(ctx, tx, userAudit(ctx, user, AuditGitCredentialSaved).target("user", user).with(map[string]any{"host": host}))
	})
}

// RecordGitCredentialCheck stores the user's re-check of their token for
// host: valid (login answered) makes it valid, token_refused makes it
// rejected, and any other result (GitHub could not be asked) keeps the state.
// The check is audited (account.git_credential_checked: host, status).
func (s *Store) RecordGitCredentialCheck(ctx context.Context, user, host, result, login string) (GitCredential, error) {
	if !validIDs(user) || !validGitHost(host) || !checkResultForm.MatchString(result) || (login != "" && !github.ValidLogin(login)) || (result == "valid") != (login != "") {
		return GitCredential{}, domain.ErrInvalid
	}
	return transaction(ctx, s, func(tx pgx.Tx) (GitCredential, error) {
		if err := requireEnabledUser(ctx, tx, user); err != nil {
			return GitCredential{}, err
		}
		state := "state"
		switch result {
		case "valid":
			state = "'valid'"
		case "token_refused":
			state = "'rejected'"
		}
		c, err := scanGitCredential(tx.QueryRow(ctx, `UPDATE user_git_credentials SET state=`+state+`,last_check_result=$3,login=coalesce($4,login),checked_at=clock_timestamp(),updated_at=clock_timestamp()
			WHERE user_id=$1 AND host=$2 RETURNING `+gitCredentialColumns, user, host, result, optional(login)))
		if errors.Is(err, pgx.ErrNoRows) {
			return c, domain.ErrNotFound
		}
		if err != nil {
			return c, err
		}
		return c, writeAudit(ctx, tx, userAudit(ctx, user, AuditGitCredentialChecked).target("user", user).with(map[string]any{"host": host, "status": result}))
	})
}

func optional(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// MarkGitCredentialRejected records that the Git host or its API refused
// user's token for host while it was used (a pull-request lookup, a fetch):
// the row becomes rejected with result. Nothing happens without a row.
func (s *Store) MarkGitCredentialRejected(ctx context.Context, user, host, result string) error {
	if !validIDs(user) || !validGitHost(host) || !checkResultForm.MatchString(result) {
		return domain.ErrInvalid
	}
	_, err := transaction(ctx, s, func(tx pgx.Tx) (bool, error) {
		_, err := tx.Exec(ctx, `UPDATE user_git_credentials SET state='rejected',last_check_result=$3,checked_at=clock_timestamp(),updated_at=clock_timestamp()
			WHERE user_id=$1 AND host=$2`, user, host, result)
		return true, err
	})
	return err
}

// RemoveGitCredential deletes user's token row for host: by the user
// themself, or by an administrator for another account (who may remove but
// never read it). It returns the removed row; domain.ErrNotFound when there
// was none. Audited as account.git_credential_removed (host, user_id).
func (s *Store) RemoveGitCredential(ctx context.Context, by Principal, user, host string) (GitCredential, error) {
	if !by.valid() || !validIDs(user) || !validGitHost(host) {
		return GitCredential{}, domain.ErrInvalid
	}
	return transaction(ctx, s, func(tx pgx.Tx) (GitCredential, error) {
		if by.operator || by.user != user {
			if err := requireAdmin(ctx, tx, by); err != nil {
				return GitCredential{}, err
			}
		}
		c, err := scanGitCredential(tx.QueryRow(ctx, "DELETE FROM user_git_credentials WHERE user_id=$1 AND host=$2 RETURNING "+gitCredentialColumns, user, host))
		if errors.Is(err, pgx.ErrNoRows) {
			return c, domain.ErrNotFound
		}
		if err != nil {
			return c, err
		}
		return c, writeAudit(ctx, tx, principalAudit(by, AuditGitCredentialRemoved).target("user", user).with(map[string]any{"host": host, "user_id": user}))
	})
}

// GitCredentialCounts is, per host, how many users keep a personal token:
// all an administrator sees of them.
func (s *Store) GitCredentialCounts(ctx context.Context, by Principal) (map[string]int, error) {
	return transaction(ctx, s, func(tx pgx.Tx) (map[string]int, error) {
		if err := requireAdmin(ctx, tx, by); err != nil {
			return nil, err
		}
		rows, err := tx.Query(ctx, "SELECT host,count(*) FROM user_git_credentials GROUP BY host")
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		out := map[string]int{}
		for rows.Next() {
			var host string
			var n int
			if err := rows.Scan(&host, &n); err != nil {
				return nil, err
			}
			out[host] = n
		}
		return out, rows.Err()
	})
}

// requireOwnerForGitSourceChange refuses (ErrSourceOwnerOnly) a revision by
// anyone but the owner that changes where a Git source comes from: its kind,
// provider or repository address. The owner's personal token reads the
// registered repository of the owner's projects (A128), so a member or an
// administrator must not point a project at a repository the owner did not
// choose, whether or not the owner keeps a token now (one saved later would
// read it). Other settings, the branch included, stay open to managers.
func requireOwnerForGitSourceChange(ctx context.Context, tx pgx.Tx, actor, project string, next []byte) error {
	var owner string
	var raw []byte
	if err := tx.QueryRow(ctx, `SELECT p.owner_id::text,r.config->'source' FROM projects p
		JOIN project_revisions r ON r.project_id=p.id AND r.revision=p.current_revision WHERE p.id=$1`, project).Scan(&owner, &raw); err != nil {
		return err
	}
	if owner == actor {
		return nil
	}
	var cfg struct {
		Source json.RawMessage `json:"source"`
	}
	_ = json.Unmarshal(next, &cfg)
	if !sameGitOrigin(raw, cfg.Source) {
		return ErrSourceOwnerOnly
	}
	return nil
}

// sameGitOrigin: neither source is a Git source, or both name the same
// provider and repository address (the branch may differ).
func sameGitOrigin(a, b []byte) bool {
	type origin struct {
		Kind          string `json:"kind"`
		ProviderID    string `json:"provider_id"`
		RepositoryURL string `json:"repository_url"`
	}
	var x, y origin
	_ = json.Unmarshal(a, &x)
	_ = json.Unmarshal(b, &y)
	if x.Kind != string(domain.SourceGit) && y.Kind != string(domain.SourceGit) {
		return true
	}
	return x.Kind == y.Kind && x.ProviderID == y.ProviderID && strings.EqualFold(x.RepositoryURL, y.RepositoryURL)
}

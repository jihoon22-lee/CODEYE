package postgres

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/github"
)

// GitHubCheck is the latest check of one Git host's platform credential
// (GET /user with the stored token): by the service start (CheckedBy nil) or
// by an administrator's re-check. It never holds the token.
type GitHubCheck struct {
	Host string
	// Result is valid, token_refused, a github_* error kind, or
	// no_credential; "" while no check has finished.
	Result            string
	Login             string
	CheckedAt         *time.Time
	AttemptedAt       time.Time
	CheckedBy         *string
	CheckedByUsername *string
}

var checkResultForm = regexp.MustCompile(`^[a-z_]{1,64}$`)

// RecordGitHubCheck stores the outcome of a check of host. by is the
// operator for the check of a service start (no audit row: the start
// prints it) or an administrator's re-check, which is audited
// (github.credential_checked: host, status, login).
func (s *Store) RecordGitHubCheck(ctx context.Context, by Principal, host, result, login string) error {
	host = strings.ToLower(host)
	if !by.valid() || domain.ValidateHost(host) != nil || !checkResultForm.MatchString(result) || (login != "" && !github.ValidLogin(login)) {
		return domain.ErrInvalid
	}
	_, err := transaction(ctx, s, func(tx pgx.Tx) (bool, error) {
		var checker any
		if !by.operator {
			if err := requireAdmin(ctx, tx, by); err != nil {
				return false, err
			}
			checker = by.user
		}
		var account any
		if login != "" {
			account = login
		}
		if _, err := tx.Exec(ctx, `INSERT INTO github_credential_checks(host,attempted_at,checked_at,result,login,checked_by)
			VALUES($1,clock_timestamp(),clock_timestamp(),$2,$3,$4)
			ON CONFLICT(host) DO UPDATE SET attempted_at=greatest(github_credential_checks.attempted_at,EXCLUDED.attempted_at),
				checked_at=EXCLUDED.checked_at,result=EXCLUDED.result,login=EXCLUDED.login,checked_by=EXCLUDED.checked_by`,
			host, result, account, checker); err != nil {
			return false, err
		}
		if by.operator {
			return true, nil
		}
		detail := map[string]any{"host": host, "status": result}
		if login != "" {
			detail["login"] = login
		}
		return true, writeAudit(ctx, tx, principalAudit(by, AuditGitHubChecked).target("service", "github_credential").with(detail))
	})
	return err
}

// ReserveGitHubCheck starts an administrator's re-check of host: at most
// one per interval per host, counted from the last attempt (a check of a
// service start counts too). A refused reservation is *ThrottledError with
// the remaining wait and changes nothing.
func (s *Store) ReserveGitHubCheck(ctx context.Context, by Principal, host string, interval time.Duration) error {
	host = strings.ToLower(host)
	if !by.valid() || domain.ValidateHost(host) != nil || interval < time.Second {
		return domain.ErrInvalid
	}
	wait, err := transaction(ctx, s, func(tx pgx.Tx) (time.Duration, error) {
		if err := requireAdmin(ctx, tx, by); err != nil {
			return 0, err
		}
		var reserved bool
		err := tx.QueryRow(ctx, `INSERT INTO github_credential_checks(host,attempted_at) VALUES($1,clock_timestamp())
			ON CONFLICT(host) DO UPDATE SET attempted_at=clock_timestamp()
			WHERE github_credential_checks.attempted_at <= clock_timestamp()-$2*interval '1 millisecond'
			RETURNING true`, host, interval.Milliseconds()).Scan(&reserved)
		if err == nil {
			return 0, nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return 0, err
		}
		var ms float64
		if err := tx.QueryRow(ctx, `SELECT greatest(extract(epoch FROM attempted_at+$2*interval '1 millisecond'-clock_timestamp())*1000,1)
			FROM github_credential_checks WHERE host=$1`, host, interval.Milliseconds()).Scan(&ms); err != nil {
			return 0, err
		}
		return time.Duration(ms) * time.Millisecond, nil
	})
	if err != nil {
		return err
	}
	if wait > 0 {
		return &ThrottledError{RetryAfter: wait}
	}
	return nil
}

// GitHubChecks lists every host's latest check for an administrator.
func (s *Store) GitHubChecks(ctx context.Context, by Principal) (map[string]GitHubCheck, error) {
	return transaction(ctx, s, func(tx pgx.Tx) (map[string]GitHubCheck, error) {
		if err := requireAdmin(ctx, tx, by); err != nil {
			return nil, err
		}
		rows, err := tx.Query(ctx, `SELECT c.host,coalesce(c.result,''),coalesce(c.login,''),c.checked_at,c.attempted_at,c.checked_by::text,coalesce(u.username,u.email)
			FROM github_credential_checks c LEFT JOIN users u ON u.id=c.checked_by`)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		out := map[string]GitHubCheck{}
		for rows.Next() {
			var c GitHubCheck
			if err := rows.Scan(&c.Host, &c.Result, &c.Login, &c.CheckedAt, &c.AttemptedAt, &c.CheckedBy, &c.CheckedByUsername); err != nil {
				return nil, err
			}
			if c.CheckedAt != nil {
				t := c.CheckedAt.UTC()
				c.CheckedAt = &t
			}
			c.AttemptedAt = c.AttemptedAt.UTC()
			out[c.Host] = c
		}
		return out, rows.Err()
	})
}

// RecordGitHubTokenSaved records that an administrator saved a platform
// token for host and that GET /user with it answered for login: the host's
// latest check becomes that valid result, and the save is audited
// (account.github_token_set: host, login; never the token).
func (s *Store) RecordGitHubTokenSaved(ctx context.Context, by Principal, host, login string) error {
	host = strings.ToLower(host)
	if by.operator || !by.valid() || domain.ValidateHost(host) != nil || !github.ValidLogin(login) {
		return domain.ErrInvalid
	}
	_, err := transaction(ctx, s, func(tx pgx.Tx) (bool, error) {
		if err := requireAdmin(ctx, tx, by); err != nil {
			return false, err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO github_credential_checks(host,attempted_at,checked_at,result,login,checked_by)
			VALUES($1,clock_timestamp(),clock_timestamp(),'valid',$2,$3)
			ON CONFLICT(host) DO UPDATE SET attempted_at=greatest(github_credential_checks.attempted_at,EXCLUDED.attempted_at),
				checked_at=EXCLUDED.checked_at,result=EXCLUDED.result,login=EXCLUDED.login,checked_by=EXCLUDED.checked_by`,
			host, login, by.user); err != nil {
			return false, err
		}
		return true, writeAudit(ctx, tx, principalAudit(by, AuditGitHubTokenSet).target("service", "github_credential").with(map[string]any{"host": host, "login": login}))
	})
	return err
}

// RecordGitHubTokenRemoved audits an administrator's removal of the token
// they or another administrator saved for host (account.github_token_removed:
// host).
func (s *Store) RecordGitHubTokenRemoved(ctx context.Context, by Principal, host string) error {
	host = strings.ToLower(host)
	if by.operator || !by.valid() || domain.ValidateHost(host) != nil {
		return domain.ErrInvalid
	}
	_, err := transaction(ctx, s, func(tx pgx.Tx) (bool, error) {
		if err := requireAdmin(ctx, tx, by); err != nil {
			return false, err
		}
		return true, writeAudit(ctx, tx, principalAudit(by, AuditGitHubTokenRemoved).target("service", "github_credential").with(map[string]any{"host": host}))
	})
	return err
}

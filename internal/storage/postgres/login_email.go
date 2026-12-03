package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jihoon22-lee/CODEYE/internal/account"
	"github.com/jihoon22-lee/CODEYE/internal/domain"
)

// ErrHasLoginIdentifier refuses an email for a user that already has a
// username or an email (both are fixed once set; this path only gives a
// login-link-only user its first one).
var ErrHasLoginIdentifier = fmt.Errorf("%w: the user already has a login identifier", domain.ErrConflict)

// LoginEmail is a signed-in login-link-only user choosing the email and
// password it will sign in with from now on (the first administrator that
// `codeye up` creates is such a user).
type LoginEmail struct {
	SessionID, UserID string
	Email, Password   string
}

// SetLoginEmail gives a login-link-only user an email and a password, the
// same rules as registration: the normalized address must be unused
// (ErrEmailTaken), the password must pass account.CheckPassword
// (ErrInvalid), and the derivation takes one of the process's KDF slots
// outside any transaction. In one transaction the row is locked and checked
// to still have no identifier (ErrHasLoginIdentifier), the email and verifier
// are stored, every other session of the user and every unused login link
// end, and auth.login_email_set is written (without the address). This
// session stays and is returned.
func (s *Store) SetLoginEmail(ctx context.Context, in LoginEmail) (Session, error) {
	if !validIDs(in.SessionID, in.UserID) || len(in.Password) > 4*account.MaxPasswordLength || len(in.Email) > 1024 {
		return Session{}, domain.ErrInvalid
	}
	email, err := account.NormalizeEmail(in.Email)
	if err != nil {
		return Session{}, domain.ErrInvalid
	}
	c, err := readUserCredential(ctx, s, in.UserID)
	if err != nil {
		return Session{}, err
	}
	if !c.enabled {
		return Session{}, domain.ErrNotFound
	}
	if c.identifier != "" {
		return Session{}, ErrHasLoginIdentifier
	}
	if account.CheckPassword(in.Password, email, c.display) != nil {
		return Session{}, domain.ErrInvalid
	}
	release, err := s.acquireKDF(ctx)
	if err != nil {
		return Session{}, err
	}
	h, err := account.Derive(in.Password, s.kdfIterations())
	release()
	if err != nil {
		return Session{}, domain.ErrUnavailable
	}
	return transaction(ctx, s, func(tx pgx.Tx) (Session, error) {
		revoked, err := setEmailAndHash(ctx, tx, in.UserID, email, h, in.SessionID)
		if err != nil {
			return Session{}, err
		}
		sess, err := scanSession(tx.QueryRow(ctx, sessionSelect+" WHERE s.id=$1 AND s.user_id=$2 AND s.revoked_at IS NULL AND s.expires_at>clock_timestamp()", in.SessionID, in.UserID))
		if err != nil {
			return Session{}, err
		}
		e := userAudit(ctx, in.UserID, AuditLoginEmailSet).target("user", in.UserID).with(map[string]any{"sessions_revoked": revoked})
		return sess, writeAudit(ctx, tx, e)
	})
}

// SetOperatorLoginEmail is SetLoginEmail by the operator CLI: the verifier is
// derived by the caller and every session of the user ends.
func (s *Store) SetOperatorLoginEmail(ctx context.Context, id, email string, h account.Hash) (User, error) {
	if !validIDs(id) {
		return User{}, domain.ErrInvalid
	}
	n, err := account.NormalizeEmail(email)
	if err != nil {
		return User{}, domain.ErrInvalid
	}
	return transaction(ctx, s, func(tx pgx.Tx) (User, error) {
		revoked, err := setEmailAndHash(ctx, tx, id, n, h, "")
		if err != nil {
			return User{}, err
		}
		e := principalAudit(OperatorPrincipal(), AuditLoginEmailSet).target("user", id).with(map[string]any{"sessions_revoked": revoked})
		if err := writeAudit(ctx, tx, e); err != nil {
			return User{}, err
		}
		return readUser(ctx, tx, id)
	})
}

// readUserCredential reads the user's credential row without a lock (the
// write transaction checks it again).
func readUserCredential(ctx context.Context, s *Store, id string) (credential, error) {
	return transaction(ctx, s, func(tx pgx.Tx) (credential, error) {
		return readCredential(ctx, tx, "id=$1", id, "")
	})
}

// setEmailAndHash stores the first email and the verifier of an enabled
// login-link-only user locked in tx, ends its unused login links and
// revokes its sessions other than keep ("" revokes all). It returns the
// number of revoked sessions.
func setEmailAndHash(ctx context.Context, tx pgx.Tx, user, email string, h account.Hash, keep string) (int64, error) {
	c, err := readCredential(ctx, tx, "id=$1", user, "FOR UPDATE")
	if err != nil {
		return 0, err
	}
	if !c.enabled {
		return 0, domain.ErrNotFound
	}
	if c.identifier != "" {
		return 0, ErrHasLoginIdentifier
	}
	var taken bool
	if err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM users WHERE email=$1)", email).Scan(&taken); err != nil {
		return 0, err
	}
	if taken {
		return 0, ErrEmailTaken
	}
	if _, err := tx.Exec(ctx, "UPDATE users SET email=$2 WHERE id=$1", user, email); err != nil {
		var pgerr *pgconn.PgError
		if errors.As(err, &pgerr) && pgerr.ConstraintName == "users_email_unique" {
			return 0, ErrEmailTaken
		}
		return 0, err
	}
	if err := storeHash(ctx, tx, user, &h, false); err != nil {
		return 0, err
	}
	if err := retireLaunchTokens(ctx, tx, user); err != nil {
		return 0, err
	}
	tag, err := tx.Exec(ctx, "UPDATE auth_sessions SET revoked_at=clock_timestamp() WHERE user_id=$1 AND id IS DISTINCT FROM $2::uuid AND revoked_at IS NULL", user, nullID(keep))
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}

func nullID(id string) any {
	if id == "" {
		return nil
	}
	return id
}

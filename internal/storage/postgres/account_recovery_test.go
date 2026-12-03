package postgres

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
)

func newToken() string { return domain.Digest([]byte(domain.NewID())) }

// TC-482: a disabled user can be enabled again by an administrator or the
// operator. Old sessions and links stay ended, memberships and the
// administrator role apply again, the change is audited once, and a
// disabled administrator cannot enable anyone (itself included).
func TestEnableAccount(t *testing.T) {
	s := fastStore(t)
	ctx := context.Background()
	admin := newAccount(t, s, OperatorPrincipal(), "admin-a", true)
	other := newAccount(t, s, OperatorPrincipal(), "admin-b", true)
	dana := newAccount(t, s, OperatorPrincipal(), "dana", false)
	project, err := s.CreateProject(ctx, admin.ID, "shared", []byte(`{"source":{"kind":"local"}}`))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetMember(ctx, admin.ID, project.ID, dana.ID, domain.RoleViewer); err != nil {
		t.Fatal(err)
	}
	sess, err := login(s, "dana", testPassword, "192.0.2.1")
	if err != nil {
		t.Fatal(err)
	}
	link := newToken()
	if err := s.IssueLaunchToken(ctx, dana.ID, link, time.Hour); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DisableAccount(ctx, UserPrincipal(admin.ID), dana.ID); err != nil {
		t.Fatal(err)
	}
	// A disabled administrator cannot enable another user or itself.
	if _, err := s.DisableAccount(ctx, UserPrincipal(admin.ID), other.ID); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{dana.ID, other.ID} {
		if _, err := s.EnableAccount(ctx, UserPrincipal(other.ID), id); !errors.Is(err, domain.ErrForbidden) {
			t.Fatalf("disabled admin enables %s: %v", id, err)
		}
	}
	if _, err := s.EnableAccount(ctx, UserPrincipal(dana.ID), dana.ID); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("disabled user enables itself: %v", err)
	}
	if _, err := s.EnableAccount(ctx, UserPrincipal(admin.ID), domain.NewID()); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("unknown user: %v", err)
	}
	u, err := s.EnableAccount(ctx, UserPrincipal(admin.ID), dana.ID)
	if err != nil || u.DisabledAt != nil {
		t.Fatalf("enable: %+v %v", u, err)
	}
	// Enabling again changes nothing and writes no second row.
	if _, err := s.EnableAccount(ctx, UserPrincipal(admin.ID), dana.ID); err != nil {
		t.Fatal(err)
	}
	if rows := auditRows(t, s, AuditUserEnabled); len(rows) != 1 {
		t.Fatalf("audit rows %v", rows)
	}
	// The old session stays revoked and the link issued before the disable does not sign in.
	if _, err := s.SessionByTokenHash(ctx, sess.tokenHashForTest(t, s)); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("old session: %v", err)
	}
	if _, err := s.ExchangeLaunchToken(ctx, link, newToken(), time.Hour); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("old link: %v", err)
	}
	// The password works again and the membership applies again.
	if _, err := login(s, "dana", testPassword, "192.0.2.1"); err != nil {
		t.Fatalf("login after enable: %v", err)
	}
	if _, err := s.GetProject(ctx, dana.ID, project.ID); err != nil {
		t.Fatalf("membership after enable: %v", err)
	}
	// The administrator role kept on a disabled row applies again; the operator can enable too.
	if u, err := s.EnableAccount(ctx, OperatorPrincipal(), other.ID); err != nil || !u.IsAdmin || u.DisabledAt != nil {
		t.Fatalf("operator enable: %+v %v", u, err)
	}
	if _, err := s.ListUsers(ctx, UserPrincipal(other.ID), "", 10); err != nil {
		t.Fatalf("re-enabled admin: %v", err)
	}
}

// tokenHashForTest reads the stored token hash of a session (tests only).
func (sess Session) tokenHashForTest(t *testing.T, s *Store) string {
	t.Helper()
	var h string
	if err := s.pool.QueryRow(context.Background(), "SELECT token_sha256 FROM auth_sessions WHERE id=$1", sess.ID).Scan(&h); err != nil {
		t.Fatal(err)
	}
	return h
}

package postgres

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/account"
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

// TC-480: a login-link-only user (the first administrator) chooses an email
// and a password. Registration's rules apply, the other sessions and unused
// links end, the audit row names no address, the email then signs in, and a
// new operator link still gives a full session.
func TestSetLoginEmail(t *testing.T) {
	s := fastStore(t)
	ctx := context.Background()
	admin, err := s.CreateAccount(ctx, OperatorPrincipal(), NewAccount{DisplayName: "admin", IsAdmin: true})
	if err != nil {
		t.Fatal(err)
	}
	signIn := func() Session {
		t.Helper()
		link := newToken()
		if err := s.IssueLaunchToken(ctx, admin.ID, link, time.Hour); err != nil {
			t.Fatal(err)
		}
		sess, err := s.ExchangeLaunchToken(ctx, link, newToken(), time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		return sess
	}
	this, other := signIn(), signIn()
	unused := newToken()
	if err := s.IssueLaunchToken(ctx, admin.ID, unused, time.Hour); err != nil {
		t.Fatal(err)
	}
	named := newAccount(t, s, OperatorPrincipal(), "someone", false)
	if _, err := s.RegisterAccount(ctx, Registration{Email: "taken@example.test", Password: testPassword, SessionTokenSHA256: newToken(), TTL: time.Hour}); err != nil {
		t.Fatal(err)
	}
	set := func(email, password string) (Session, error) {
		return s.SetLoginEmail(ctx, LoginEmail{SessionID: this.ID, UserID: admin.ID, Email: email, Password: password})
	}
	if _, err := set(" Taken@Example.test ", testPassword); !errors.Is(err, ErrEmailTaken) {
		t.Fatalf("taken email: %v", err)
	}
	for _, bad := range [][2]string{{"not an address", testPassword}, {"admin@example.test", "short"}, {"admin@example.test", "admin@example.test"}, {"admin@example.test", "admin"}} {
		if _, err := set(bad[0], bad[1]); !errors.Is(err, domain.ErrInvalid) {
			t.Fatalf("%q accepted: %v", bad, err)
		}
	}
	// A user with a username cannot take this path.
	if _, err := s.SetLoginEmail(ctx, LoginEmail{SessionID: this.ID, UserID: named.ID, Email: "x@example.test", Password: testPassword}); !errors.Is(err, ErrHasLoginIdentifier) {
		t.Fatalf("username user: %v", err)
	}
	sess, err := set("Admin@Example.test", testPassword)
	if err != nil || sess.ID != this.ID || sess.Email == nil || *sess.Email != "admin@example.test" || !sess.HasPassword || sess.MustChangePassword {
		t.Fatalf("set: %+v %v", sess, err)
	}
	if _, err := set("again@example.test", testPassword); !errors.Is(err, ErrHasLoginIdentifier) {
		t.Fatalf("second set: %v", err)
	}
	if _, err := s.SessionByTokenHash(ctx, this.tokenHashForTest(t, s)); err != nil {
		t.Fatalf("this session ended: %v", err)
	}
	if _, err := s.SessionByTokenHash(ctx, other.tokenHashForTest(t, s)); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("other session: %v", err)
	}
	if _, err := s.ExchangeLaunchToken(ctx, unused, newToken(), time.Hour); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("unused link: %v", err)
	}
	if _, err := s.PasswordLogin(ctx, PasswordLogin{Email: "ADMIN@example.test", Password: testPassword, Client: "192.0.2.9", SessionTokenSHA256: newToken(), TTL: time.Hour}); err != nil {
		t.Fatalf("email login: %v", err)
	}
	rows := auditRows(t, s, AuditLoginEmailSet)
	if len(rows) != 1 || strings.Contains(fmt.Sprint(rows), "example.test") || strings.Contains(fmt.Sprint(rows), testPassword) {
		t.Fatalf("audit rows %v", rows)
	}
	// The operator's link (codeye open) still signs the administrator in, not gated to a password change.
	if after := signIn(); after.MustChangePassword || !after.IsAdmin {
		t.Fatalf("link after email: %+v", after)
	}
	// The operator CLI path refuses a user that has an identifier and takes a link-only one.
	h, err := account.Derive(testPassword, s.kdfIterations())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetOperatorLoginEmail(ctx, admin.ID, "z@example.test", h); !errors.Is(err, ErrHasLoginIdentifier) {
		t.Fatalf("operator on user with email: %v", err)
	}
	plain, err := s.CreateUserNamed(ctx, "plain")
	if err != nil {
		t.Fatal(err)
	}
	if u, err := s.SetOperatorLoginEmail(ctx, plain, "plain@example.test", h); err != nil || u.Email == nil || !u.HasPassword {
		t.Fatalf("operator set: %+v %v", u, err)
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

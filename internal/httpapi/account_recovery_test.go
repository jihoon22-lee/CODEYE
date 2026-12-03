package httpapi

import (
	"context"
	"testing"
	"time"
)

// TC-480: the first administrator (a login-link-only user) sets an email and
// a password over HTTP, signs in with them, and a user that already has a
// login identifier is refused. The account's other sessions end and its
// unused links stop working; the session that set the email stays.
func TestFirstAdministratorSetsLoginEmail(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	id, err := e.store.CreateUserNamed(ctx, "admin")
	if err != nil {
		t.Fatal(err)
	}
	first := e.login(id)
	second := e.login(id)
	unused := NewToken()
	if err := e.store.IssueLaunchToken(ctx, id, TokenHash(unused), 10*time.Minute); err != nil {
		t.Fatal(err)
	}
	with := opts{cookie: first.cookie, csrf: first.csrf}
	const pw = "a long enough passphrase"
	e.do("POST", "/api/v1/session/email", map[string]string{"email": "admin@example.test"}, with).want(t, 400, "INVALID_REQUEST")
	e.do("POST", "/api/v1/session/email", map[string]string{"email": "admin@example.test", "new_password": "short"}, with).want(t, 422, "VALIDATION_FAILED")
	e.do("POST", "/api/v1/session/email", map[string]string{"email": "admin@example.test", "new_password": pw}, opts{cookie: first.cookie}).want(t, 403, "CSRF_REJECTED")
	// Before the change both sessions work.
	e.do("GET", "/api/v1/session", nil, opts{cookie: second.cookie}).want(t, 200, "")
	r := e.do("POST", "/api/v1/session/email", map[string]string{"email": " Admin@Example.test ", "new_password": pw}, with).want(t, 200, "")
	if r.body["email"] != "admin@example.test" || r.body["has_password"] != true || r.body["user_id"] != id {
		t.Fatalf("session view %s", r.raw)
	}
	e.do("GET", "/api/v1/session", nil, opts{cookie: first.cookie}).want(t, 200, "")
	e.do("GET", "/api/v1/session", nil, opts{cookie: second.cookie}).want(t, 401, "UNAUTHENTICATED")
	e.do("POST", "/api/v1/session", map[string]string{"launch_token": unused}, opts{}).want(t, 401, "UNAUTHENTICATED")

	e.do("POST", "/api/v1/session/email", map[string]string{"email": "other@example.test", "new_password": pw}, with).want(t, 409, "CONFLICT")
	login := e.do("POST", "/api/v1/session", map[string]string{"email": "admin@example.test", "password": pw}, opts{}).want(t, 201, "")
	if login.body["user_id"] != id {
		t.Fatalf("email login %s", login.raw)
	}
	// Another link-only user cannot take the same address.
	otherID, err := e.store.CreateUserNamed(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	other := e.login(otherID)
	e.do("POST", "/api/v1/session/email", map[string]string{"email": "ADMIN@example.test", "new_password": pw}, opts{cookie: other.cookie, csrf: other.csrf}).want(t, 409, "EMAIL_TAKEN")
}

// TC-482: an administrator enables a disabled user; the user's old session
// stays ended and a non-administrator gets 403. With reset_password the
// earlier password stops working in the same request and a reset link comes
// back; a login-link-only user cannot take that option and stays disabled.
func TestAdministratorEnablesUser(t *testing.T) {
	e := newEnv(t)
	admin := e.login(e.newAdminAccount("root"))
	const pw = "a long enough passphrase"
	dana := e.account("dana", pw, false)
	old := e.loginPassword("dana", pw)
	as := opts{cookie: admin.cookie, csrf: admin.csrf}
	keep := map[string]bool{"reset_password": false}
	e.do("POST", "/api/v1/admin/users/"+dana+"/disable", nil, as).want(t, 200, "")
	e.do("POST", "/api/v1/admin/users/"+dana+"/enable", keep, opts{cookie: old.cookie, csrf: old.csrf}).want(t, 401, "UNAUTHENTICATED")
	e.do("POST", "/api/v1/admin/users/"+dana+"/enable", keep, opts{cookie: admin.cookie}).want(t, 403, "CSRF_REJECTED")
	e.do("POST", "/api/v1/admin/users/"+dana+"/enable", map[string]any{}, as).want(t, 400, "INVALID_REQUEST")
	e.do("POST", "/api/v1/admin/users/"+dana+"/enable", map[string]any{"reset_password": "yes"}, as).want(t, 400, "INVALID_REQUEST")
	r := e.do("POST", "/api/v1/admin/users/"+dana+"/enable", keep, as).want(t, 200, "")
	if u, _ := r.body["user"].(map[string]any); u["disabled"] != false || u["disabled_at"] != nil || r.body["login_link"] != nil {
		t.Fatalf("enabled view %s", r.raw)
	}
	e.do("GET", "/api/v1/session", nil, opts{cookie: old.cookie}).want(t, 401, "UNAUTHENTICATED")
	fresh := e.loginPassword("dana", pw)
	e.do("POST", "/api/v1/admin/users/"+dana+"/enable", keep, opts{cookie: fresh.cookie, csrf: fresh.csrf}).want(t, 403, "FORBIDDEN")
	e.do("POST", "/api/v1/admin/users/00000000-0000-4000-8000-000000000000/enable", keep, as).want(t, 404, "NOT_FOUND")

	// Enable with a reset: the earlier password is refused straight away.
	e.do("POST", "/api/v1/admin/users/"+dana+"/disable", nil, as).want(t, 200, "")
	r = e.do("POST", "/api/v1/admin/users/"+dana+"/enable", map[string]bool{"reset_password": true}, as).want(t, 200, "")
	u, _ := r.body["user"].(map[string]any)
	link, _ := r.body["login_link"].(map[string]any)
	if u["disabled"] != false || u["has_password"] != false || u["must_change_password"] != true || link == nil || link["url"] == nil || link["expires_at"] == nil {
		t.Fatalf("enable with reset %s", r.raw)
	}
	e.passwordLogin("dana", pw).want(t, 401, "UNAUTHENTICATED")
	reset, _ := e.exchangeLink(link["url"].(string))
	if s := e.do("GET", "/api/v1/session", nil, opts{cookie: reset.cookie}).want(t, 200, ""); s.body["must_change_password"] != true {
		t.Fatalf("reset session %s", s.raw)
	}
	var audits int
	if err := e.pool.QueryRow(context.Background(), "SELECT count(*) FROM audit_events WHERE target_id=$1 AND action IN ('user.enabled','auth.password_reset')", dana).Scan(&audits); err != nil || audits != 3 {
		t.Fatalf("audit rows %d %v", audits, err)
	}

	// A login-link-only user has no password to reset.
	linkOnly := e.newUser()
	e.do("POST", "/api/v1/admin/users/"+linkOnly.id+"/disable", nil, as).want(t, 200, "")
	e.do("POST", "/api/v1/admin/users/"+linkOnly.id+"/enable", map[string]bool{"reset_password": true}, as).want(t, 409, "RESET_NOT_APPLICABLE")
	users := e.do("GET", "/api/v1/admin/users", nil, as).want(t, 200, "")
	for _, it := range users.body["items"].([]any) {
		if m := it.(map[string]any); m["id"] == linkOnly.id && m["disabled"] != true {
			t.Fatalf("refused enable enabled the user %v", m)
		}
	}
	e.do("POST", "/api/v1/admin/users/"+linkOnly.id+"/enable", keep, as).want(t, 200, "")
}

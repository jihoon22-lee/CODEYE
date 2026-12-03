package httpapi

import (
	"context"
	"testing"
)

// TC-480: the first administrator (a login-link-only user) sets an email and
// a password over HTTP, signs in with them, and a user that already has a
// login identifier is refused.
func TestFirstAdministratorSetsLoginEmail(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	id, err := e.store.CreateUserNamed(ctx, "admin")
	if err != nil {
		t.Fatal(err)
	}
	first := e.login(id)
	with := opts{cookie: first.cookie, csrf: first.csrf}
	const pw = "a long enough passphrase"
	e.do("POST", "/api/v1/session/email", map[string]string{"email": "admin@example.test"}, with).want(t, 400, "INVALID_REQUEST")
	e.do("POST", "/api/v1/session/email", map[string]string{"email": "admin@example.test", "new_password": "short"}, with).want(t, 422, "VALIDATION_FAILED")
	e.do("POST", "/api/v1/session/email", map[string]string{"email": "admin@example.test", "new_password": pw}, opts{cookie: first.cookie}).want(t, 403, "CSRF_REJECTED")
	r := e.do("POST", "/api/v1/session/email", map[string]string{"email": " Admin@Example.test ", "new_password": pw}, with).want(t, 200, "")
	if r.body["email"] != "admin@example.test" || r.body["has_password"] != true || r.body["user_id"] != id {
		t.Fatalf("session view %s", r.raw)
	}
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
// stays ended and a non-administrator gets 403.
func TestAdministratorEnablesUser(t *testing.T) {
	e := newEnv(t)
	admin := e.login(e.newAdminAccount("root"))
	const pw = "a long enough passphrase"
	dana := e.account("dana", pw, false)
	old := e.loginPassword("dana", pw)
	as := opts{cookie: admin.cookie, csrf: admin.csrf}
	e.do("POST", "/api/v1/admin/users/"+dana+"/disable", nil, as).want(t, 200, "")
	e.do("POST", "/api/v1/admin/users/"+dana+"/enable", nil, opts{cookie: old.cookie, csrf: old.csrf}).want(t, 401, "UNAUTHENTICATED")
	r := e.do("POST", "/api/v1/admin/users/"+dana+"/enable", nil, as).want(t, 200, "")
	if r.body["disabled"] != false || r.body["disabled_at"] != nil {
		t.Fatalf("enabled view %s", r.raw)
	}
	e.do("GET", "/api/v1/session", nil, opts{cookie: old.cookie}).want(t, 401, "UNAUTHENTICATED")
	fresh := e.loginPassword("dana", pw)
	e.do("POST", "/api/v1/admin/users/"+dana+"/enable", nil, opts{cookie: fresh.cookie, csrf: fresh.csrf}).want(t, 403, "FORBIDDEN")
	e.do("POST", "/api/v1/admin/users/00000000-0000-4000-8000-000000000000/enable", nil, as).want(t, 404, "NOT_FOUND")
}

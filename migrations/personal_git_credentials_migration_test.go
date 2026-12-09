package migrations

import (
	"errors"
	"testing"
)

// TestPersonalGitCredentialsMigration applies 0001-0023 with a user, then
// 0024: the personal token table holds only metadata (no token column), one
// row per user and lower-case host, a state of valid or rejected and a
// structured last result; nodes gain the server-side service_agent mark
// (one unrevoked node at most); attempts gain the credential kind and host, both
// or neither and only personal/platform/none/unknown; the audit vocabulary takes the
// three personal token actions and is still closed; reapplying changes
// nothing and a 0023 binary refuses the result.
// TC-1018
func TestPersonalGitCredentialsMigration(t *testing.T) {
	schema, open := isolatedSchema(t)
	ctx := testCtx(t)
	c := open()
	if err := applyFS(ctx, c, embeddedPrefix(t, 23), "m"); err != nil {
		t.Fatalf("apply 0001-0023: %v", err)
	}
	user := newID()
	mustExec(t, ctx, c, "INSERT INTO users(id,username) VALUES($1,'erin')", user)
	if err := applyFS(ctx, c, embeddedPrefix(t, 24), "m"); err != nil {
		t.Fatalf("apply 0024 on populated schema: %v", err)
	}
	insert := "INSERT INTO user_git_credentials(user_id,host,login,token_kind,state,last_check_result) VALUES($1,$2,$3,$4,$5,$6)"
	mustExec(t, ctx, c, insert, user, "github.com", "octo", "classic", "valid", "valid")
	mustExec(t, ctx, c, insert, user, "ghe.example.test:8443", "octo", nil, "rejected", "git_rejected")
	execState(t, ctx, c, "23505", insert, user, "github.com", "octo", nil, "valid", "valid")
	execState(t, ctx, c, "23514", insert, user, "GitHub.example.test", "octo", nil, "valid", "valid")
	execState(t, ctx, c, "23514", insert, user, "a.example.test", "octo", nil, "unknown", "valid")
	execState(t, ctx, c, "23514", insert, user, "b.example.test", "octo", "pat", "valid", "valid")
	execState(t, ctx, c, "23514", insert, user, "c.example.test", "octo", nil, "valid", "Not A Code")
	execState(t, ctx, c, "23502", insert, user, "d.example.test", nil, nil, "valid", "valid")
	execState(t, ctx, c, "23503", insert, newID(), "e.example.test", "octo", nil, "valid", "valid")
	var tokenColumns int
	if err := c.QueryRow(ctx, `SELECT count(*) FROM information_schema.columns WHERE table_schema=$1 AND table_name='user_git_credentials'
		AND column_name NOT IN ('user_id','host','login','token_kind','state','last_check_result','created_at','updated_at','checked_at')`, schema).Scan(&tokenColumns); err != nil || tokenColumns != 0 {
		t.Fatalf("unexpected columns %d %v", tokenColumns, err)
	}
	var attemptColumns int
	if err := c.QueryRow(ctx, `SELECT count(*) FROM information_schema.columns WHERE table_schema=$1 AND table_name='attempts'
		AND column_name IN ('source_credential','source_credential_host') AND is_nullable='YES'`, schema).Scan(&attemptColumns); err != nil || attemptColumns != 2 {
		t.Fatalf("attempt columns %d %v", attemptColumns, err)
	}
	if !relationExists(t, ctx, c, schema, "user_git_credentials_host_idx") {
		t.Fatal("host index missing")
	}
	// The save and re-check throttle keeps a row per user and host whether or
	// not a token row exists, and holds no token.
	mustExec(t, ctx, c, "INSERT INTO user_git_credential_attempts(user_id,host) VALUES($1,'github.com')", user)
	execState(t, ctx, c, "23505", "INSERT INTO user_git_credential_attempts(user_id,host) VALUES($1,'github.com')", user)
	execState(t, ctx, c, "23514", "INSERT INTO user_git_credential_attempts(user_id,host) VALUES($1,'GitHub.com')", user)
	var throttleColumns int
	if err := c.QueryRow(ctx, `SELECT count(*) FROM information_schema.columns WHERE table_schema=$1 AND table_name='user_git_credential_attempts'
		AND column_name NOT IN ('user_id','host','attempted_at')`, schema).Scan(&throttleColumns); err != nil || throttleColumns != 0 {
		t.Fatalf("unexpected throttle columns %d %v", throttleColumns, err)
	}
	// nodes.service_agent: false by default, at most one unrevoked node.
	var serviceColumn int
	if err := c.QueryRow(ctx, `SELECT count(*) FROM information_schema.columns WHERE table_schema=$1 AND table_name='nodes'
		AND column_name='service_agent' AND is_nullable='NO' AND column_default='false'`, schema).Scan(&serviceColumn); err != nil || serviceColumn != 1 {
		t.Fatalf("nodes.service_agent %d %v", serviceColumn, err)
	}
	if !relationExists(t, ctx, c, schema, "nodes_one_service_agent") {
		t.Fatal("service agent index missing")
	}
	audit := "INSERT INTO audit_events(actor_kind,actor_user_id,action) VALUES('user',$1,$2)"
	for _, a := range []string{"account.git_credential_saved", "account.git_credential_checked", "account.git_credential_removed", "account.github_token_set", "attempt.stale_rejected"} {
		mustExec(t, ctx, c, audit, user, a)
	}
	execState(t, ctx, c, "23514", audit, user, "account.git_credential_read")
	if err := applyFS(ctx, c, embeddedPrefix(t, 24), "m"); err != nil {
		t.Fatalf("reapply: %v", err)
	}
	if h := historyRows(t, ctx, c); len(h) != 24 {
		t.Fatalf("history %v", h)
	}
	if err := applyFS(ctx, c, embeddedPrefix(t, 23), "m"); !errors.Is(err, ErrUnknownVersion) {
		t.Fatalf("0023 binary on 0024 schema: %v", err)
	}
}

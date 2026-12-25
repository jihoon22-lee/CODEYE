package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/storage/postgres"
)

// withStdin replaces the password input with a pipe carrying text.
func withStdin(t *testing.T, text string) {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.WriteString(text); err != nil {
		t.Fatal(err)
	}
	_ = w.Close()
	prev := passwordStdin
	passwordStdin = r
	t.Cleanup(func() { passwordStdin = prev; _ = r.Close() })
}

// TC-154
func TestUserAccountCommands(t *testing.T) {
	pool, _ := isolatedStore(t)
	ctx := context.Background()
	const secret = "operator chosen passphrase"
	withStdin(t, secret+"\n")
	code, out, errOut := cli(t, "user", "create", "--username", "Admin.One", "--admin", "--name", "First admin")
	if code != 0 {
		t.Fatalf("create admin: %d %s", code, errOut)
	}
	var created map[string]string
	if err := json.Unmarshal([]byte(out), &created); err != nil || created["username"] != "admin.one" {
		t.Fatalf("output %q", out)
	}
	admin := created["id"]
	if strings.Contains(out+errOut, secret) {
		t.Fatal("password echoed")
	}
	var isAdmin, hasPassword bool
	if err := pool.QueryRow(ctx, "SELECT is_admin,password_hash IS NOT NULL FROM users WHERE id=$1", admin).Scan(&isAdmin, &hasPassword); err != nil || !isAdmin || !hasPassword {
		t.Fatalf("stored admin %v %v %v", isAdmin, hasPassword, err)
	}
	var plain int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM users WHERE position($1::bytea in coalesce(password_hash,'')) > 0", []byte(secret)).Scan(&plain); err != nil || plain != 0 {
		t.Fatal("password stored in clear")
	}

	// Policy, duplicates, and passwords never from flags.
	withStdin(t, "short\n")
	if code, _, _ := cli(t, "user", "create", "--username", "weak"); code != 2 {
		t.Fatal("weak password accepted")
	}
	withStdin(t, secret+"\n")
	if code, _, errOut := cli(t, "user", "create", "--username", "ADMIN.ONE"); code != 1 || !strings.Contains(errOut, "taken") {
		t.Fatalf("duplicate username: %d %s", code, errOut)
	}
	if code, _, _ := cli(t, "user", "create", "--username", "x", "--password", secret); code != 2 {
		t.Fatal("--password flag accepted")
	}

	// --password-file must not be readable by others.
	dir := t.TempDir()
	loose := filepath.Join(dir, "loose")
	if err := os.WriteFile(loose, []byte("another long passphrase\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// Set the group bit after creation so the test is independent of umask.
	if err := os.Chmod(loose, 0o640); err != nil {
		t.Fatal(err)
	}
	if code, _, errOut := cli(t, "user", "create", "--username", "bob", "--password-file", loose); code != 2 || strings.Contains(errOut, "another long") {
		t.Fatalf("group-readable password file: %d %s", code, errOut)
	}
	tight := filepath.Join(dir, "tight")
	if err := os.WriteFile(tight, []byte("another long passphrase\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	code, out, errOut = cli(t, "user", "create", "--username", "bob", "--password-file", tight)
	if code != 0 {
		t.Fatal(errOut)
	}
	bob := idOf(t, out)

	// passwd revokes sessions and can force a change.
	withStdin(t, "a third long passphrase\n")
	if code, _, errOut := cli(t, "user", "passwd", "--username", "bob", "--must-change"); code != 0 {
		t.Fatal(errOut)
	}
	var must bool
	if err := pool.QueryRow(ctx, "SELECT must_change_password FROM users WHERE id=$1", bob).Scan(&must); err != nil || !must {
		t.Fatal("must-change not stored")
	}
	_, linkOnly, _ := cli(t, "user", "create")
	withStdin(t, secret+"\n")
	if code, _, _ := cli(t, "user", "passwd", "--id", idOf(t, linkOnly)); code != 1 {
		t.Fatal("password for a user without username")
	}
	// TC-480: the operator gives the login-link-only user an email and a password, once.
	withStdin(t, secret+"\n")
	if code, out, errOut := cli(t, "user", "passwd", "--id", idOf(t, linkOnly), "--email", "First@Example.test"); code != 0 || !strings.Contains(out, "email and password set") {
		t.Fatalf("login email: %d %s %s", code, out, errOut)
	}
	var email string
	if err := pool.QueryRow(ctx, "SELECT email FROM users WHERE id=$1", idOf(t, linkOnly)).Scan(&email); err != nil || email != "first@example.test" {
		t.Fatalf("email %q %v", email, err)
	}
	withStdin(t, secret+"\n")
	if code, _, _ := cli(t, "user", "passwd", "--id", idOf(t, linkOnly), "--email", "again@example.test"); code != 1 {
		t.Fatal("second email accepted")
	}
	if code, _, _ := cli(t, "user", "passwd", "--id", idOf(t, linkOnly), "--email", "a@example.test", "--must-change"); code != 2 {
		t.Fatal("--email with --must-change accepted")
	}

	// Administrator role and the last-administrator rule.
	if code, _, errOut := cli(t, "user", "admin", "--username", "admin.one", "--unset"); code != 1 || !strings.Contains(errOut, "last enabled administrator") {
		t.Fatalf("last admin demoted: %d %s", code, errOut)
	}
	if code, _, _ := cli(t, "user", "disable", "--username", "admin.one"); code != 1 {
		t.Fatal("last admin disabled")
	}
	if code, _, _ := cli(t, "user", "admin", "--username", "bob", "--set", "--unset"); code != 2 {
		t.Fatal("both --set and --unset accepted")
	}
	if code, _, errOut := cli(t, "user", "admin", "--username", "bob", "--set"); code != 0 {
		t.Fatal(errOut)
	}
	if code, _, errOut := cli(t, "user", "disable", "--username", "admin.one"); code != 0 {
		t.Fatal(errOut)
	}
	if code, _, _ := cli(t, "user", "disable", "--id", bob, "--username", "bob"); code != 2 {
		t.Fatal("both --id and --username accepted")
	}
	// TC-482: the operator enables the disabled administrator again; a second enable changes nothing.
	if code, out, errOut := cli(t, "user", "enable", "--username", "admin.one"); code != 0 || !strings.Contains(out, "user enabled") {
		t.Fatalf("enable: %d %s %s", code, out, errOut)
	}
	if code, out, _ := cli(t, "user", "enable", "--username", "admin.one"); code != 0 || !strings.Contains(out, "already enabled") {
		t.Fatalf("enable again: %d %s", code, out)
	}
	if code, _, _ := cli(t, "user", "enable", "--username", "nobody.here"); code != 1 {
		t.Fatal("unknown user enabled")
	}
	if code, _, errOut := cli(t, "user", "disable", "--username", "admin.one"); code != 0 {
		t.Fatal(errOut)
	}
	// With --reset-password the same step clears the password and writes a reset link.
	linkFile := filepath.Join(dir, "reset-link")
	if code, out, errOut := cli(t, "user", "enable", "--username", "admin.one", "--reset-password", "--output", linkFile); code != 0 || !strings.Contains(out, "password cleared") || strings.Contains(out, "#launch=") {
		t.Fatalf("enable with reset: %d %s %s", code, out, errOut)
	}
	if link, err := os.ReadFile(linkFile); err != nil || !strings.Contains(string(link), "/#launch=") {
		t.Fatalf("reset link file %q %v", link, err)
	}
	var enabled, cleared, mustChange bool
	if err := pool.QueryRow(ctx, "SELECT disabled_at IS NULL,password_hash IS NULL,must_change_password FROM users WHERE username='admin.one'").Scan(&enabled, &cleared, &mustChange); err != nil || !enabled || !cleared || !mustChange {
		t.Fatalf("after enable with reset: %v %v %v %v", enabled, cleared, mustChange, err)
	}
	if code, _, errOut := cli(t, "user", "disable", "--username", "admin.one"); code != 0 {
		t.Fatal(errOut)
	}
	// A login-link-only user has no password to reset and stays disabled.
	_, another, _ := cli(t, "user", "create")
	if code, _, errOut := cli(t, "user", "disable", "--id", idOf(t, another)); code != 0 {
		t.Fatal(errOut)
	}
	if code, _, errOut := cli(t, "user", "enable", "--id", idOf(t, another), "--reset-password", "--output", linkFile+"2"); code != 1 || !strings.Contains(errOut, "no password to reset") {
		t.Fatalf("link-only reset: %d %s", code, errOut)
	}
	if _, err := os.Stat(linkFile + "2"); !os.IsNotExist(err) {
		t.Fatalf("link written for a refused reset: %v", err)
	}

	code, out, _ = cli(t, "user", "list")
	var list struct {
		Items []struct {
			ID       string  `json:"id"`
			Username *string `json:"username"`
			IsAdmin  bool    `json:"is_admin"`
			Disabled bool    `json:"disabled"`
		} `json:"items"`
	}
	if code != 0 || json.Unmarshal([]byte(out), &list) != nil || len(list.Items) != 4 || strings.Contains(out, "hash") {
		t.Fatalf("list %d %s", code, out)
	}

	// Every change is audited as the operator.
	var rows int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM audit_events WHERE actor_kind='operator_cli' AND action IN
		('user.created','auth.password_set','user.admin_granted','user.disabled','user.enabled')`).Scan(&rows); err != nil || rows != 12 {
		t.Fatalf("operator audit rows %d %v", rows, err)
	}
	var leaked int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM audit_events WHERE detail::text LIKE '%passphrase%'").Scan(&leaked); err != nil || leaked != 0 {
		t.Fatal("password in audit detail")
	}
}

func TestUserPasswordReopensStoreAfterReading(t *testing.T) {
	isolatedStore(t)
	_, out, _ := cli(t, "user", "create")
	id := idOf(t, out)
	original := openStore
	defer func() { openStore = original }()
	opened := 0
	openStore = func(ctx context.Context) (*postgres.Store, error) {
		opened++
		return original(ctx)
	}
	for _, extra := range [][]string{{"--email", "new@example.test"}, nil} {
		opened = 0
		withStdin(t, "long test passphrase only\n")
		if code, _, detail := cli(t, append([]string{"user", "passwd", "--id", id}, extra...)...); code != 0 || opened != 2 {
			t.Fatalf("exit %d, opened %d times: %s", code, opened, detail)
		}
	}
}

func TestInvalidCommandChoicesExplainUsage(t *testing.T) {
	cfg, _ := toolsConfig(t, "{}")
	for _, tc := range []struct {
		args   []string
		option string
	}{
		{[]string{"tools", "--json", "--checklist"}, "--json"},
		{[]string{"backup", "--config", cfg, "--format", "bad"}, "--format"},
		{[]string{"restore", "--config", cfg, "--from", t.TempDir(), "--format", "bad"}, "--format"},
		{[]string{"restore", "--config", cfg}, "--from"},
		{[]string{"cleanup", "--format", "bad"}, "--format"},
	} {
		code, _, detail := cli(t, tc.args...)
		if code != 2 || !strings.Contains(detail, tc.option) {
			t.Fatalf("%s: exit %d, %q", tc.args[0], code, detail)
		}
	}
}

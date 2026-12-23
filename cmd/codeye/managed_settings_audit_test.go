package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/httpapi"
	"github.com/jihoon22-lee/CODEYE/internal/instance"
	"github.com/jihoon22-lee/CODEYE/internal/storage/postgres"
)

// recorded stands in for an audit row that was written.
func recorded() error { return nil }

// TC-1884, TC-1885: an administrator's requests against the real settings
// file and database. The audit gains one row for a save that changed the
// settings and for a question the model was asked, and for nothing else.
// When the row cannot be written, the settings file keeps its bytes and the
// model is not asked.
func TestAdministratorSettingsAndTheirAuditRows(t *testing.T) {
	skipWithSystemConfig(t)
	pool, _ := isolatedStore(t)
	home := t.TempDir()
	state, settings, asked := filepath.Join(home, "state"), filepath.Join(home, "codeye.json"), filepath.Join(home, "asked")
	openCode := writeOpenCodeScript(t, filepath.Join(home, "opencode"), testedOpenCode, ": > '"+asked+"'\nexit 1")
	goTool, err := exec.LookPath("go")
	if err != nil {
		t.Skip("go unavailable")
	}
	config, _ := json.Marshal(map[string]any{"schema_version": "0.1", "state_dir": state})
	layout := instance.Layout{Root: state}
	if err := errors.Join(os.WriteFile(settings, config, 0o600), layout.WriteRuntimeDefaults(map[string]string{})); err != nil {
		t.Fatal(err)
	}
	previousEnv := instanceModelEnv
	instanceModelEnv = func() instance.ModelEnv { return instance.ModelEnv{Home: home} }
	t.Cleanup(func() { instanceModelEnv = previousEnv })

	store, err := openStore(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	admin, err := store.CreateUser(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetAdmin(t.Context(), postgres.OperatorPrincipal(), admin, true); err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv, err := httpapi.New(httpapi.Config{Listen: netip.MustParseAddrPort(ln.Addr().String()), WebDir: t.TempDir(), ArtifactDir: filepath.Join(home, "artifacts"), SweepInterval: -1,
		Logger: slog.New(slog.NewJSONHandler(io.Discard, nil)), Instance: &httpapi.Instance{StateDir: state,
			RuntimePaths: managedRuntimePaths{path: settings, layout: layout}, OpenCode: newManagedOpenCode(settings, state, true, "")}}, store)
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	web := &httptest.Server{Listener: ln, Config: &http.Server{Handler: srv}}
	web.Start()
	defer web.Close()

	jar, _ := cookiejar.New(nil)
	client, csrf := &http.Client{Jar: jar}, ""
	do := func(method, path string, body any) (int, map[string]any) {
		t.Helper()
		var raw []byte
		if body != nil {
			raw, _ = json.Marshal(body)
		}
		req, err := http.NewRequestWithContext(t.Context(), method, web.URL+"/api/v1/"+path, bytes.NewReader(raw))
		if err != nil {
			t.Fatal(err)
		}
		for name, value := range map[string]string{"Origin": web.URL, "Content-Type": "application/json", "X-CODEYE-CSRF": csrf} {
			req.Header.Set(name, value)
		}
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var answer map[string]any
		_ = json.NewDecoder(res.Body).Decode(&answer)
		return res.StatusCode, answer
	}
	token := httpapi.NewToken()
	if err := store.IssueLaunchToken(t.Context(), admin, httpapi.TokenHash(token), time.Minute); err != nil {
		t.Fatal(err)
	}
	status, session := do("POST", "session", map[string]string{"launch_token": token})
	if status != http.StatusCreated {
		t.Fatalf("login %d %v", status, session)
	}
	csrf = session["csrf_token"].(string)

	inDatabase := func(sql string) {
		t.Helper()
		if _, err := pool.Exec(t.Context(), sql); err != nil {
			t.Fatal(err)
		}
	}
	inDatabase(`CREATE FUNCTION refuse_audit() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'audit refused'; END $$`)
	const tools, connection, check = "admin/runtime-paths", "admin/opencode", "admin/opencode/probe"
	path := func(value string) any { return map[string]any{"paths": map[string]string{"go": value}} }
	connect := func(executable string) any {
		return map[string]string{"executable": executable, "config_file": nativeProbeFile(t, home, "@ai-sdk/openai-compatible"), "credential_file": "", "model": ""}
	}
	before := string(config)
	for _, step := range []struct {
		name, method, path string
		body               any
		refuseRow          bool
		status             int
		changes, asks      bool
		rows               string // every settings row after the step
	}{
		{"a path that is not a Go executable", "PATCH", tools, path(filepath.Join(home, "missing")), false, 422, false, false, ""},
		{"a tool path without its row", "PATCH", tools, path(goTool), true, 503, false, false, ""},
		{"a tool path", "PATCH", tools, path(goTool), false, 200, true, false, "runtime_paths:save"},
		{"the same tool path again", "PATCH", tools, path(goTool), false, 200, false, false, "runtime_paths:save"},
		{"a check without a model", "POST", check, nil, false, 200, false, false, "runtime_paths:save"},
		{"an OpenCode path that does not exist", "PUT", connection, connect(filepath.Join(home, "missing")), false, 422, false, false, "runtime_paths:save"},
		{"a connection without its row", "PUT", connection, connect(openCode), true, 503, false, false, "runtime_paths:save"},
		{"a connection", "PUT", connection, connect(openCode), false, 200, true, false, "runtime_paths:save opencode:save"},
		{"a check without its row", "POST", check, nil, true, 503, false, false, "runtime_paths:save opencode:save"},
		{"a check", "POST", check, nil, false, 200, false, true, "runtime_paths:save opencode:save opencode:probe"},
	} {
		if step.refuseRow {
			inDatabase(`CREATE TRIGGER refuse_audit BEFORE INSERT ON audit_events FOR EACH ROW EXECUTE FUNCTION refuse_audit()`)
		}
		status, answer := do(step.method, step.path, step.body)
		if step.refuseRow {
			inDatabase(`DROP TRIGGER refuse_audit ON audit_events`)
		}
		if status != step.status {
			t.Fatalf("%s: %d %v", step.name, status, answer)
		}
		after, err := os.ReadFile(settings)
		if err != nil || (string(after) != before) != step.changes {
			t.Fatalf("%s: the settings file went from %s to %s (%v)", step.name, before, after, err)
		}
		before = string(after)
		if _, err := os.Stat(asked); (err == nil) != step.asks {
			t.Fatalf("%s: the model was asked: %t", step.name, err == nil)
		}
		var rows string
		if err := pool.QueryRow(t.Context(), `SELECT coalesce(string_agg(target_id || ':' || (detail->>'kind'), ' ' ORDER BY id),'') FROM audit_events WHERE action='service.settings_set'`).Scan(&rows); err != nil || rows != step.rows {
			t.Fatalf("%s: audit rows %q, %v", step.name, rows, err)
		}
	}
}

package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptrace"
	"strings"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/storage/postgres"
)

type refusingRuntimePaths struct{ testRuntimePaths }

func (*refusingRuntimePaths) Save(context.Context, map[string]string, func() error) (RuntimePathSettings, error) {
	return RuntimePathSettings{}, &InvalidRuntimePath{Name: "go"}
}

type refusingOpenCode struct{ testOpenCodeConnection }

func (*refusingOpenCode) Save(OpenCodeFields, func() error) (OpenCodeSettings, error) {
	return OpenCodeSettings{Reason: "opencode_unavailable"}, ErrOpenCodeValidation
}
func (*refusingOpenCode) Probe(context.Context, func() error) (OpenCodeSettings, error) {
	return OpenCodeSettings{}, ErrOpenCodeBusy
}

// wantNoSettingsRow fails when the audit names a settings operation.
func (e *env) wantNoSettingsRow() {
	e.t.Helper()
	var rows []string
	if err := e.pool.QueryRow(context.Background(), `SELECT coalesce(array_agg(target_id || ':' || detail::text ORDER BY id),'{}') FROM audit_events WHERE action='service.settings_set'`).Scan(&rows); err != nil || len(rows) != 0 {
		e.t.Fatalf("nothing was saved or asked, but the audit says %q (%v)", rows, err)
	}
}

// TC-1884, TC-1885: a save the service refuses and a connection check it does
// not start leave no audit row.
func TestRefusedLocalSettingsLeaveNoAuditRow(t *testing.T) {
	e := newEnv(t)
	e.inst = &Instance{StateDir: t.TempDir(), RuntimePaths: &refusingRuntimePaths{}, OpenCode: &refusingOpenCode{}}
	e.start(t.TempDir())
	admin := e.login(e.newAdminAccount("settings-admin"))
	e.do("PATCH", "/api/v1/admin/runtime-paths", map[string]any{"paths": map[string]string{"go": "/typo/go"}}, admin.o()).want(t, 422, "VALIDATION_FAILED")
	e.do("PUT", "/api/v1/admin/opencode", OpenCodeFields{Executable: "/typo/opencode", Model: "example/model"}, admin.o()).want(t, 422, "VALIDATION_FAILED")
	e.do("POST", "/api/v1/admin/opencode/probe", nil, admin.o()).want(t, 409, "CONFLICT")
	e.wantNoSettingsRow()
}

// TC-1884: an administrator who loses the role changes nothing. Before the
// body arrives, the save does not start (it would run the named programs);
// during the save, the record refuses and the change goes back.
func TestDemotedAdministratorSavesNoLocalSettings(t *testing.T) {
	e := newEnv(t)
	paths := &testRuntimePaths{}
	e.inst = &Instance{StateDir: t.TempDir(), RuntimePaths: paths}
	e.start(t.TempDir())
	id := e.newAdminAccount("settings-admin")
	admin := e.login(id)
	e.newAdminAccount("other-admin")
	setAdmin := func(on bool) {
		if _, err := e.store.SetAdmin(context.Background(), postgres.OperatorPrincipal(), id, on); err != nil {
			t.Error(err)
		}
	}
	const url = "/api/v1/admin/runtime-paths"
	patch := map[string]any{"paths": map[string]string{"go": "/service/bin/go"}}

	// The server asks for the body once the session's role has been checked.
	raw, _ := json.Marshal(patch)
	ctx := httptrace.WithClientTrace(t.Context(), &httptrace.ClientTrace{Got100Continue: func() { setAdmin(false) }})
	req, err := http.NewRequestWithContext(ctx, "PATCH", e.hs.URL+url, bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	for name, value := range map[string]string{"Expect": "100-continue", "Content-Type": "application/json", "Origin": "http://" + e.host, csrfHeader: admin.csrf} {
		req.Header.Set(name, value)
	}
	req.AddCookie(&http.Cookie{Name: sessionCookie, Value: admin.cookie})
	transport := &http.Transport{ExpectContinueTimeout: time.Minute}
	defer transport.CloseIdleConnections()
	res, err := transport.RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != 403 || paths.saves != 0 {
		t.Fatalf("demoted before the body arrived: %d, %d saves started", res.StatusCode, paths.saves)
	}

	setAdmin(true)
	paths.saving = func() { setAdmin(false) }
	e.do("PATCH", url, patch, admin.o()).want(t, 403, "FORBIDDEN")
	if paths.saves != 1 {
		t.Fatalf("%d saves started", paths.saves)
	}
	e.wantNoSettingsRow()
}

// TC-1884: when the audit row cannot be written the request fails, and a
// change that could not be put back is named in the service's log.
func TestLocalSettingsThatCannotBeUndoneAreLogged(t *testing.T) {
	e := newEnv(t)
	paths := &testRuntimePaths{undo: errors.New("no space left on device")}
	e.inst = &Instance{StateDir: t.TempDir(), RuntimePaths: paths}
	e.start(t.TempDir())
	admin := e.login(e.newAdminAccount("settings-admin"))
	for _, q := range []string{
		`CREATE FUNCTION refuse_audit() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'audit refused'; END $$`,
		`CREATE TRIGGER refuse_audit BEFORE INSERT ON audit_events FOR EACH ROW EXECUTE FUNCTION refuse_audit()`,
	} {
		if _, err := e.pool.Exec(t.Context(), q); err != nil {
			t.Fatal(err)
		}
	}
	e.do("PATCH", "/api/v1/admin/runtime-paths", map[string]any{"paths": map[string]string{"go": "/service/bin/go"}}, admin.o()).want(t, 503, "UNAVAILABLE")
	if log := e.logs.String(); !strings.Contains(log, "could not be undone") || !strings.Contains(log, "no space left on device") {
		t.Fatalf("log %s", log)
	}
}

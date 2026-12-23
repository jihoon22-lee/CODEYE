package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/instance"
	"github.com/jihoon22-lee/CODEYE/internal/storage/postgres"
	"github.com/jihoon22-lee/CODEYE/internal/worker/opencode"
)

type testOpenCodeConnection struct {
	mu       sync.Mutex
	settings OpenCodeSettings
	// listings counts the Get calls (which list models); statuses the Status calls.
	listings, statuses int
	// detections counts the Detect calls; detectErr is what they answer.
	detections int
	detectErr  error
}

func (m *testOpenCodeConnection) Status() (OpenCodeSettings, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.statuses++
	view := m.settings
	view.Editable = true
	view.Models = []opencode.RegisteredModel{}
	view.ModelsSource = ModelsSourceNone
	return view, nil
}

func (m *testOpenCodeConnection) Get() (OpenCodeSettings, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.listings++
	view := m.settings
	view.Editable = true
	view.Models = []opencode.RegisteredModel{{ID: "example/model", Name: "Example", Provider: "Example server", Default: true}}
	view.ModelsSource = ModelsSourceConfigFile
	return view, nil
}

func (m *testOpenCodeConnection) Save(fields OpenCodeFields, record func() error) (OpenCodeSettings, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := record(); err != nil {
		return OpenCodeSettings{}, &instance.UnrecordedError{Err: err}
	}
	probe := "not_probed"
	m.settings = OpenCodeSettings{OpenCodeFields: fields, Editable: true, Configured: true, EffectiveModel: &fields.Model, Probe: &probe}
	return m.settings, nil
}

func (m *testOpenCodeConnection) Probe(ctx context.Context, record func() error) (OpenCodeSettings, error) {
	if err := ctx.Err(); err != nil {
		return OpenCodeSettings{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := record(); err != nil {
		return OpenCodeSettings{}, &instance.UnrecordedError{Err: err}
	}
	probe := "failed"
	m.settings.Probe = &probe
	view := m.settings
	view.Reason = "model_auth_failed"
	return view, nil
}

func (m *testOpenCodeConnection) Detect(ctx context.Context) (OpenCodeDetection, error) {
	if err := ctx.Err(); err != nil {
		return OpenCodeDetection{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.detections++
	if m.detectErr != nil {
		return OpenCodeDetection{}, m.detectErr
	}
	return OpenCodeDetection{
		Executables: []DetectedExecutable{{Path: "~/.opencode/bin/opencode", Version: "2.4.5", Support: "tested"}},
		ConfigFile: DetectedConfigFile{Exists: true, Name: "opencode.json", Path: "~/.config/opencode/opencode.json",
			Models: []opencode.RegisteredModel{{ID: "local/Local LLM", Name: "Local LLM", Provider: "Local", Default: true}}},
		Login: DetectedLogin{StoreFound: true},
	}, nil
}

func TestAdminOpenCodeConnection(t *testing.T) {
	const path = "/api/v1/admin/opencode"
	e := newEnv(t)
	e.inst = &Instance{StateDir: filepath.Join(t.TempDir(), "state"), OpenCode: &testOpenCodeConnection{}}
	e.start(t.TempDir())
	admin := e.login(e.newAdminAccount("model-admin"))
	member := e.newUser()
	fields := OpenCodeFields{Executable: "~/bin/opencode", ConfigFile: "/service/opencode.jsonc", CredentialFile: "/service/private/auth.json", Model: "example/model"}

	initial := e.do("GET", path, nil, admin.o()).want(t, 200, "")
	if initial.body["editable"] != true || initial.body["configured"] != false || initial.body["effective_model"] != nil || initial.body["probe"] != nil {
		t.Fatalf("unexpected initial connection: %s", initial.raw)
	}
	// The registered models are names only, in the shape the screen reads.
	listed, _ := initial.body["models"].([]any)
	if len(listed) != 1 || initial.body["models_source"] != "config_file" || initial.body["models_file"] != nil || initial.body["models_error"] != nil {
		t.Fatalf("unexpected registered models: %s", initial.raw)
	}
	if model, _ := listed[0].(map[string]any); len(model) != 4 || model["id"] != "example/model" || model["name"] != "Example" || model["provider"] != "Example server" || model["default"] != true {
		t.Fatalf("unexpected registered model: %s", initial.raw)
	}
	e.do("GET", path, nil, member.o()).want(t, 403, "FORBIDDEN")
	e.do("PUT", path, fields, member.o()).want(t, 403, "FORBIDDEN")
	e.do("POST", path+"/probe", nil, member.o()).want(t, 403, "FORBIDDEN")
	missingCSRF := admin.o()
	missingCSRF.csrf = ""
	e.do("POST", path+"/probe", nil, missingCSRF).want(t, 403, "CSRF_REJECTED")
	e.do("PUT", path, map[string]any{"model": "example/model"}, admin.o()).want(t, 400, "INVALID_REQUEST")
	e.do("PUT", path, map[string]any{"model": "example/model", "executable": "", "config_file": "", "credential_file": "", "api_key": "must-never-be-echoed"}, admin.o()).want(t, 400, "INVALID_REQUEST")
	badPath := fields
	badPath.ConfigFile = "relative/config.json"
	e.do("PUT", path, badPath, admin.o()).want(t, 422, "VALIDATION_FAILED")
	e.do("POST", path+"/probe", `{"model":"unsaved/override"}`, admin.o()).want(t, 400, "INVALID_REQUEST")

	saved := e.do("PUT", path, fields, admin.o()).want(t, 200, "")
	for _, r := range []resp{saved, e.do("GET", path, nil, admin.o()).want(t, 200, "")} {
		if r.body["effective_model"] != fields.Model || r.body["credential_file"] != fields.CredentialFile || r.body["probe"] != "not_probed" || r.body["configured"] != true {
			t.Fatalf("expected saved, unprobed settings: %s", r.raw)
		}
	}
	adminSetup := e.do("GET", "/api/v1/setup", nil, admin.o()).want(t, 200, "")
	if model := adminSetup.body["model"].(map[string]any); model["id"] != fields.Model || model["probe"] != "not_probed" {
		t.Fatalf("expected live model metadata in setup: %s", adminSetup.raw)
	}
	memberSetup := e.do("GET", "/api/v1/setup", nil, member.o()).want(t, 200, "")
	// The setup summary needs no model listing: it never calls Get.
	if conn := e.inst.OpenCode.(*testOpenCodeConnection); conn.statuses == 0 || conn.listings != 2 {
		t.Fatalf("setup listed models: %d status calls, %d listings (the two GET /admin/opencode only)", conn.statuses, conn.listings)
	}
	if model := memberSetup.body["model"].(map[string]any); model["configured"] != true || model["id"] != nil || model["probe"] != nil || strings.Contains(string(memberSetup.raw), fields.CredentialFile) {
		t.Fatalf("unexpected model metadata in member setup: %s", memberSetup.raw)
	}
	probed := e.do("POST", path+"/probe", nil, admin.o()).want(t, 200, "")
	if probed.body["effective_model"] != fields.Model || probed.body["probe"] != "failed" || probed.body["reason"] != "model_auth_failed" {
		t.Fatalf("probe did not report the saved model's outcome: %s", probed.raw)
	}
	ctx := context.Background()
	if err := e.store.RecordLocalSettingsOperation(ctx, postgres.UserPrincipal(member.id), "opencode", "probe"); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("non-admin store authorization = %v", err)
	}
	if err := e.store.RecordLocalSettingsOperation(ctx, postgres.UserPrincipal(admin.id), "opencode", "unknown"); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("unknown operation = %v", err)
	}
	var events []string
	if err := e.pool.QueryRow(ctx, `SELECT array_agg(action || ':' || detail::text ORDER BY id) FROM audit_events WHERE target_type='service' AND target_id='opencode'`).Scan(&events); err != nil {
		t.Fatal(err)
	}
	if len(events) != 2 || events[0] != `service.settings_set:{"kind": "save"}` || events[1] != `service.settings_set:{"kind": "probe"}` {
		t.Fatalf("unexpected OpenCode audit detail: %v", events)
	}
	if strings.Contains(e.logs.String(), fields.CredentialFile) || strings.Contains(e.logs.String(), "must-never-be-echoed") {
		t.Fatal("request values reached server logs")
	}
}

func TestAdminOpenCodeWithoutManagedInstance(t *testing.T) {
	e := newEnv(t)
	admin := e.login(e.newAdminAccount("model-admin"))
	const path = "/api/v1/admin/opencode"
	r := e.do("GET", path, nil, admin.o()).want(t, 200, "")
	if r.body["editable"] != false || r.body["configured"] != false || r.body["effective_model"] != nil || r.body["probe"] != nil {
		t.Fatalf("unexpected read-only settings: %s", r.raw)
	}
	if models, ok := r.body["models"].([]any); !ok || len(models) != 0 || r.body["models_source"] != "none" {
		t.Fatalf("a read-only view lists no models: %s", r.raw)
	}
	e.do("PUT", path, OpenCodeFields{}, admin.o()).want(t, 409, "CONFLICT")
	e.do("POST", path+"/probe", nil, admin.o()).want(t, 409, "CONFLICT")
}

// The registered models are four fields of names each, and the source fields
// say where they came from; the optional path and error are left out.
func TestOpenCodeSettingsModelsShape(t *testing.T) {
	data, err := json.Marshal(OpenCodeSettings{Models: []opencode.RegisteredModel{{ID: "local/Local LLM", Name: "Local LLM", Provider: "Local AI", Default: true}}, ModelsSource: ModelsSourceDefaultConfig, ModelsFile: "~/.config/opencode/opencode.json"})
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	models := got["models"].([]any)
	if len(models) != 1 || got["models_source"] != "default_config" || got["models_file"] != "~/.config/opencode/opencode.json" || got["models_error"] != nil {
		t.Fatalf("%s", data)
	}
	if want := (map[string]any{"id": "local/Local LLM", "name": "Local LLM", "provider": "Local AI", "default": true}); !reflect.DeepEqual(models[0], want) {
		t.Fatalf("%s", data)
	}
}

// The login mode and the data directory are optional in a save: an absent
// field keeps what the connection has, a given one is validated, and a data
// directory belongs to the store login alone.
func TestAdminOpenCodeLoginFields(t *testing.T) {
	const path = "/api/v1/admin/opencode"
	e := newEnv(t)
	e.inst = &Instance{StateDir: filepath.Join(t.TempDir(), "state"), OpenCode: &testOpenCodeConnection{}}
	e.start(t.TempDir())
	admin := e.login(e.newAdminAccount("login-admin"))
	base := map[string]any{"model": "openai/gpt-6.2-sol", "executable": "", "config_file": "", "credential_file": ""}
	with := func(extra map[string]any) map[string]any {
		out := map[string]any{}
		for k, v := range base {
			out[k] = v
		}
		for k, v := range extra {
			out[k] = v
		}
		return out
	}
	e.do("PUT", path, with(map[string]any{"opencode_login": "both"}), admin.o()).want(t, 422, "VALIDATION_FAILED")
	e.do("PUT", path, with(map[string]any{"opencode_data_dir": "/srv/oc-data"}), admin.o()).want(t, 422, "VALIDATION_FAILED")
	e.do("PUT", path, with(map[string]any{"opencode_login": "store", "opencode_data_dir": "relative"}), admin.o()).want(t, 422, "VALIDATION_FAILED")
	saved := e.do("PUT", path, with(map[string]any{"opencode_login": "store", "opencode_data_dir": "/srv/oc-data"}), admin.o()).want(t, 200, "")
	if saved.body["opencode_login"] != "store" || saved.body["opencode_data_dir"] != "/srv/oc-data" {
		t.Fatalf("%s", saved.raw)
	}
	// An older client that names neither field keeps the saved login.
	kept := e.do("PUT", path, with(nil), admin.o()).want(t, 200, "")
	if kept.body["opencode_login"] != "store" || kept.body["opencode_data_dir"] != "/srv/oc-data" {
		t.Fatalf("%s", kept.raw)
	}
	// An unrelated change keeps it too; only an explicit value changes it, and
	// an explicit empty one means managed (the web client always sends the
	// current value, so it never resets by omission).
	other := with(map[string]any{"model": "openai/gpt-6.2-terra"})
	changed := e.do("PUT", path, other, admin.o()).want(t, 200, "")
	if changed.body["opencode_login"] != "store" || changed.body["model"] != "openai/gpt-6.2-terra" {
		t.Fatalf("%s", changed.raw)
	}
	reset := e.do("PUT", path, with(map[string]any{"opencode_login": ""}), admin.o()).want(t, 200, "")
	if reset.body["opencode_login"] != "managed" || reset.body["opencode_data_dir"] != "" {
		t.Fatalf("%s", reset.raw)
	}
}

// The detection is for administrators only, reads and changes nothing (no
// audit row, no saved setting), and is answered in the documented shape. A
// busy detection and an installation the web does not manage are conflicts.
func TestAdminOpenCodeDetection(t *testing.T) {
	const path = "/api/v1/admin/opencode/detected"
	e := newEnv(t)
	conn := &testOpenCodeConnection{}
	e.inst = &Instance{StateDir: filepath.Join(t.TempDir(), "state"), OpenCode: conn}
	e.start(t.TempDir())
	admin := e.login(e.newAdminAccount("detect-admin"))
	member := e.newUser()
	e.do("GET", path, nil, member.o()).want(t, 403, "FORBIDDEN")
	e.do("GET", path+"?x=1", nil, admin.o()).want(t, 400, "INVALID_REQUEST")
	if conn.detections != 0 {
		t.Fatalf("a refused request ran the detection %d times", conn.detections)
	}
	got := e.do("GET", path, nil, admin.o()).want(t, 200, "")
	if conn.detections != 1 {
		t.Fatalf("detections: %d", conn.detections)
	}
	var shape struct {
		Executables []map[string]any `json:"executables"`
		ConfigFile  map[string]any   `json:"config_file"`
		Login       map[string]any   `json:"login"`
	}
	if err := json.Unmarshal(got.raw, &shape); err != nil || len(got.body) != 3 {
		t.Fatalf("shape: %s", got.raw)
	}
	if len(shape.Executables) != 1 || len(shape.Executables[0]) != 3 || shape.Executables[0]["path"] != "~/.opencode/bin/opencode" ||
		shape.Executables[0]["version"] != "2.4.5" || shape.Executables[0]["support"] != "tested" {
		t.Fatalf("executables: %s", got.raw)
	}
	if shape.ConfigFile["exists"] != true || shape.ConfigFile["path"] != "~/.config/opencode/opencode.json" || shape.ConfigFile["name"] != "opencode.json" ||
		shape.ConfigFile["models_truncated"] != false || shape.Login["store_found"] != true {
		t.Fatalf("configuration or login: %s", got.raw)
	}
	if models, _ := shape.ConfigFile["models"].([]any); len(models) != 1 || len(models[0].(map[string]any)) != 4 {
		t.Fatalf("models: %s", got.raw)
	}
	// Reading changes nothing: no settings audit row for the detection.
	var rows int
	if err := e.pool.QueryRow(context.Background(), `SELECT count(*) FROM audit_events WHERE target_type='service' AND target_id='opencode'`).Scan(&rows); err != nil || rows != 0 {
		t.Fatalf("audit rows after detection: %d, %v", rows, err)
	}
	// What the service machine holds is not in what other users read.
	setup := e.do("GET", "/api/v1/setup", nil, member.o()).want(t, 200, "")
	for _, leaked := range []string{".opencode", "opencode.json", "Local LLM"} {
		if strings.Contains(string(setup.raw), leaked) {
			t.Fatalf("setup holds %q: %s", leaked, setup.raw)
		}
	}
	conn.detectErr = ErrOpenCodeBusy
	e.do("GET", path, nil, admin.o()).want(t, 409, "CONFLICT")
	conn.detectErr = errors.New("boom")
	e.do("GET", path, nil, admin.o()).want(t, 503, "UNAVAILABLE")
}

// An installation whose OpenCode connection is not managed by the web has
// nothing to detect for.
func TestAdminOpenCodeDetectionNeedsManagedInstallation(t *testing.T) {
	e := newEnv(t)
	e.inst = &Instance{StateDir: filepath.Join(t.TempDir(), "state")}
	e.start(t.TempDir())
	admin := e.login(e.newAdminAccount("detect-static"))
	e.do("GET", "/api/v1/admin/opencode/detected", nil, admin.o()).want(t, 409, "CONFLICT")
}

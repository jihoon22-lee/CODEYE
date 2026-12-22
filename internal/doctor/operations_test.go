package doctor

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/backup"
	"github.com/jihoon22-lee/CODEYE/internal/instance"
	"github.com/jihoon22-lee/CODEYE/internal/toolfind"
)

func instanceConfig(t *testing.T, base, listen string) *instance.Config {
	t.Helper()
	q := func(s string) string { b, _ := json.Marshal(s); return string(b) }
	raw := `{"schema_version":"0.1","state_dir":` + q(filepath.Join(base, "state")) + `,"listen":` + q(listen) +
		`,"database":{"mode":"external"},"source_roots":[{"label":"work","path":` + q(filepath.Join(base, "src")) + `}]` +
		`,"quota":{"logs_bytes":10,"workspace_bytes":1073741824},"backup_dir":` + q(filepath.Join(base, "backups")) + `}`
	cfg, err := instance.Parse([]byte(raw), nil)
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

func writeManifest(t *testing.T, dir string, at time.Time) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(map[string]any{"format": backup.Format, "created_at": at})
	if err := os.WriteFile(filepath.Join(dir, backup.ManifestFile), raw, 0o600); err != nil {
		t.Fatal(err)
	}
}

// TC-126 (docs/OPERATIONS.md#codeye-doctor): doctor --config reports every storage area
// against its limit, the newest backup's age and the start/stop state; the
// section is absent without --config.
func TestOperationsStorageBackupAndProcesses(t *testing.T) {
	base := t.TempDir()
	// A listener nobody recorded: the listen address is in use.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	cfg := instanceConfig(t, base, ln.Addr().String())
	layout := instance.Layout{Root: cfg.StateDir}
	if err := os.MkdirAll(layout.LogDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(layout.LogDir(), "agent.log"), []byte(strings.Repeat("x", 64)), 0o600); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	ops := operations(cfg, now)
	want := map[string]string{"snapshot": AreaNoLimit, "workspace": AreaWithinLimit, "cache": AreaNoLimit, "logs": AreaOverLimit, "artifacts": AreaNoLimit}
	if len(ops.Storage) != 5 {
		t.Fatalf("areas %+v", ops.Storage)
	}
	for _, a := range ops.Storage {
		if a.Status != want[a.Area] || a.Bytes == nil {
			t.Errorf("%s: %+v", a.Area, a)
		}
		if (a.Area == "artifacts") != (a.Enforcement == "claim_refusal_database_accounting") {
			t.Errorf("%s enforcement %s", a.Area, a.Enforcement)
		}
		if a.Area == "logs" && (*a.Bytes != 64 || *a.LimitBytes != 10) {
			t.Errorf("logs %d/%d", *a.Bytes, *a.LimitBytes)
		}
	}
	if ops.Backup.Status != "none" || ops.Backup.Latest != nil {
		t.Fatalf("backup %+v", ops.Backup)
	}
	if instance.Supported() == nil {
		if ops.Processes.Status != "inconsistent" || strings.Join(ops.Processes.Issues, ",") != instance.IssueListenWithoutRecord ||
			ops.Processes.Controller != instance.ProcNone || ops.Processes.Agent != instance.ProcNone {
			t.Fatalf("processes %+v", ops.Processes)
		}
	} else if ops.Processes.Status != "unsupported" {
		t.Fatalf("processes %+v", ops.Processes)
	}
	ln.Close()

	// The newest complete set wins; an older one or a foreign directory does not.
	writeManifest(t, filepath.Join(cfg.BackupDir, "old"), now.Add(-10*24*time.Hour))
	writeManifest(t, filepath.Join(cfg.BackupDir, "new"), now.Add(-time.Hour))
	if err := os.MkdirAll(filepath.Join(cfg.BackupDir, "partial"), 0o700); err != nil {
		t.Fatal(err)
	}
	b := backupStatus(cfg.BackupDir, now)
	if b.Status != "recent" || *b.Latest != "new" || *b.AgeSeconds != 3600 {
		t.Fatalf("recent %+v", b)
	}
	if b = backupStatus(cfg.BackupDir, now.Add(8*24*time.Hour)); b.Status != "stale" {
		t.Fatalf("stale %+v", b)
	}
	if b = backupStatus("", now); b.Status != "not_configured" {
		t.Fatalf("not configured %+v", b)
	}
	file := filepath.Join(base, "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if b = backupStatus(file, now); b.Status != "unreadable" {
		t.Fatalf("unreadable %+v", b)
	}

	// A record whose pid now belongs to another process is stale.
	if instance.Supported() == nil {
		if err := layout.Prepare(); err != nil {
			t.Fatal(err)
		}
		if err := layout.WriteRecord(instance.Record{Role: instance.RoleAgent, PID: os.Getpid(), StartTime: 1, Executable: "/x", StartedAt: now}); err != nil {
			t.Fatal(err)
		}
		ops = operations(cfg, now)
		if ops.Processes.Status != "inconsistent" || ops.Processes.Agent != instance.ProcReused || !strings.Contains(strings.Join(ops.Processes.Issues, ","), instance.IssueStaleRecord) {
			t.Fatalf("stale record %+v", ops.Processes)
		}
		if err := layout.RemoveRecord(instance.RoleAgent); err != nil {
			t.Fatal(err)
		}
		// A running start/stop holds the service lock: reported, not probed.
		unlock, err := layout.Lock()
		if err != nil {
			t.Fatal(err)
		}
		ops = operations(cfg, now)
		unlock()
		if ops.Processes.Status != "inconsistent" || strings.Join(ops.Processes.Issues, ",") != IssueOperationInProgress {
			t.Fatalf("busy %+v", ops.Processes)
		}
		// An agent holding its state lock without a record is found.
		if _, err := exec.LookPath("/usr/bin/flock"); err == nil {
			lock := filepath.Join(layout.AgentDir(), "agent.lock")
			if err := os.WriteFile(lock, nil, 0o600); err != nil {
				t.Fatal(err)
			}
			holder := exec.Command("/usr/bin/flock", lock, "/bin/sleep", "60")
			if err := holder.Start(); err != nil {
				t.Fatal(err)
			}
			defer func() { _ = holder.Process.Kill(); _ = holder.Wait() }()
			deadline := time.Now().Add(5 * time.Second)
			for {
				if held, _ := layout.AgentLockHeld(); held {
					break
				}
				if time.Now().After(deadline) {
					t.Fatal("lock never observed held")
				}
				time.Sleep(20 * time.Millisecond)
			}
			ops = operations(cfg, now)
			if ops.Processes.Status != "inconsistent" || strings.Join(ops.Processes.Issues, ",") != instance.IssueAgentWithoutRecord {
				t.Fatalf("unrecorded agent %+v", ops.Processes)
			}
		}
	}

	// Only --config adds the section; text and JSON both carry it.
	runner := &fakeRunner{result: Result{Reason: "executable_missing"}}
	plain := Collect(context.Background(), Options{WorkDir: t.TempDir(), Timeout: time.Second, Detect: detectedTools("ruff")}, runner)
	var out bytes.Buffer
	if err := plain.Write(&out, "json"); err != nil || strings.Contains(out.String(), "operations") {
		t.Fatalf("operations without --config: %v", err)
	}
	menv := instance.ModelEnv{Getenv: func(string) string { return "" }, Home: t.TempDir()}
	full := Collect(context.Background(), Options{WorkDir: t.TempDir(), Timeout: time.Second, Instance: cfg, Detect: detectedTools("ruff"), ModelEnv: &menv}, runner)
	out.Reset()
	if err := full.Write(&out, "json"); err != nil || !strings.Contains(out.String(), `"operations"`) {
		t.Fatalf("operations missing: %v", err)
	}
	out.Reset()
	if err := full.Write(&out, "text"); err != nil || !strings.Contains(out.String(), "storage logs       over_limit") {
		t.Fatalf("text %q %v", out.String(), err)
	}
}

// TC-372: the operations section lists the platform GitHub credential state
// per host and never the token.
func TestOperationsGitHubState(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix paths")
	}
	base := t.TempDir()
	tokenFile := filepath.Join(base, "token")
	cfg, err := instance.Parse([]byte(`{"schema_version":"0.1","state_dir":"`+filepath.Join(base, "state")+`","git_hosts":["github.com"],"github":{"token_file":{"github.com":"`+tokenFile+`"}}}`), nil)
	if err != nil {
		t.Fatal(err)
	}
	ops := operations(cfg, time.Now())
	if len(ops.GitHub) != 1 || ops.GitHub[0].State != instance.GitHubMissing || ops.GitHub[0].Reason != instance.ReasonTokenFileMissing {
		t.Fatalf("%+v", ops.GitHub)
	}
	var out strings.Builder
	if err := ops.write(&out); err != nil || !strings.Contains(out.String(), "github github.com missing (file "+tokenFile+") token_file_missing") {
		t.Fatalf("%v\n%s", err, out.String())
	}
}

// TC-376: the operations section carries the end date of the served
// certificate file, and warns when it is near or past.
func TestOperationsTLSExpiry(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix paths")
	}
	base := t.TempDir()
	certFile := filepath.Join(base, "cert.pem")
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "codeye.example"}, NotBefore: now.Add(-24 * time.Hour), NotAfter: now.Add(5 * 24 * time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(certFile, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := instance.Parse([]byte(`{"schema_version":"0.1","state_dir":"`+filepath.Join(base, "state")+`","listen":"0.0.0.0:7443","tls_cert":"`+certFile+`","tls_key":"`+filepath.Join(base, "key.pem")+`","public_origins":["https://codeye.example:7443"]}`), nil)
	if err != nil {
		t.Fatal(err)
	}
	ops := operations(cfg, now)
	if ops.TLS == nil || ops.TLS.State != instance.CertExpiring || ops.TLS.DaysRemaining == nil || *ops.TLS.DaysRemaining != 4 {
		t.Fatalf("%+v", ops.TLS)
	}
	var out strings.Builder
	if err := ops.write(&out); err != nil || !strings.Contains(out.String(), "tls WARNING: certificate "+certFile+" expires on") {
		t.Fatalf("%v\n%s", err, out.String())
	}
	plain, err := instance.Parse([]byte(`{"schema_version":"0.1","state_dir":"`+filepath.Join(base, "state2")+`"}`), nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := operations(plain, now); got.TLS != nil {
		t.Fatalf("a service without a certificate file has a tls section: %+v", got.TLS)
	}
}

// TC-929, TC-930: doctor --config says whether the provider has a key CODEYE
// can read (OpenCode 2.x's database is named, never read) and shows the
// service's copy of OpenCode: source and copy paths, releases, and a source
// that changed after the copy was taken.
func TestOperationsOpenCodeKeyAndCopy(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell stand-in")
	}
	instance.CopyLauncherScripts = true
	t.Cleanup(func() { instance.CopyLauncherScripts = false })
	base := t.TempDir()
	source := filepath.Join(base, "opencode")
	if err := os.WriteFile(source, []byte("#!/bin/sh\necho 'opencode v2.4.5'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	home := filepath.Join(base, "home")
	store := filepath.Join(home, ".local", "share", "opencode", "opencode.db")
	if err := os.MkdirAll(filepath.Dir(store), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(store, []byte("not read"), 0o600); err != nil {
		t.Fatal(err)
	}
	state := filepath.Join(base, "state")
	cfg, err := instance.Parse([]byte(`{"schema_version":"0.1","state_dir":"`+state+`","agent":{"model":{"name":"anthropic/claude-sonnet-5-5","opencode":"`+source+`"}}}`), nil)
	if err != nil {
		t.Fatal(err)
	}
	menv := instance.ModelEnv{Getenv: func(string) string { return "" }, Home: home}
	detect := func(context.Context) toolfind.Result {
		return toolfind.Result{SchemaVersion: toolfind.SchemaVersion, Tools: []toolfind.Tool{{Name: "opencode", Status: toolfind.Found, Path: source, Version: "2.4.5", Source: toolfind.SourceConfig}}}
	}
	collect := func() (*OpenCodeOperations, string) {
		t.Helper()
		r := Collect(context.Background(), Options{WorkDir: t.TempDir(), Timeout: time.Second, Instance: cfg, Detect: detect, ModelEnv: &menv}, &fakeRunner{result: Result{Reason: "executable_missing"}})
		var out bytes.Buffer
		if err := r.Write(&out, "text"); err != nil {
			t.Fatal(err)
		}
		return r.Operations.OpenCode, out.String()
	}
	oc, text := collect()
	if oc.Credential != (instance.ModelCredentialState{State: "missing", Provider: "anthropic", Reason: instance.ReasonOpenCodeStoreNotRead}) {
		t.Fatalf("%+v", oc.Credential)
	}
	if oc.Copy == nil || oc.Copy.Status != toolfind.OpenCodeCopyNone || oc.Copy.SourceVersion != "2.4.5" || oc.Copy.CopyPath != "" {
		t.Fatalf("%+v", oc.Copy)
	}
	if !strings.Contains(text, "model_key missing provider=anthropic reason=opencode_store_not_read") || !strings.Contains(text, "opencode copy none: source "+source+" (2.4.5)") {
		t.Fatalf("%s", text)
	}
	rec, err := instance.TakeOpenCodeCopy(t.Context(), instance.Layout{Root: state}, source)
	if err != nil {
		t.Fatal(err)
	}
	oc, _ = collect()
	if oc.Copy.Status != toolfind.OpenCodeCopyInUse || oc.Copy.CopyPath != rec.Path || oc.Copy.CopyVersion != "2.4.5" || oc.Copy.CopySHA256 != rec.SHA256 || oc.Copy.SourceChanged {
		t.Fatalf("%+v", oc.Copy)
	}
	if err := os.WriteFile(source, []byte("#!/bin/sh\necho 'opencode v2.5.0'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	oc, text = collect()
	if oc.Copy.Status != toolfind.OpenCodeCopyInUse || !oc.Copy.SourceChanged || !strings.Contains(text, "--refresh-opencode") {
		t.Fatalf("%+v\n%s", oc.Copy, text)
	}
	raw, _ := json.Marshal(oc)
	if strings.Contains(string(raw), "not read") {
		t.Fatalf("the database was read: %s", raw)
	}
}

// TC-1807: doctor names the configuration's settings that no longer do
// anything in one line and in the JSON report, without their values; without
// any there is neither.
func TestDoctorNamesRetiredSettings(t *testing.T) {
	state := filepath.Join(t.TempDir(), "state")
	collect := func(model string) (Report, string) {
		t.Helper()
		quoted, _ := json.Marshal(state)
		cfg, err := instance.Parse([]byte(`{"schema_version":"0.1","state_dir":`+string(quoted)+`,"agent":{"model":`+model+`}}`), nil)
		if err != nil {
			t.Fatal(err)
		}
		menv := instance.ModelEnv{Getenv: func(string) string { return "" }, Home: t.TempDir()}
		detect := func(context.Context) toolfind.Result { return toolfind.Result{SchemaVersion: toolfind.SchemaVersion} }
		r := Collect(context.Background(), Options{WorkDir: t.TempDir(), Timeout: time.Second, Instance: cfg, Detect: detect, ModelEnv: &menv}, &fakeRunner{result: Result{Reason: "executable_missing"}})
		var out bytes.Buffer
		if err := r.Write(&out, "text"); err != nil {
			t.Fatal(err)
		}
		return r, out.String()
	}
	r, text := collect(`{"effort":"low","relay_file":"/srv/relay-value.json","review_parallel":3}`)
	const want = "settings no longer used: agent.model.relay_file, agent.model.review_parallel (they have no effect; remove them from the configuration file)\n"
	if strings.Count(text, "no longer used") != 1 || !strings.Contains(text, want) || strings.Contains(text, "relay-value") {
		t.Fatalf("%s", text)
	}
	if raw, _ := json.Marshal(r.Operations); !strings.Contains(string(raw), `"retired_settings":["agent.model.relay_file","agent.model.review_parallel"]`) {
		t.Fatalf("%s", raw)
	}
	r, text = collect(`{"effort":"low"}`)
	if raw, _ := json.Marshal(r.Operations); strings.Contains(string(raw), "retired_settings") || strings.Contains(text, "no longer used") {
		t.Fatalf("%s\n%s", raw, text)
	}
}

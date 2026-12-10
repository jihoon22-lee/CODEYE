package main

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
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/agent/procid"
	"github.com/jihoon22-lee/CODEYE/internal/hostaddr"
	"github.com/jihoon22-lee/CODEYE/internal/instance"
)

// The controller of a service other machines reach gets only the
// configured public origins: on 0.0.0.0 it answers on this machine's own
// addresses by itself, so no single computed address is pinned.
func TestControllerListenArgs(t *testing.T) {
	wild := &instance.Config{Listen: "0.0.0.0:7331", PlainHTTP: true}
	if got := controllerListenArgs(wild); !slices.Equal(got, []string{"--plain-http", "--local-listen", "127.0.0.1:7332"}) {
		t.Fatalf("%v", got)
	}
	wild.PublicOrigins = []string{"http://codeye.lan:7331", "http://codeye.vpn:7331"}
	if got := controllerListenArgs(wild); !slices.Equal(got, []string{"--plain-http", "--public-origin", "http://codeye.lan:7331", "--public-origin", "http://codeye.vpn:7331", "--local-listen", "127.0.0.1:7332"}) {
		t.Fatalf("%v", got)
	}
	if got := controllerListenArgs(&instance.Config{Listen: "127.0.0.1:7331"}); len(got) != 0 {
		t.Fatalf("loopback %v", got)
	}
}

// TC-370: the web folder hint tells a release user to keep the web folder
// next to the binary and a source checkout to build it.
func TestWebMissingHint(t *testing.T) {
	old := instanceExecutable
	t.Cleanup(func() { instanceExecutable = old })
	release := t.TempDir()
	instanceExecutable = func() (string, error) { return filepath.Join(release, "codeye"), nil }
	if got := webMissingHint(); strings.Contains(got, "npm") || !strings.Contains(got, "next to the codeye binary") {
		t.Fatalf("release hint: %s", got)
	}
	source := t.TempDir()
	if err := os.MkdirAll(filepath.Join(source, "web"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(source, "web", "package.json"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	instanceExecutable = func() (string, error) { return filepath.Join(source, "bin", "codeye"), nil }
	if got := webMissingHint(); !strings.Contains(got, "npm ci") {
		t.Fatalf("source hint: %s", got)
	}
}

// The start-time model check must end well before the unit's start timeout.
func TestStartProbeTimeoutBelowUnitStartTimeout(t *testing.T) {
	if startProbeTimeout*3 > time.Duration(unitStartTimeoutSeconds)*time.Second {
		t.Fatalf("probe bound %s too close to the unit start timeout %ds", startProbeTimeout, unitStartTimeoutSeconds)
	}
}

func TestPrintAddressesGroups(t *testing.T) {
	var b strings.Builder
	printAddresses(&b, []hostaddr.Address{{Origin: "http://127.0.0.1:7331", Kind: hostaddr.KindThisMachine}, {Origin: "http://main:7331", Kind: hostaddr.KindName},
		{Origin: "http://172.24.157.79:7331", Kind: hostaddr.KindLAN}, {Origin: "http://100.108.34.23:7331", Kind: hostaddr.KindVPN}, {Origin: "http://localhost:7331", Kind: hostaddr.KindThisMachine}})
	want := "The service answers on:\n  LAN           http://172.24.157.79:7331\n  VPN           http://100.108.34.23:7331\n  name          http://main:7331\n  this machine  http://127.0.0.1:7331  http://localhost:7331\n"
	if b.String() != want {
		t.Fatalf("%q", b.String())
	}
}

// TC-373: a running process is replaced when it was started from another
// codeye binary or build, as when its argv no longer matches.
func TestRestartReason(t *testing.T) {
	args := []string{"serve", "--listen", "127.0.0.1:7331"}
	rec := &instance.Record{Executable: "/opt/codeye/codeye", Version: "1.4.0+abc", Args: args}
	const build = "1.4.0+abc"
	for _, c := range []struct {
		name, build string
		rec         *instance.Record
		args        []string
		exe         string
		want        string
	}{
		{"unchanged", build, rec, args, "/opt/codeye/codeye", ""},
		{"no record", build, nil, args, "/opt/codeye/codeye", ""},
		{"other build at the same path", "1.5.0+def", rec, args, "/opt/codeye/codeye", "the codeye binary changed (running 1.4.0+abc from /opt/codeye/codeye, now 1.5.0+def from /opt/codeye/codeye)"},
		{"other path", build, rec, args, "/opt/codeye-new/codeye", "the codeye binary changed"},
		{"older record", build, &instance.Record{Executable: "/opt/codeye/codeye", Args: args}, args, "/opt/codeye/codeye", "running an older build from"},
		{"other argv", build, rec, []string{"serve"}, "/opt/codeye/codeye", "its configuration changed"},
		{"record without argv", build, &instance.Record{Executable: "/opt/codeye/codeye", Version: build}, args, "/opt/codeye/codeye", ""},
	} {
		got := restartReason(c.rec, c.args, c.exe, c.build)
		if (c.want == "") != (got == "") || !strings.Contains(got, c.want) {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

// TC-373: status shows the build and binary of this command and of each
// running process, and flags a process started from another binary.
func TestStatusShowsBinaryOfProcesses(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("process records need Linux")
	}
	base := t.TempDir()
	state := filepath.Join(base, "state")
	cfg := filepath.Join(base, "config.json")
	if err := os.WriteFile(cfg, []byte(`{"schema_version":"0.1","state_dir":"`+state+`","listen":"127.0.0.1:1"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CODEYE_DATABASE_URL", "")
	layout := instance.Layout{Root: state}
	if err := layout.Prepare(); err != nil {
		t.Fatal(err)
	}
	id, err := procid.Read(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	// This test process stands in for a running controller of an older build.
	rec := instance.Record{Role: instance.RoleController, PID: os.Getpid(), StartTime: id.StartTime, Executable: "/old/codeye", Version: "0.9.0", StartedAt: time.Now().UTC()}
	if err := layout.WriteRecord(rec); err != nil {
		t.Fatal(err)
	}
	var out, errb bytes.Buffer
	run(context.Background(), []string{"status", "--config", cfg, "--format", "json"}, &out, &errb)
	var rep struct {
		Binary    struct{ Version, Executable string }
		Processes []struct {
			Role          string
			Version       string
			Executable    string
			BinaryChanged bool `json:"binary_changed"`
		}
	}
	if err := json.Unmarshal(out.Bytes(), &rep); err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	if rep.Binary.Version == "" || rep.Binary.Executable == "" {
		t.Fatalf("binary: %+v", rep.Binary)
	}
	found := false
	for _, p := range rep.Processes {
		if p.Role == instance.RoleController {
			found = true
			if p.Version != "0.9.0" || p.Executable != "/old/codeye" || !p.BinaryChanged {
				t.Fatalf("controller: %+v", p)
			}
		} else if p.BinaryChanged {
			t.Fatalf("a process that is not running is flagged: %+v", p)
		}
	}
	if !found {
		t.Fatalf("no controller in %s", out.String())
	}
	out.Reset()
	run(context.Background(), []string{"status", "--config", cfg}, &out, &errb)
	if !strings.Contains(out.String(), "version=0.9.0 binary=/old/codeye (differs from this codeye; codeye up restarts it)") || !strings.Contains(out.String(), "binary "+rep.Binary.Version+" ") {
		t.Fatalf("text:\n%s", out.String())
	}
}

// TC-373: the executable of an installed unit is read back through the
// quoting the unit text applies, so service install can warn about a unit
// that ran another binary.
func TestUnitExecutable(t *testing.T) {
	for _, exe := range []string{"/opt/codeye/codeye", `/opt/co deye/100%/c"odeye$x`} {
		unit := serviceUnit(exe, "/home/a/.config/codeye/config.json", "/usr/bin", time.Minute)
		if got := unitExecutable(unit); got != exe {
			t.Errorf("%q read back as %q", exe, got)
		}
	}
	if unitExecutable("[Service]\nType=oneshot\n") != "" {
		t.Error("a unit without ExecStart has an executable")
	}
}

// TC-376, TC-1125: status shows the end date of the certificate file the
// service is configured with, with a warning and an issue inside the last 30
// days (the issue does not make the state degraded by itself).
func TestStatusShowsCertificateExpiry(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Linux paths")
	}
	base := t.TempDir()
	certFile := filepath.Join(base, "cert.pem")
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "codeye.example"}, NotBefore: time.Now().Add(-24 * time.Hour), NotAfter: time.Now().Add(9*24*time.Hour + time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(certFile, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := filepath.Join(base, "config.json")
	raw := `{"schema_version":"0.1","state_dir":"` + filepath.Join(base, "state") + `","listen":"0.0.0.0:7443","tls_cert":"` + certFile + `","tls_key":"` + filepath.Join(base, "key.pem") + `","public_origins":["https://codeye.example:7443"]}`
	if err := os.WriteFile(cfg, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CODEYE_DATABASE_URL", "")
	var out, errb bytes.Buffer
	run(context.Background(), []string{"status", "--config", cfg, "--format", "json"}, &out, &errb)
	var rep struct {
		TLS struct {
			Path, State   string
			NotAfter      string `json:"not_after"`
			DaysRemaining int    `json:"days_remaining"`
		}
		Issues []string
	}
	if err := json.Unmarshal(out.Bytes(), &rep); err != nil || rep.TLS.Path != certFile || rep.TLS.State != "expiring" || rep.TLS.DaysRemaining != 9 || rep.TLS.NotAfter == "" {
		t.Fatalf("%v %+v\n%s", err, rep.TLS, out.String())
	}
	if !slices.Contains(rep.Issues, "tls_certificate_expiring") {
		t.Fatalf("no certificate issue: %v", rep.Issues)
	}
	out.Reset()
	run(context.Background(), []string{"status", "--config", cfg}, &out, &errb)
	if !strings.Contains(out.String(), "tls WARNING: certificate "+certFile+" expires on") || !strings.Contains(out.String(), "(9 days left)") {
		t.Fatalf("text:\n%s", out.String())
	}
}

// TC-373: the build identity covers the executable's content: a rebuild of
// the same version and commit differs, the same file (or a copy of it) does
// not, so `up` restarts a stale process once and never restarts a current one.
func TestBuildIDCoversTheExecutable(t *testing.T) {
	old := instanceExecutable
	t.Cleanup(func() { instanceExecutable = old })
	dir := t.TempDir()
	write := func(name, content string) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(content), 0o755); err != nil {
			t.Fatal(err)
		}
		return path
	}
	idOf := func(path string) string {
		instanceExecutable = func() (string, error) { return path, nil }
		return buildID()
	}
	a, copyOfA, b := write("a", "build one"), write("copy", "build one"), write("b", "build two")
	first := idOf(a)
	if first != idOf(a) || first != idOf(copyOfA) {
		t.Fatalf("the same content gives different identities: %s %s", first, idOf(copyOfA))
	}
	if second := idOf(b); second == first || !strings.Contains(second, "#") {
		t.Fatalf("a rebuild of the same version is not told apart: %s %s", first, second)
	}
	// A process started from the same file is current, one from a rebuilt
	// file at the same path is replaced.
	rec := &instance.Record{Executable: a, Version: first, Args: []string{"x"}}
	if why := restartReason(rec, []string{"x"}, a, idOf(a)); why != "" {
		t.Fatalf("a current process is restarted: %s", why)
	}
	if err := os.WriteFile(a, []byte("build three"), 0o755); err != nil {
		t.Fatal(err)
	}
	executableDigests.Delete(a)
	if why := restartReason(rec, []string{"x"}, a, idOf(a)); !strings.Contains(why, "the codeye binary changed") {
		t.Fatalf("a rebuilt binary at the same path is not detected: %q", why)
	}
}

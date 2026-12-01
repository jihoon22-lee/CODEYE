package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestCLIRejectsUnsupportedAndSensitiveOptions(t *testing.T) {
	for _, args := range [][]string{{"start", "--config=secret"}, {"stop", "--config", "/secret/none.json"}, {"status", "--config=postgres://u:secret@h/db"}, {"start", "--config", "postgres://u:secret@h/db"},
		{"backup", "--config=secret"}, {"restore", "--config=secret"}, {"restore", "--config", "postgres://u:secret@h/db"}, {"run", "list", "--config", "postgres://u:secret@h/db"}, {"user", "list", "--config=secret"},
		{"service", "print", "--config", "postgres://u:secret@h/db"}, {"model", "probe", "--config", "postgres://u:secret@h/db"},
		{"status", "--format=secret"}, {"start", "secret"}, {"secret"}, {"doctor", "--url=secret"}, {"doctor", "--format=secret"}, {"doctor", "--timeout=0"}, {"doctor", "extra"}, {"doctor", "--config", "/secret/none.json"}, {"doctor", "--config", "postgres://u:secret@h/db"}} {
		var out, stderr bytes.Buffer
		// The service command writes a systemd unit: off Linux it says so and
		// exits 1 before it looks at --config; everywhere else a rejected
		// option is a usage error (2). Either way it must not succeed.
		want := 2
		if args[0] == "service" && runtime.GOOS != "linux" {
			want = 1
		}
		if code := run(context.Background(), args, &out, &stderr); code != want {
			t.Fatalf("%v exited %d, want %d", args, code, want)
		}
		if strings.Contains(out.String()+stderr.String(), "secret") {
			t.Fatal("leaked rejected input")
		}
	}
}

// TC-377: a configuration file that cannot be read or is not valid is named
// in the error, with the line of a syntax error, when the --config value is a
// plain path of an existing file (or the default path). Any other value, such
// as a connection URL with a password, is not repeated.
func TestConfigErrorsNameTheFile(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "none.json")
	for _, args := range [][]string{{"start", "--config", missing}, {"stop", "--config", missing}, {"backup", "--config", missing}, {"restore", "--config", missing}, {"doctor", "--config", missing}} {
		var out, stderr bytes.Buffer
		if run(context.Background(), args, &out, &stderr) == 0 || strings.Contains(stderr.String(), missing) || !strings.Contains(stderr.String(), "not shown") {
			t.Errorf("%v: %q", args, stderr.String())
		}
	}
	broken := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(broken, []byte("{\n  \"schema_version\": \"0.1\",\n  \"listen\": \"127.0.0.1:7331\"\n  \"state_dir\": \"/x\"\n}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var out, stderr bytes.Buffer
	if code := run(context.Background(), []string{"status", "--config", broken}, &out, &stderr); code != 2 || !strings.Contains(stderr.String(), broken) || !strings.Contains(stderr.String(), "JSON syntax error at line 4") {
		t.Errorf("syntax error: %d %q", code, stderr.String())
	}
}

func TestHelp(t *testing.T) {
	var b bytes.Buffer
	if run(context.Background(), nil, &b, &b) != 0 || !strings.Contains(b.String(), "codeye start [--config PATH]") || strings.Contains(b.String(), "not implemented") {
		t.Fatal(b.String())
	}
}

func TestMigrateRequiresExplicitSafeConfiguration(t *testing.T) {
	t.Setenv("CODEYE_DATABASE_URL", "secret-invalid-url")
	var out, stderr bytes.Buffer
	if run(context.Background(), []string{"migrate"}, &out, &stderr) != 1 {
		t.Fatal("missing migration failure")
	}
	if strings.Contains(stderr.String(), "secret") {
		t.Fatal("credential leaked")
	}
	stderr.Reset()
	if run(context.Background(), []string{"migrate", "--dsn=secret"}, &out, &stderr) != 2 {
		t.Fatal("unexpected arguments accepted")
	}
	if strings.Contains(stderr.String(), "secret") {
		t.Fatal("credential leaked")
	}
}

// TC-377: doctor uses the default configuration when there is one, and its
// disk probe writes into a directory of its own that is removed again:
// nothing is left in the current directory or the state directory.
func TestDoctorDefaultsConfigAndCleansItsWorkDirectory(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Linux paths")
	}
	base := t.TempDir()
	xdg := filepath.Join(base, "xdg")
	t.Setenv("XDG_CONFIG_HOME", xdg)
	t.Setenv("CODEYE_DATABASE_URL", "")
	cwd := filepath.Join(base, "cwd")
	if err := os.MkdirAll(cwd, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Chdir(cwd)
	entries := func(dir string) []string {
		list, _ := os.ReadDir(dir)
		var names []string
		for _, e := range list {
			names = append(names, e.Name())
		}
		return names
	}

	// Without any configuration the machine is still checked.
	var out, stderr bytes.Buffer
	run(context.Background(), []string{"doctor", "--format", "json"}, &out, &stderr)
	var rep struct {
		Operations *json.RawMessage
		Checks     []struct{ ID, Status string }
	}
	if err := json.Unmarshal(out.Bytes(), &rep); err != nil || rep.Operations != nil || len(rep.Checks) == 0 {
		t.Fatalf("no configuration: %v\n%s%s", err, out.String(), stderr.String())
	}
	if len(entries(cwd)) != 0 {
		t.Fatalf("doctor left files in the current directory: %v", entries(cwd))
	}

	// With the default configuration the operations section is added and the
	// probe directory inside the state directory is gone afterwards.
	state := filepath.Join(base, "state")
	if err := os.MkdirAll(state, 0o700); err != nil {
		t.Fatal(err)
	}
	cfgDir := filepath.Join(xdg, "codeye")
	if err := os.MkdirAll(cfgDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cfgDir, "config.json"), []byte(`{"schema_version":"0.1","state_dir":"`+state+`","listen":"127.0.0.1:1"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	run(context.Background(), []string{"doctor", "--format", "json"}, &out, &stderr)
	rep.Operations = nil
	if err := json.Unmarshal(out.Bytes(), &rep); err != nil || rep.Operations == nil {
		t.Fatalf("default configuration: %v\n%s%s", err, out.String(), stderr.String())
	}
	for _, c := range rep.Checks {
		if c.ID == "work_disk" && c.Status != "available" {
			t.Fatalf("work_disk %+v", c)
		}
	}
	for _, name := range entries(state) {
		if strings.HasPrefix(name, ".codeye-doctor-") {
			t.Fatalf("doctor left its probe directory in the state directory: %v", entries(state))
		}
	}
	if len(entries(cwd)) != 0 {
		t.Fatalf("doctor left files in the current directory: %v", entries(cwd))
	}

	// A database URL in the environment names the database to check: the
	// default configuration (the installation's own database) is not read.
	t.Setenv("CODEYE_DATABASE_URL", "postgres://u:p@127.0.0.1:1/none?sslmode=disable")
	out.Reset()
	run(context.Background(), []string{"doctor", "--format", "json", "--timeout", "1s"}, &out, &stderr)
	rep.Operations = nil
	if err := json.Unmarshal(out.Bytes(), &rep); err != nil || rep.Operations != nil {
		t.Fatalf("a database URL and the default configuration: %v\n%s", err, out.String())
	}
	t.Setenv("CODEYE_DATABASE_URL", "")

	// A default configuration that is broken is an error naming the file.
	if err := os.WriteFile(filepath.Join(cfgDir, "config.json"), []byte("{\n\"schema_version\": \"0.1\",,\n}"), 0o600); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	stderr.Reset()
	if code := run(context.Background(), []string{"doctor"}, &out, &stderr); code != 2 || !strings.Contains(stderr.String(), filepath.Join(cfgDir, "config.json")) || !strings.Contains(stderr.String(), "line 2") {
		t.Fatalf("broken default configuration: %d %q", code, stderr.String())
	}
}

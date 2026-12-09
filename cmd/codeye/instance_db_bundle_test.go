package main

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/instance"
)

// TC-1041: a managed installation with an existing cluster uses the
// PostgreSQL shipped beside the executable when its major version matches and
// reports `bundled` as the source; external mode never looks at the bundle.
func TestInstanceDatabaseBundledSource(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell-script fakes")
	}
	release := t.TempDir()
	bin := filepath.Join(release, "postgres", "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"initdb", "pg_ctl", "postgres", "pg_dump", "pg_restore"} {
		body := "#!/bin/sh\nexit 0\n"
		if p == "pg_ctl" {
			// version, and a stopped server for `status`.
			body = "#!/bin/sh\ncase \"$1\" in --version) echo 'pg_ctl (PostgreSQL) 17.12';; status) exit 3;; esac\n"
		}
		if err := os.WriteFile(filepath.Join(bin, p), []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	old := instanceExecutable
	t.Cleanup(func() { instanceExecutable = old })
	instanceExecutable = func() (string, error) { return filepath.Join(release, "codeye"), nil }
	t.Setenv("PATH", t.TempDir())
	t.Setenv("CODEYE_POSTGRES_BIN_DIR", "")

	layout := instance.Layout{Root: filepath.Join(t.TempDir(), "state")}
	if err := os.MkdirAll(layout.PostgresData(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(layout.PostgresData(), "PG_VERSION"), []byte("17\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := &instance.Config{Database: instance.Database{Mode: instance.DatabaseManaged}}
	db, err := instanceDatabase(context.Background(), cfg, layout, dbOptions{notices: io.Discard})
	if err != nil {
		t.Fatal(err)
	}
	if db.cluster.Bin.Source != "bundled" || db.binDir != bin || db.cluster.Bin.Major != 17 {
		t.Fatalf("managed: %+v", db.cluster.Bin)
	}

	ext := &instance.Config{Database: instance.Database{Mode: instance.DatabaseExternal}}
	edb, err := instanceDatabase(context.Background(), ext, layout, dbOptions{notices: io.Discard})
	if err != nil {
		t.Fatal(err)
	}
	if edb.binDir != "" || edb.cluster.Bin.Dir != "" {
		t.Fatalf("external mode used a program directory: %+v", edb)
	}
}

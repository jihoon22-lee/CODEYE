package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"runtime"
	"runtime/debug"
	"sync"

	"github.com/jihoon22-lee/CODEYE/migrations"
)

// Build identity, set by the offline pack build (scripts/offline_pack.py)
// with -ldflags -X; a plain `go build` leaves the defaults and the commit
// comes from the module's VCS stamp when there is one.
var (
	buildVersion = "dev"
	buildCommit  = ""
	buildTime    = ""
)

// versionInfo is `codeye version --json` (docs/OPERATIONS.md#배포팩-내용).
type versionInfo struct {
	Version   string `json:"version"`
	Commit    string `json:"commit,omitempty"`
	BuildTime string `json:"build_time,omitempty"`
	GoVersion string `json:"go_version"`
	OS        string `json:"os"`
	Arch      string `json:"arch"`
	// Migrations is the newest schema migration embedded in this binary.
	Migrations int `json:"migrations"`
}

func currentVersion() versionInfo {
	latest, _ := migrations.LatestVersion()
	v := versionInfo{Version: buildVersion, Commit: buildCommit, BuildTime: buildTime, GoVersion: runtime.Version(), OS: runtime.GOOS, Arch: runtime.GOARCH, Migrations: latest}
	if v.Commit == "" {
		if info, ok := debug.ReadBuildInfo(); ok {
			for _, s := range info.Settings {
				if s.Key == "vcs.revision" {
					v.Commit = s.Value
				}
			}
		}
	}
	return v
}

// buildID names this binary's build in a process record: the release version,
// the commit it was built from ("-dirty" when the working tree had changes)
// and a digest of the executable itself. The digest tells apart two builds of
// the same version and commit (a rebuild with uncommitted changes, or without
// version stamping) that would otherwise look current; the same file always
// gives the same digest, so a second `codeye up` never restarts a process the
// first one started. Hashing the executable (about 45 MB) takes tens of
// milliseconds.
func buildID() string {
	v := currentVersion()
	id := v.Version
	if v.Commit != "" {
		commit := v.Commit
		if len(commit) > 12 {
			commit = commit[:12]
		}
		id += "+" + commit
	}
	if vcsModified() {
		id += "-dirty"
	}
	if d := executableDigest(); d != "" {
		id += "#" + d
	}
	return id
}

// vcsModified reports a binary built from a working tree with changes.
func vcsModified() bool {
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, s := range info.Settings {
			if s.Key == "vcs.modified" {
				return s.Value == "true"
			}
		}
	}
	return false
}

var executableDigests sync.Map // path -> digest

// executableDigest is the first 12 hex digits of the SHA-256 of the running
// executable ("" when it cannot be read). It is computed once per path.
func executableDigest() string {
	exe, err := instanceExecutable()
	if err != nil {
		return ""
	}
	if d, ok := executableDigests.Load(exe); ok {
		return d.(string)
	}
	digest := ""
	if f, err := os.Open(exe); err == nil {
		h := sha256.New()
		if _, err := io.Copy(h, f); err == nil {
			digest = hex.EncodeToString(h.Sum(nil))[:12]
		}
		f.Close()
	}
	executableDigests.Store(exe, digest)
	return digest
}

// versionCommand is `codeye version [--json]`.
func versionCommand(args []string, out, stderr io.Writer) int {
	asJSON := len(args) == 1 && args[0] == "--json"
	if len(args) > 1 || (len(args) == 1 && !asJSON) {
		fmt.Fprintln(stderr, "usage: codeye version [--json]")
		return 2
	}
	v := currentVersion()
	if asJSON {
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		if enc.Encode(v) != nil {
			return 1
		}
		return 0
	}
	commit := v.Commit
	if commit == "" {
		commit = "unknown"
	}
	fmt.Fprintf(out, "codeye %s (commit %s", v.Version, commit)
	if v.BuildTime != "" {
		fmt.Fprintf(out, ", built %s", v.BuildTime)
	}
	fmt.Fprintf(out, ", %s %s/%s, schema migration %d)\n", v.GoVersion, v.OS, v.Arch, v.Migrations)
	return 0
}

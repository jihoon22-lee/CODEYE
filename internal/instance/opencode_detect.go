package instance

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/worker/opencode"
)

// The support of a found OpenCode executable.
const (
	// OpenCodeSupportTested: the release is one of opencode.TestedVersions.
	OpenCodeSupportTested = "tested"
	// OpenCodeSupportUntested: a release CODEYE can talk to but was not
	// exercised with; its calls carry the opencode_version_untested limitation.
	OpenCodeSupportUntested = "untested"
	// OpenCodeSupportUnknown: the executable did not answer --version with a
	// release in time.
	OpenCodeSupportUnknown = "unknown"
)

// Bounds of the detection: a fixed number of candidates and one deadline for
// all version readings together.
const maxOpenCodeCandidates = 8

// openCodeDetectDeadline is a variable for tests only.
var openCodeDetectDeadline = 10 * time.Second

// FoundOpenCode is an OpenCode executable found for the service account.
type FoundOpenCode struct {
	// Path is absolute.
	Path string
	// Version is the release --version answered, "" when it did not.
	Version string
	// Support is an OpenCodeSupport* value.
	Support string
}

// maxOpenCodePathEntries bounds the directories examined: the installer's
// location and the first PATH entries. Entries beyond it are not looked at.
const maxOpenCodePathEntries = 64

// statFile and evalLinks are the file system calls of the listing (tests
// replace them to stand in for a directory that never answers).
var (
	statFile  = os.Stat
	evalLinks = filepath.EvalSymlinks
)

// OpenCodeCandidates are the OpenCode executables the service account can
// run: the official installer's location under its home, then each directory
// of its PATH, in that order, at most maxOpenCodePathEntries directories in
// all. Each is a regular executable file; symlinks to the same file count
// once. No directory is searched recursively and a relative PATH entry (which
// would depend on the working directory) is skipped.
//
// The listing ends with ctx: when a file system call does not return in time
// the call returns no candidates and the goroutine that is still waiting for
// the call only drops its own result afterwards (it shares no state).
func (e ModelEnv) OpenCodeCandidates(ctx context.Context) []string {
	done := make(chan []string, 1)
	go func() {
		defer func() {
			if recover() != nil {
				done <- nil
			}
		}()
		done <- e.listOpenCodeCandidates()
	}()
	select {
	case found := <-done:
		return found
	case <-ctx.Done():
		return nil
	}
}

func (e ModelEnv) listOpenCodeCandidates() []string {
	var dirs []string
	if e.Home != "" {
		dirs = append(dirs, filepath.Join(e.Home, ".opencode", "bin"))
	}
	dirs = append(dirs, filepath.SplitList(e.get("PATH"))...)
	if len(dirs) > maxOpenCodePathEntries {
		dirs = dirs[:maxOpenCodePathEntries]
	}
	name := exeName("opencode")
	var found []string
	seen := map[string]bool{}
	for _, dir := range dirs {
		if !filepath.IsAbs(dir) {
			continue
		}
		path := filepath.Join(dir, name)
		st, err := statFile(path)
		if err != nil || !st.Mode().IsRegular() || runtime.GOOS != "windows" && st.Mode().Perm()&0o111 == 0 {
			continue
		}
		real, err := evalLinks(path)
		if err != nil {
			real = path
		}
		if seen[real] {
			continue
		}
		seen[real] = true
		found = append(found, path)
		if len(found) == maxOpenCodeCandidates {
			break
		}
	}
	return found
}

// FindOpenCode lists the candidates of env and reads their releases, the
// listing and the readings together under one deadline.
func FindOpenCode(ctx context.Context, env ModelEnv) []FoundOpenCode {
	ctx, cancel := context.WithTimeout(ctx, openCodeDetectDeadline)
	defer cancel()
	return DetectOpenCode(ctx, env.OpenCodeCandidates(ctx))
}

// DetectOpenCode reads the release of each candidate with the version probe
// the OpenCode copy uses: a fresh temporary home, XDG directories and working
// directory, the updater off, a bounded wait and the process group ended
// afterwards. The service account's OpenCode home, configuration and login are
// neither read nor written. The readings run side by side under one deadline;
// a candidate that does not answer in time, or whose reading panics, is
// Unknown.
func DetectOpenCode(ctx context.Context, paths []string) []FoundOpenCode {
	ctx, cancel := context.WithTimeout(ctx, openCodeDetectDeadline)
	defer cancel()
	found := make([]FoundOpenCode, len(paths))
	var wg sync.WaitGroup
	for i, path := range paths {
		found[i] = FoundOpenCode{Path: path, Support: OpenCodeSupportUnknown}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() {
				if recover() != nil {
					found[i] = FoundOpenCode{Path: path, Support: OpenCodeSupportUnknown}
				}
			}()
			version, err := probeOpenCodeVersion(ctx, path)
			if err != nil {
				return
			}
			found[i].Version = version
			found[i].Support = OpenCodeSupportUntested
			if opencode.VersionTested(version) {
				found[i].Support = OpenCodeSupportTested
			}
		}()
	}
	wg.Wait()
	return found
}

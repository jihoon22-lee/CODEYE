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

// OpenCodeCandidates are the OpenCode executables the service account can
// run: the official installer's location under its home, then each directory
// of its PATH, in that order. Each is a regular executable file; symlinks to
// the same file count once. No directory is searched recursively and a
// relative PATH entry (which would depend on the working directory) is
// skipped.
func (e ModelEnv) OpenCodeCandidates() []string {
	var dirs []string
	if e.Home != "" {
		dirs = append(dirs, filepath.Join(e.Home, ".opencode", "bin"))
	}
	dirs = append(dirs, filepath.SplitList(e.get("PATH"))...)
	name := exeName("opencode")
	var found []string
	seen := map[string]bool{}
	for _, dir := range dirs {
		if !filepath.IsAbs(dir) {
			continue
		}
		path := filepath.Join(dir, name)
		st, err := os.Stat(path)
		if err != nil || !st.Mode().IsRegular() || runtime.GOOS != "windows" && st.Mode().Perm()&0o111 == 0 {
			continue
		}
		real, err := filepath.EvalSymlinks(path)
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

// DetectOpenCode reads the release of each candidate with the version probe
// the OpenCode copy uses: a fresh home and XDG directories, the updater off,
// the executable's own working directory, a bounded wait and the process group
// ended afterwards. The service account's OpenCode home, configuration and
// login are neither read nor written. The readings run side by side under one
// deadline; a candidate that does not answer in time is Unknown.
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

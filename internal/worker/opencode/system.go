package opencode

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
)

// ReasonSystemConfigPresent: the machine holds a system-wide OpenCode
// configuration that OpenCode applies after CODEYE's managed profile and
// that no CODEYE setting can turn off for the release the call would use,
// so the profile's tool block is not guaranteed. The call is not made
// (docs/REVIEW.md#opencode-2x).
const ReasonSystemConfigPresent = "opencode_system_config_present"

// macManagedPreferences is the preference domain both releases name for
// configuration a device-management profile installs on macOS.
const macManagedPreferences = "ai.opencode.managed"

// SystemConfigDir is the system configuration directory OpenCode reads on
// goos: the same in 1.19.6 and 2.4.5 (read from both executables).
// programData is %ProgramData% on Windows ("" means C:\ProgramData).
func SystemConfigDir(goos, programData string) string {
	switch goos {
	case "darwin":
		return "/Library/Application Support/opencode"
	case "windows":
		if programData == "" {
			programData = `C:\ProgramData`
		}
		return filepath.Join(programData, "opencode")
	}
	return "/etc/opencode"
}

// SystemConfigDirs are the system directories a call on goos may read. On
// Windows OpenCode takes %ProgramData% from its own environment, which the
// call's managed environment does not carry: 2.4.5 then falls back to
// C:\ProgramData. Both that and the worker's %ProgramData% are checked.
func SystemConfigDirs(goos, programData string) []string {
	dirs := []string{SystemConfigDir(goos, programData)}
	if goos == "windows" {
		if fallback := SystemConfigDir(goos, ""); fallback != dirs[0] {
			dirs = append(dirs, fallback)
		}
	}
	return dirs
}

// SystemConfigPlaces are the places checked on this machine; tests (also of
// other packages) replace them.
var SystemConfigPlaces = func() (dirs []string, preferences []string) {
	dirs = SystemConfigDirs(runtime.GOOS, os.Getenv("ProgramData"))
	if runtime.GOOS == "darwin" {
		// Where macOS installs managed preferences of a domain, for the
		// machine and for this account. Neither release's macOS build was
		// inspected; the domain name is from the Linux builds.
		name := macManagedPreferences + ".plist"
		preferences = []string{filepath.Join("/Library/Managed Preferences", name)}
		if u := os.Getenv("USER"); u != "" {
			preferences = append(preferences, filepath.Join("/Library/Managed Preferences", u, name))
		}
	}
	return dirs, preferences
}

// SystemConfig reports the system-wide OpenCode configuration that would
// apply to a call through a release of the given major number: the place
// found and true when the call must not be made. It reads names only, never
// file contents.
//
// 1.x reads the system directory only where CODEYE's managed environment
// cannot redirect it (executor.ManagedConfigDirEnv covers the directory on
// every call); managed preferences on macOS are not redirected. 2.x has no
// such variable: a directory holding anything (a configuration file, a
// plugin, an agent, a command) is a configuration CODEYE cannot rule out.
// A directory that exists but cannot be listed counts as holding something.
func SystemConfig(major int) (string, bool) {
	dirs, preferences := SystemConfigPlaces()
	for _, p := range preferences {
		if _, err := os.Lstat(p); err == nil {
			return p, true
		}
	}
	if major < serverGeneration {
		return "", false
	}
	for _, dir := range dirs {
		if holdsConfig(dir) {
			return dir, true
		}
	}
	return "", false
}

// holdsConfig: dir exists and is not an empty directory it can list.
func holdsConfig(dir string) bool {
	info, err := os.Stat(dir)
	if err != nil {
		return false
	}
	if !info.IsDir() {
		return true
	}
	f, err := os.Open(dir)
	if err != nil {
		return true
	}
	defer f.Close()
	names, err := f.Readdirnames(1)
	return len(names) > 0 || (err != nil && !errors.Is(err, io.EOF))
}

// SystemConfigFor is SystemConfig for a release string ParseVersion
// returned ("" or not a release: nothing found).
func SystemConfigFor(release string) (string, bool) {
	if release == "" {
		return "", false
	}
	return SystemConfig(releaseMajor(release))
}

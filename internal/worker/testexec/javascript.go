package testexec

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// npm run and its children (e.g. a Playwright webServer) look up package
// managers by name. The node supplies JS entry files, sometimes non-executable
// and named pnpm.mjs or npm-cli.js. Keep their paths out of shell source.
// Set manager-specific options only in that child. npm itself warns about
// pnpm's npm_config keys. Keep the operator's version, and let pnpm warn
// about a stale tree without reinstalling before each script in a fresh HOME.
const packageLauncher = `#!/bin/sh
case "${0##*/}" in
  pnpm)
    export pnpm_config_offline=true pnpm_config_verify_deps_before_run=warn
    export pnpm_config_pm_on_fail=ignore pnpm_config_manage_package_manager_versions=false
    export npm_config_manage_package_manager_versions=false npm_config_package_manager_strict=false
    ;;
  yarn)
    export YARN_IGNORE_PATH=1 YARN_OFFLINE=1 YARN_ENABLE_NETWORK=0
    ;;
esac
exec "${0%/*}/node" "$0.entry" "$@"
`

func (h *Handler) packageCommands(scratch string, env map[string]string) error {
	if runtime.GOOS != "linux" {
		return nil
	}
	bin := filepath.Join(scratch, "package-commands")
	if strings.ContainsRune(bin, os.PathListSeparator) {
		return os.ErrInvalid
	}
	if err := os.Mkdir(bin, 0700); err != nil {
		return err
	}
	if err := os.Symlink(h.tools.Node, filepath.Join(bin, "node")); err != nil {
		return err
	}
	for _, tool := range []struct{ name, script string }{
		{"npm", h.tools.Npm}, {"pnpm", h.tools.Pnpm}, {"yarn", h.tools.Yarn},
	} {
		if tool.script == "" {
			continue
		}
		command := filepath.Join(bin, tool.name)
		if err := os.Symlink(tool.script, command+".entry"); err != nil {
			return err
		}
		if err := os.WriteFile(command, []byte(packageLauncher), 0700); err != nil {
			return err
		}
	}
	env["PATH"] = bin + string(os.PathListSeparator) + env["PATH"]
	return nil
}

// Keep the executor's per-command HOME. Playwright selects the revision
// matching the suite from the node's installed browsers.
func (h *Handler) playwrightCache() string {
	if filepath.IsAbs(h.tools.AccountHome) {
		cache := filepath.Join(h.tools.AccountHome, ".cache", "ms-playwright")
		if st, err := os.Stat(cache); err == nil && st.IsDir() {
			return cache
		}
	}
	return ""
}

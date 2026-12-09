package opencode

import (
	"os"
	"path/filepath"

	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
)

// accountConfigFiles are the OpenCode configuration files of the service
// account that a home-login call loads (OpenCode 2.4.5: both are read).
func accountConfigFiles(home string) []string {
	dir := filepath.Join(home, ".config", "opencode")
	return []string{filepath.Join(dir, "opencode.jsonc"), filepath.Join(dir, "opencode.json")}
}

// homeDirectReading reports whether a home-login call may read the snapshot
// directly: its provider is one whose tool calls were verified. The
// provider is the account's own, so it is judged from what is readable
// without running anything: the configuration file the settings name, or
// the account's OpenCode configuration files (the provider entry's package),
// else the provider's own name (OpenAI and Anthropic). With OpenCode 2.4.5
// and an OpenAI-compatible provider defined in a permissive account
// configuration, the model was offered the three platform tools and nothing
// else, and its reads were served. Anything else runs without direct
// reading, which the reply records (Reply.DirectReadingOff).
func (cfg Config) homeDirectReading() bool {
	if cfg.ConfigFile != "" {
		if _, p, err := NativeSelectionKeyless(cfg.ConfigFile, cfg.Model, false, cfg.NativeHome); err == nil && p != nil && p.Native != nil {
			return executor.NativeToolPackage(p.Native.Package)
		}
		return false
	}
	for _, path := range accountConfigFiles(cfg.AccountHome) {
		if _, err := os.Stat(path); err != nil {
			continue
		}
		if _, p, err := NativeSelectionKeyless(path, cfg.Model, false, cfg.AccountHome); err == nil && p != nil && p.Native != nil {
			return executor.NativeToolPackage(p.Native.Package)
		}
	}
	return cfg.Provider() == "openai" || cfg.Provider() == "anthropic"
}

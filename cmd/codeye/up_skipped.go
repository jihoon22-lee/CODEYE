package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/instance"
	"github.com/jihoon22-lee/CODEYE/internal/toolfind"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/builtin"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/pack"
	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
)

// The directory walk that finds a project's languages is bounded in entries
// and in time (a folder on a network file system can be slow): a project this
// large is judged by the part seen first.
const (
	maxLanguageScanEntries = 200000
	maxLanguageScanTime    = 3 * time.Second
)

// projectLanguages lists the language ecosystems (go, python, javascript,
// rust, cpp, java) with source files under root, outside the data and vendored
// directories the analyzers skip too (hidden directories, testdata, vendor,
// node_modules). It reads only names and never follows symbolic links. A
// directory is read in batches of 256 entries and the entry and time bounds
// are checked between batches, so one huge directory on a slow file system
// cannot hold the command for longer than a batch takes.
func projectLanguages(root string) []string {
	found := map[string]bool{}
	seen := 0
	deadline := time.Now().Add(maxLanguageScanTime)
	var walk func(dir string) bool
	walk = func(dir string) bool {
		f, err := os.Open(dir)
		if err != nil {
			return true
		}
		defer f.Close()
		for {
			entries, err := f.ReadDir(256)
			for _, e := range entries {
				if seen++; seen > maxLanguageScanEntries {
					return false
				}
				switch {
				case e.IsDir():
					if !pack.DataDir(e.Name()) && !walk(filepath.Join(dir, e.Name())) {
						return false
					}
				case e.Type().IsRegular():
					if eco := record.SourceEcosystem(e.Name()); eco != "" {
						found[eco] = true
					}
				}
			}
			if err != nil {
				return true // the end of this directory (or it cannot be read)
			}
			if time.Now().After(deadline) {
				return false
			}
		}
	}
	walk(root)
	langs := make([]string, 0, len(found))
	for eco := range found {
		langs = append(langs, eco)
	}
	sort.Strings(langs)
	return langs
}

// toolConfigured reports whether the service has a path for the tool or
// toolchain called name after detection and the configuration.
func toolConfigured(cfg *instance.Config, name string) bool {
	if name == "go" {
		return cfg.Agent.Go != ""
	}
	return cfg.Agent.Tools[name] != ""
}

// skippedAnalyzers lists, per language of the project, the tools its
// analyzers need that this machine does not have, with the one-line way to
// add each. A tool several analyzers share is listed once. Analyzers that
// serve every language (complexity, duplication, secrets) are listed once
// under "any language" when the project has any source. Nothing is listed for
// a language the project does not contain.
func skippedAnalyzers(cfg *instance.Config, languages []string) []string {
	if len(languages) == 0 {
		return nil
	}
	type row struct{ language, tool string }
	var rows []row
	seen := map[row]bool{}
	for _, a := range builtin.Analyzers() {
		language := a.Ecosystem
		switch {
		case language == "any":
			language = "any language"
		case !slices.Contains(languages, language):
			continue
		}
		for _, tool := range append([]string{a.Tool}, a.Toolchains...) {
			if r := (row{language, tool}); tool != "none" && !toolConfigured(cfg, tool) && !seen[r] {
				seen[r] = true
				rows = append(rows, r)
			}
		}
	}
	lines := make([]string, 0, len(rows))
	for _, r := range rows {
		line := fmt.Sprintf("  %s: %s", r.language, r.tool)
		if !cfg.Agent.AutoDetectEnabled() {
			// Nothing was searched for: only agent.tools and agent.go count.
			line += " (not configured; agent.auto_detect is false)"
		}
		if hint := toolfind.Hint(r.tool); hint != "" {
			line += " - " + hint
		}
		lines = append(lines, line)
	}
	return lines
}

// printSkippedAnalyzers tells the operator, after `codeye up PATH` queued a
// run, which analyzers will not run on the languages found in the folder
// because their tool is missing. CODEYE installs and downloads nothing; the
// lines say what to add.
func printSkippedAnalyzers(out io.Writer, cfg *instance.Config, path string) {
	lines := skippedAnalyzers(cfg, projectLanguages(path))
	if len(lines) == 0 {
		return
	}
	reason := "tool not found"
	if !cfg.Agent.AutoDetectEnabled() {
		reason = "tool not configured, automatic detection is off"
	}
	fmt.Fprintf(out, "These analyzers will be skipped for the languages in this project (%s; `codeye tools` shows all):\n", reason)
	fmt.Fprintln(out, strings.Join(lines, "\n"))
}

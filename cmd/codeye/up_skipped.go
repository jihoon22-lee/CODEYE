package main

import (
	"fmt"
	"io"
	"io/fs"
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
// node_modules). It reads only names and never follows symbolic links.
func projectLanguages(root string) []string {
	found := map[string]bool{}
	seen := 0
	deadline := time.Now().Add(maxLanguageScanTime)
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if d != nil && d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if seen++; seen > maxLanguageScanEntries || (seen%256 == 0 && time.Now().After(deadline)) {
			return fs.SkipAll
		}
		if d.IsDir() {
			if p != root && pack.DataDir(d.Name()) {
				return fs.SkipDir
			}
			return nil
		}
		if d.Type().IsRegular() {
			if eco := record.SourceEcosystem(d.Name()); eco != "" {
				found[eco] = true
			}
		}
		return nil
	})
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
	fmt.Fprintln(out, "These analyzers will be skipped for the languages in this project (tool not found; `codeye tools` shows all):")
	fmt.Fprintln(out, strings.Join(lines, "\n"))
}

// Package toolsettings reads what a repository's own configuration files
// say about the analyzers CODEYE runs (docs/DECISIONS.md A143): whether the
// repository sets up ESLint, pyright, mypy, golangci-lint or bandit at all, which
// ruff and clippy rules it turns on and off, and which places its gitleaks
// allowlist and ignore file exempt.
//
// The files are read as data, never executed or evaluated: TOML, INI and
// JSON are parsed for a few keys; a golangci-lint configuration is only
// noted as present. An ESLint configuration is usually a program: its text
// is searched for the signs of type-checked rules, nothing more
// (OptionsEdition). The analyzers keep running with
// CODEYE's managed configuration (A25, A26); the record only lets the report
// show a result as reference ("참고") when the repository itself does not
// use that check. It never changes a run, a screening or a withholding: the
// secrets screening of model input does not read it.
package toolsettings

import (
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/jihoon22-lee/CODEYE/internal/credshape"
	"github.com/jihoon22-lee/CODEYE/internal/domain"
)

// Tools a setting may name.
const (
	ESLint   = "eslint"
	Pyright  = "pyright"
	Mypy     = "mypy"
	Golangci = "golangci"
	Ruff     = "ruff"
	Clippy   = "clippy"
	Gitleaks = "gitleaks"
	Bandit   = "bandit"
)

var tools = []string{Bandit, Clippy, ESLint, Gitleaks, Golangci, Mypy, Pyright, Ruff}

// Why a configuration file was not read (Unread.Reason).
const (
	ReasonTooLarge   = "too_large"
	ReasonUnreadable = "unreadable"
	ReasonMalformed  = "malformed"
)

// Bounds of a record.
const (
	MaxFileBytes = 256 << 10
	MaxFiles     = 256
	MaxEntries   = 512
	maxValue     = 512
)

// OptionsEdition is the edition of a record that also holds the options
// below (Record.Edition): the ESLint type-checked sign, mypy's error codes
// and options with its per-module sections, pyright's rules turned off. A
// record without it notes only that ESLint, mypy and pyright are set up.
// Only a controller that asks for it (the job's tool_options) gets one: an
// earlier controller's strict decoder refuses these fields.
const OptionsEdition = 2

// Options a setting may hold (Setting.Options, Module.Options).
const (
	// OptionTypeChecked: the ESLint configuration text turns on type
	// information (parserOptions.project or projectService) or names a
	// type-checked typescript-eslint preset.
	OptionTypeChecked = "type_checked"
	// OptionCheckUntypedDefs: mypy checks the bodies of functions without
	// annotations (check_untyped_defs, or strict without
	// check_untyped_defs = false).
	OptionCheckUntypedDefs = "check_untyped_defs"
	// OptionNoCheckUntypedDefs: a mypy module section sets
	// check_untyped_defs = false.
	OptionNoCheckUntypedDefs = "no_check_untyped_defs"
	// OptionIgnoreErrors: mypy reports no error (ignore_errors).
	OptionIgnoreErrors = "ignore_errors"
	// OptionUndecided: the file sets the tool up (mypy, pyright) but its
	// options could not be read (a value of the wrong kind, past the
	// bounds, unparsable JSON). The setting holds nothing else; the report
	// takes the tool's configuration there as undecided, like an unread
	// file, while the file's other tools keep their settings.
	OptionUndecided = "undecided"
)

// Record is what the worker read of the snapshot's configuration files.
type Record struct {
	// Edition is OptionsEdition when the record holds the options; absent
	// in a record that notes the tools only.
	Edition int `json:"edition,omitempty"`
	// Files are the files read, sorted by path, each with the settings it
	// holds (a pyproject.toml may hold ruff, mypy and pyright at once).
	Files []File `json:"files"`
	// Unread are the candidate files that could not be read, sorted by path.
	Unread []Unread `json:"unread"`
}

// File is one configuration file of the snapshot.
type File struct {
	Path     string    `json:"path"`
	SHA256   string    `json:"sha256"`
	Settings []Setting `json:"settings"`
}

// Setting is what one file says about one tool. It applies to the files
// below the file's directory (the nearest one wins, Nearest).
type Setting struct {
	Tool string `json:"tool"`
	// On are the rules or rule prefixes the file turns on: ruff select and
	// extend-select, clippy lints at warn, deny or forbid.
	On []string `json:"on,omitempty"`
	// Off are the rules or rule prefixes it turns off: ruff ignore and
	// extend-ignore, clippy lints at allow, mypy disable_error_code,
	// pyright rules set to false or "none".
	Off []string `json:"off,omitempty"`
	// Options are the named options the file turns on (OptionTypeChecked
	// for ESLint; OptionCheckUntypedDefs, OptionIgnoreErrors for mypy).
	Options []string `json:"options,omitempty"`
	// Modules are mypy's per-module sections in file order.
	Modules []Module `json:"modules,omitempty"`
	// Replaces is set when ruff's select replaces ruff's default selection.
	Replaces bool `json:"replaces_defaults,omitempty"`
	// Allow are the gitleaks allowlist entries that exempt places without
	// a value pattern. An entry that also needs a value to match is left
	// out: the report holds no secret value to test it with.
	Allow []Allow `json:"allow,omitempty"`
	// Ignored are .gitleaksignore entries as path:rule:line.
	Ignored []string `json:"ignored,omitempty"`
}

// Allow is one gitleaks allowlist entry: path patterns (Go regular
// expressions, as gitleaks reads them) and the rules it is limited to (all
// rules when empty).
type Allow struct {
	Paths []string `json:"paths"`
	Rules []string `json:"rules,omitempty"`
}

// Module is one mypy per-module section: the module patterns it names
// ("pkg.sub", "pkg.*", "pkg.*.tests") and what it changes for them.
type Module struct {
	Patterns []string `json:"patterns"`
	// Off are the error codes the section disables.
	Off []string `json:"off,omitempty"`
	// Options are OptionCheckUntypedDefs, OptionNoCheckUntypedDefs and
	// OptionIgnoreErrors as the section sets them.
	Options []string `json:"options,omitempty"`
}

// Unread is a candidate file left unread and why.
type Unread struct {
	Path   string `json:"path"`
	Reason string `json:"reason"`
}

// Candidate reports whether a snapshot file is one Make reads.
func Candidate(p string) bool {
	_, ok := kindOf(p)
	return ok
}

// kindOf is the reader of a configuration file name.
func kindOf(p string) (string, bool) {
	base := path.Base(p)
	switch base {
	case "pyproject.toml", "ruff.toml", ".ruff.toml", "setup.cfg", "mypy.ini", ".mypy.ini", "pyrightconfig.json",
		"package.json", "Cargo.toml":
		return base, true
	case ".gitleaks.toml", ".gitleaksignore":
		// gitleaks reads its configuration and ignore file at the root of
		// the scan only.
		return base, p == base
	case ".golangci.yml", ".golangci.yaml", ".golangci.toml", ".golangci.json":
		return ".golangci", true
	case ".eslintrc", ".eslintrc.js", ".eslintrc.cjs", ".eslintrc.json", ".eslintrc.yml", ".eslintrc.yaml":
		return ".eslintrc", true
	case ".bandit", "bandit.yaml", "bandit.yml", ".bandit.yaml", ".bandit.yml":
		return ".bandit", true
	case ".pre-commit-config.yaml", ".pre-commit-config.yml", ".gitlab-ci.yml", "azure-pipelines.yml", "tox.ini":
		// Hook and CI files are read for whether they run bandit.
		return "ci", p == base
	}
	if dir := path.Dir(p); (dir == ".github/workflows" || dir == ".circleci") && (path.Ext(base) == ".yml" || path.Ext(base) == ".yaml") {
		return "ci", true
	}
	if strings.HasPrefix(base, "eslint.config.") {
		switch path.Ext(base) {
		case ".js", ".mjs", ".cjs", ".ts", ".mts", ".cts":
			return ".eslintrc", true
		}
	}
	return "", false
}

var (
	hex64    = regexp.MustCompile(`^[0-9a-f]{64}$`)
	ruleText = regexp.MustCompile(`^[A-Za-z0-9@/_.:+-]{1,128}$`)
)

// Validate reports a record the consumer would refuse.
func (r Record) Validate() error {
	if r.Files == nil || r.Unread == nil || len(r.Files) > MaxFiles || len(r.Unread) > MaxFiles || (r.Edition != 0 && r.Edition != OptionsEdition) {
		return invalid("files")
	}
	for i, f := range r.Files {
		if domain.ValidateEvidencePath(f.Path) != nil || !Candidate(f.Path) || !hex64.MatchString(f.SHA256) || len(f.Settings) == 0 || (i > 0 && r.Files[i-1].Path >= f.Path) {
			return invalid("file %d", i)
		}
		for j, s := range f.Settings {
			if !slices.Contains(tools, s.Tool) || (j > 0 && f.Settings[j-1].Tool >= s.Tool) || !s.valid(r.Edition == OptionsEdition) {
				return invalid("file %s setting %d", f.Path, j)
			}
		}
	}
	for i, u := range r.Unread {
		if domain.ValidateEvidencePath(u.Path) != nil || !Candidate(u.Path) || (u.Reason != ReasonTooLarge && u.Reason != ReasonUnreadable && u.Reason != ReasonMalformed) ||
			(i > 0 && r.Unread[i-1].Path >= u.Path) {
			return invalid("unread %d", i)
		}
	}
	return nil
}

func (s Setting) valid(options bool) bool {
	n := len(s.On) + len(s.Off) + len(s.Ignored) + len(s.Options)
	for _, a := range s.Allow {
		n += len(a.Paths) + len(a.Rules)
		if len(a.Paths) == 0 || !allText(a.Paths, safeValue) || !allText(a.Rules, ruleText.MatchString) {
			return false
		}
		for _, p := range a.Paths {
			if _, err := regexp.Compile(p); err != nil {
				return false
			}
		}
	}
	for _, m := range s.Modules {
		n += len(m.Patterns) + len(m.Off) + len(m.Options)
		if len(m.Patterns) == 0 || len(m.Off)+len(m.Options) == 0 || !allText(m.Patterns, ValidModulePattern) || !allText(m.Off, ruleText.MatchString) ||
			!sortedSet(m.Off) || !sortedSet(m.Options) || !allText(m.Options, func(o string) bool {
			return o == OptionCheckUntypedDefs || o == OptionNoCheckUntypedDefs || o == OptionIgnoreErrors
		}) || slices.Contains(m.Options, OptionCheckUntypedDefs) && slices.Contains(m.Options, OptionNoCheckUntypedDefs) {
			return false
		}
	}
	if n > MaxEntries || !allText(s.On, ruleText.MatchString) || !allText(s.Off, ruleText.MatchString) || !allText(s.Ignored, ignoreEntry) || !sortedSet(s.Options) {
		return false
	}
	// The options exist only in an options edition record, and only for
	// the tools that have them.
	if !options && (len(s.Options) > 0 || len(s.Modules) > 0 || len(s.Off) > 0 && (s.Tool == Mypy || s.Tool == Pyright)) {
		return false
	}
	switch s.Tool {
	case Ruff:
		return len(s.Allow) == 0 && len(s.Ignored) == 0 && len(s.Options) == 0 && len(s.Modules) == 0 && (!s.Replaces || len(s.On) > 0)
	case Clippy:
		return len(s.Allow) == 0 && len(s.Ignored) == 0 && len(s.Options) == 0 && len(s.Modules) == 0 && !s.Replaces
	case Gitleaks:
		return len(s.On) == 0 && len(s.Off) == 0 && len(s.Options) == 0 && len(s.Modules) == 0 && !s.Replaces
	case ESLint:
		return len(s.On)+len(s.Off)+len(s.Ignored)+len(s.Allow)+len(s.Modules) == 0 && !s.Replaces && allText(s.Options, func(o string) bool { return o == OptionTypeChecked })
	case Mypy:
		if slices.Contains(s.Options, OptionUndecided) {
			return n == 1 && len(s.Modules) == 0 && len(s.Allow) == 0 && !s.Replaces
		}
		return len(s.On)+len(s.Ignored)+len(s.Allow) == 0 && !s.Replaces && sortedSet(s.Off) &&
			allText(s.Options, func(o string) bool { return o == OptionCheckUntypedDefs || o == OptionIgnoreErrors })
	case Pyright:
		if slices.Contains(s.Options, OptionUndecided) {
			return n == 1 && len(s.Modules) == 0 && len(s.Allow) == 0 && !s.Replaces
		}
		return len(s.On)+len(s.Ignored)+len(s.Allow)+len(s.Options)+len(s.Modules) == 0 && !s.Replaces && sortedSet(s.Off)
	}
	// golangci-lint and bandit: present, nothing else read.
	return n == 0 && len(s.Allow) == 0 && len(s.Modules) == 0 && !s.Replaces
}

// sortedSet reports a sorted list without repeats.
func sortedSet(list []string) bool {
	for i := 1; i < len(list); i++ {
		if list[i-1] >= list[i] {
			return false
		}
	}
	return true
}

// mypyModulePattern is a module pattern of a mypy section: dotted names
// with * parts.
var mypyModulePattern = regexp.MustCompile(`^(\*|[A-Za-z_][A-Za-z0-9_]*)(\.(\*|[A-Za-z_][A-Za-z0-9_]*)){0,63}$`)

func allText(list []string, ok func(string) bool) bool {
	for _, s := range list {
		if !ok(s) {
			return false
		}
	}
	return true
}

// safeValue is repository text the record may keep: printable, bounded and
// not shaped like a credential.
func safeValue(s string) bool {
	if s == "" || len(s) > maxValue || !utf8.ValidString(s) || credshape.Credential([]byte(s)) {
		return false
	}
	for _, r := range s {
		if r < 0x20 || r == 0x7f || r == utf8.RuneError {
			return false
		}
	}
	return true
}

// ignoreEntry is path:rule:line of a .gitleaksignore line.
func ignoreEntry(s string) bool {
	p, rest, ok := strings.Cut(s, ":")
	if !ok || domain.ValidateEvidencePath(p) != nil || !safeValue(s) {
		return false
	}
	rule, line, ok := strings.Cut(rest, ":")
	return ok && ruleText.MatchString(rule) && line != "" && strings.Trim(line, "0123456789") == ""
}

type validationError string

func (e validationError) Error() string { return "tool_settings_invalid: " + string(e) }

func invalid(format string, args ...any) error {
	return validationError(fmt.Sprintf(format, args...))
}

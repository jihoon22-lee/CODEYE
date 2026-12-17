package toolsettings

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/worker/source"
)

// TC-1243: the repository's configuration files are read as data: which
// checkers it sets up, ruff's and clippy's own rule choices and the gitleaks
// allowlist places, never anything that needs a program to run.
func TestParseReadsRuleChoices(t *testing.T) {
	cases := []struct {
		kind, text string
		want       []Setting
	}{
		{"pyproject.toml", `
[project]
name = "x"

[tool.ruff]
line-length = 120

[tool.ruff.lint]
# style is the formatter's
select = ["F", "B"]
ignore = [
  "B905", # pairs built to the same length
  "B023",
]

[tool.mypy]
strict = true
`, []Setting{{Tool: Mypy}, {Tool: Ruff, On: []string{"B", "F"}, Off: []string{"B023", "B905"}, Replaces: true}}},
		{"pyproject.toml", "[tool.pyright]\ntypeCheckingMode = \"basic\"\n", []Setting{{Tool: Pyright}}},
		{"pyproject.toml", "[tool.poetry]\nname = 'x'\n", nil},
		{"ruff.toml", "extend-select = ['ASYNC']\n[lint]\nextend-ignore = [\"E501\"]\n", []Setting{{Tool: Ruff, On: []string{"ASYNC"}, Off: []string{"E501"}}}},
		{"ruff.toml", "lint.select = [\"E\"]\n", []Setting{{Tool: Ruff, On: []string{"E"}, Replaces: true}}},
		{"setup.cfg", "[metadata]\nname = x\n[mypy-foo.*]\nignore_missing_imports = True\n", []Setting{{Tool: Mypy}}},
		{"setup.cfg", "[flake8]\nmax-line-length = 100\n", nil},
		{"package.json", `{"name":"x","eslintConfig":{"rules":{"no-console":"off"}}}`, []Setting{{Tool: ESLint}}},
		{"package.json", `{"name":"x"}`, nil},
		{".eslintrc", "module.exports = require('./x')", []Setting{{Tool: ESLint}}},
		{"Cargo.toml", `
[package]
name = "a"

[workspace.lints.clippy]
unwrap_used = "warn"
panic-in-result-fn = { level = "deny", priority = 1 }
too_many_lines = "allow"
`, []Setting{{Tool: Clippy, On: []string{"clippy::panic_in_result_fn", "clippy::unwrap_used"}, Off: []string{"clippy::too_many_lines"}}}},
		{".gitleaks.toml", `
[extend]
useDefault = true

[[allowlists]]
description = "test vector"
condition = "AND"
paths = ['''(^|/)tests/x\.py$''']
regexTarget = "secret"
regexes = ['''^abc$''']

[[allowlists]]
paths = ['''(^|/)docs/''', "fixtures/.*"]
targetRules = ["generic-api-key"]

[allowlist]
paths = ['''^examples/''']
`, []Setting{{Tool: Gitleaks, Allow: []Allow{{Paths: []string{`(^|/)docs/`, "fixtures/.*"}, Rules: []string{"generic-api-key"}}, {Paths: []string{"^examples/"}}}}}},
		{".gitleaksignore", "# known\ncafe0123cafe0123cafe0123cafe0123cafe0123:tests/a.js:generic-api-key:12\nsrc/b.go:jwt:4\nnot-a-fingerprint\n",
			[]Setting{{Tool: Gitleaks, Ignored: []string{"src/b.go:jwt:4", "tests/a.js:generic-api-key:12"}}}},
	}
	for i, c := range cases {
		got, err := parse(c.kind, []byte(c.text))
		if err != nil {
			t.Fatalf("case %d: %v", i, err)
		}
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("case %d (%s):\n got %#v\nwant %#v", i, c.kind, got, c.want)
		}
	}
}

func TestParseRefusesWhatItCannotFollow(t *testing.T) {
	for _, c := range []struct{ kind, text string }{
		{"pyproject.toml", "[tool.ruff\nselect = [\"F\"]\n"},
		{"pyproject.toml", "[tool.ruff]\nselect = \"F\"\n"},
		{"pyproject.toml", "[tool.ruff]\nselect = [\"F\"\n"},
		{"package.json", "{"},
		{".gitleaks.toml", "[[allowlists]]\npaths = ['''([''']\n"},
	} {
		if _, err := parse(c.kind, []byte(c.text)); err == nil {
			t.Errorf("%s %q: accepted", c.kind, c.text)
		}
	}
}

// TC-1244: Make reads only included files whose bytes match the manifest,
// skips vendored copies, and the record names files that could not be read.
func TestMakeReadsTheSnapshot(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"pyproject.toml":               "[tool.ruff]\nignore = [\"B023\"]\n",
		"web/eslint.config.js":         "export default []\n",
		"web/node_modules/x/.eslintrc": "{}",
		"svc/mypy.ini":                 "[mypy]\n",
		"bad/pyproject.toml":           "[tool.ruff\n",
		".gitleaksignore":              "a.go:jwt:3\n",
		"sub/.gitleaks.toml":           "[allowlist]\npaths = ['x']\n",
		"changed/pyrightconfig.json":   "{}",
		"README.md":                    "x",
	}
	var entries []source.Entry
	for p, text := range files {
		full := filepath.Join(dir, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256([]byte(text))
		digest := hex.EncodeToString(sum[:])
		if strings.HasPrefix(p, "changed/") {
			digest = strings.Repeat("0", 64)
		}
		size := int64(len(text))
		entries = append(entries, source.Entry{Path: p, Kind: "file", Size: &size, SHA256: digest})
	}
	entries = append(entries, source.Entry{Path: "big/ruff.toml", Kind: "file", ExcludedReason: source.ExcludedFileSize})
	rec := Make(source.Snapshot{SnapshotDir: dir, Manifest: source.Manifest{Entries: entries}}, false)
	if err := rec.Validate(); err != nil || rec.Edition != 0 {
		t.Fatal(rec.Edition, err)
	}
	// TC-1480: asked for the options, the record is of the options edition
	// and reads the same files.
	if opt := Make(source.Snapshot{SnapshotDir: dir, Manifest: source.Manifest{Entries: entries}}, true); opt.Validate() != nil || opt.Edition != OptionsEdition || len(opt.Files) != len(rec.Files) {
		t.Errorf("options edition: %+v %v", opt, opt.Validate())
	}
	var paths []string
	for _, f := range rec.Files {
		paths = append(paths, f.Path)
	}
	if want := []string{".gitleaksignore", "pyproject.toml", "svc/mypy.ini", "web/eslint.config.js"}; !reflect.DeepEqual(paths, want) {
		t.Errorf("files %v, want %v", paths, want)
	}
	want := []Unread{{"bad/pyproject.toml", ReasonMalformed}, {"big/ruff.toml", ReasonTooLarge}, {"changed/pyrightconfig.json", ReasonUnreadable}}
	if !reflect.DeepEqual(rec.Unread, want) {
		t.Errorf("unread %v, want %v", rec.Unread, want)
	}
	if !Consistent(rec, source.Manifest{Entries: entries}) {
		t.Error("record is not consistent with its own manifest")
	}
	if got := rec.Applies(ESLint, "web/src/a.ts"); len(got) != 1 {
		t.Errorf("eslint for web/src/a.ts: %v", got)
	}
	if got := rec.Applies(ESLint, "api/a.ts"); len(got) != 0 {
		t.Errorf("eslint for api/a.ts: %v", got)
	}
	if got := rec.Applies(Mypy, "svc/x/y.py"); len(got) != 1 {
		t.Errorf("mypy below svc: %v", got)
	}
	if got := rec.Applies(Gitleaks, "deep/a.go"); len(got) != 1 {
		t.Errorf("root gitleaks settings apply everywhere: %v", got)
	}
}

// A value pattern of the repository's allowlist is never kept: the record
// holds places only, so it cannot carry the secret an allowlist names.
func TestRecordKeepsNoValuePattern(t *testing.T) {
	got, err := parse(".gitleaks.toml", []byte("[allowlist]\nregexes = ['''^sk_live_[0-9a-z]+$''']\nstopwords = [\"abc\"]\n"))
	if err != nil || len(got) != 0 {
		t.Fatalf("a value-only allowlist: %v, %v", got, err)
	}
	r := Record{Files: []File{{Path: ".gitleaks.toml", SHA256: strings.Repeat("a", 64), Settings: []Setting{{Tool: Gitleaks, Allow: []Allow{{Paths: []string{"ghp_" + strings.Repeat("A", 36)}}}}}}}, Unread: []Unread{}}
	if r.Validate() == nil {
		t.Error("a credential-shaped path pattern was accepted")
	}
}

// TC-1262: a repository uses bandit when it configures it (.bandit, a
// bandit YAML file, [tool.bandit]) or runs it from a hook or CI file, read
// as text for the word. Such a setting applies to every path; a CI file
// that does not name bandit sets nothing.
func TestBanditUseIsReadFromConfigHooksAndCI(t *testing.T) {
	for p, want := range map[string]string{
		".bandit": ".bandit", "bandit.yaml": ".bandit", "sub/.bandit.yml": ".bandit",
		".pre-commit-config.yaml": "ci", ".github/workflows/lint.yml": "ci", ".gitlab-ci.yml": "ci", "tox.ini": "ci",
		"sub/.pre-commit-config.yaml": "", ".github/lint.yml": "", "docs/workflows/a.yml": "",
	} {
		if got, ok := kindOf(p); ok != (want != "") || ok && got != want {
			t.Errorf("%s: kind %q %v, want %q", p, got, ok, want)
		}
	}
	for i, c := range []struct {
		kind, text string
		want       []Setting
	}{
		{".bandit", "[bandit]\nskips = B101\n", []Setting{{Tool: Bandit}}},
		{"pyproject.toml", "[tool.bandit]\nexclude_dirs = [\"tests\"]\n[tool.mypy]\n", []Setting{{Tool: Bandit}, {Tool: Mypy}}},
		{"ci", "repos:\n  - repo: https://github.com/PyCQA/bandit\n    hooks:\n      - id: bandit\n", []Setting{{Tool: Bandit}}},
		{"ci", "jobs:\n  lint:\n    steps:\n      - run: bandit -r src\n", []Setting{{Tool: Bandit}}},
		{"ci", "jobs:\n  lint:\n    steps:\n      - run: ruff check . && echo no-bandit-here\n", nil},
		{"ci", "steps:\n  - run: pytest\n", nil},
	} {
		got, err := parse(c.kind, []byte(c.text))
		if err != nil || !reflect.DeepEqual(got, c.want) {
			t.Errorf("case %d: %#v %v, want %#v", i, got, err, c.want)
		}
	}
	r := Record{Files: []File{{Path: ".github/workflows/lint.yml", SHA256: strings.Repeat("a", 64), Settings: []Setting{{Tool: Bandit}}}}, Unread: []Unread{}}
	if err := r.Validate(); err != nil {
		t.Fatal(err)
	}
	if len(r.Applies(Bandit, "pkg/app/main.py")) != 1 {
		t.Error("a CI step that runs bandit does not apply to the repository's code")
	}
}

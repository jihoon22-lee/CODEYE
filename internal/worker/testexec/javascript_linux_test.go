package testexec

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/testexec/resultdoc"
)

func TestNestedPackageCommands(t *testing.T) {
	node, npm := availableTool(t, "node"), availableTool(t, "npm")
	bin := filepath.Join(t.TempDir(), "manager's $scripts")
	if err := os.Mkdir(bin, 0700); err != nil {
		t.Fatal(err)
	}
	// The entry scripts need neither an executable bit nor a shebang.
	pnpm, yarn := filepath.Join(bin, "pnpm.mjs"), filepath.Join(bin, "yarn.cjs")
	for _, entry := range []string{pnpm, yarn} {
		const script = `
import('node:fs').then(fs => {
  const file = fs.realpathSync(process.argv[1]).split('/').pop()
  const env = process.env
  if (file === 'pnpm.mjs') {
    if (env.pnpm_config_offline !== 'true' || env.pnpm_config_pm_on_fail !== 'ignore' || env.pnpm_config_verify_deps_before_run !== 'warn') process.exit(1)
  } else if (env.YARN_IGNORE_PATH !== '1' || env.YARN_OFFLINE !== '1' || env.YARN_ENABLE_NETWORK !== '0') process.exit(1)
  console.log(JSON.stringify([file, ...process.argv.slice(2)]))
})
`
		if err := os.WriteFile(entry, []byte(script), 0600); err != nil {
			t.Fatal(err)
		}
	}
	cfg := Config{Node: node, Npm: npm, Pnpm: pnpm, Yarn: yarn}
	runFramework(t, cfg, map[string]string{
		"package.json": `{"scripts":{"test":"node --test suite.cjs"}}`,
		"suite.cjs": `
const assert = require('node:assert/strict')
const {execFileSync} = require('node:child_process')
require('node:test').test('nested package commands', () => {
  const args = ['run', 'server with spaces', '--', '$HOME', "owner's suite", '']
  for (const name of ['pnpm', 'yarn']) {
    const out = execFileSync(name, args, {encoding: 'utf8'})
    assert.deepEqual(JSON.parse(out), [name === 'pnpm' ? 'pnpm.mjs' : 'yarn.cjs', ...args])
  }
  assert.equal(process.env.npm_config_offline, 'true')
  assert.equal(process.env.pnpm_config_pm_on_fail, undefined)
  assert.equal(process.env.YARN_IGNORE_PATH, undefined)
  assert.equal(process.env.PLAYWRIGHT_BROWSERS_PATH, undefined)
})
`,
	}, jsUnit, func(doc resultdoc.Document, result analysis.TaskResult) {
		if doc.Counts != (resultdoc.Counts{Passed: 1}) || result.Status != domain.TaskSucceeded {
			last := result.Executions[len(result.Executions)-1].Result
			t.Fatalf("nested commands %s %+v\n%s\n%s", result.Status, doc.Counts, last.Stdout.Data, last.Stderr.Data)
		}
	})
}

func TestPlaywrightBrowserCache(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	h := New(nil, Config{Node: self, Npm: self, AccountHome: home, Pnpm: "relative", Yarn: home})
	cache := filepath.Join(home, ".cache", "ms-playwright")
	for _, tc := range []struct{ runner, want string }{
		{"playwright", ""}, {"playwright", cache}, {"vitest", ""},
	} {
		if tc.want != "" {
			if err := os.MkdirAll(cache, 0700); err != nil {
				t.Fatal(err)
			}
		}
		p := testPlan{args: []string{"test:e2e"}, runner: tc.runner}
		scratch := t.TempDir()
		spec, reason := h.command(analysis.Job{}, p, "javascript-e2e", scratch, "")
		if reason != "" || spec.Env["PLAYWRIGHT_BROWSERS_PATH"] != tc.want || spec.Env["HOME"] != "" {
			t.Fatalf("unexpected %s environment: %+v %s", tc.runner, spec.Env, reason)
		}
		if tc.want != "" && !slices.Contains(spec.Redact, filepath.Dir(cache)) {
			t.Fatal("browser cache prefix would be exposed")
		}
		bin := filepath.SplitList(spec.Env["PATH"])[0]
		if !strings.HasPrefix(bin, scratch+"/") {
			t.Fatalf("package commands outside task directory: %s", bin)
		}
		for _, name := range []string{"pnpm", "yarn"} {
			if _, err := os.Lstat(filepath.Join(bin, name)); !os.IsNotExist(err) {
				t.Fatalf("unexpected command for an unconfigured manager: %s", name)
			}
		}
	}
}

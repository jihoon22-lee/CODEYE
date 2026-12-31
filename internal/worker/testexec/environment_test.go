package testexec

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/govet"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/pack/packtest"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/testexec/resultdoc"
)

// sandboxRunner stands in for the executor around the namespace commands:
// both probes answer with their exit codes, and the test command marks its
// launch the way the launcher does and returns the given output.
type sandboxRunner struct {
	accountExit     int
	exit            int
	stdout, stderr  string
	frameworkReport []byte
	specs           []executor.Spec
}

func (r *sandboxRunner) Run(_ context.Context, spec executor.Spec) executor.Result {
	r.specs = append(r.specs, spec)
	code := 0
	out := executor.Result{Status: executor.StatusExited, Cleanup: executor.CleanupConfirmed, ExitCode: &code}
	switch at := slices.Index(spec.Args, "codeye-test"); {
	case at >= 0:
		if err := os.WriteFile(spec.Args[at+2], nil, 0o600); err != nil {
			panic(err)
		}
		if r.frameworkReport != nil {
			if err := os.WriteFile(filepath.Join(filepath.Dir(spec.Args[at+2]), "framework-report"), r.frameworkReport, 0o600); err != nil {
				panic(err)
			}
		}
		code = r.exit
		out.Stdout.Data, out.Stderr.Data = []byte(r.stdout), []byte(r.stderr)
	case slices.Contains(spec.Args, "show"):
		code = r.accountExit
	case slices.Equal(spec.Args, []string{"mod", "edit", "-json"}):
		out.Stdout.Data = []byte(`{"Module":{"Path":"example.test/env"}}`)
	}
	return out
}

func (r *sandboxRunner) last() executor.Spec { return r.specs[len(r.specs)-1] }

func needSandbox(t *testing.T, h *Handler) {
	t.Helper()
	if _, ok := h.sandbox(); !ok {
		t.Skip("unshare, ip and sh are needed on the tool path (Linux)")
	}
}

func goHandler(t *testing.T, cfg Config) (*Handler, analysis.Job) {
	t.Helper()
	name := "go"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	cfg.Go = filepath.Join(runtime.GOROOT(), "bin", name)
	fx := packtest.NewFixture(t, "", map[string]string{
		"go.mod":        "module example.test/env\n\ngo 1.22\n",
		"local_test.go": "package env\nimport \"testing\"\nfunc TestLocal(t *testing.T) {}\n",
	}, domain.Scope{})
	job := fx.Job
	job.RunID, job.AttemptID = domain.NewID(), domain.NewID()
	job.AllowRepositoryCode = true
	return New(nil, cfg), job
}

// TC-1486: node --test prints the spec reporter by default on Node 24, also
// to a pipe. A script without its own reporter gets TAP through
// NODE_OPTIONS; a script that names one keeps it.
func TestNodeTestScriptsGetTAPUnlessTheyNameAReporter(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	fx := packtest.NewFixture(t, "", map[string]string{
		"package.json": `{"name":"node-default","scripts":{"test":"node --test unit.cjs","test:module":"node --test --test-reporter=spec module.cjs"}}`,
		"unit.cjs":     "require('node:test').test('adds', () => require('node:assert/strict').equal(1 + 2, 3))\n",
		"module.cjs":   "require('node:test').test('module', () => {})\n",
	}, domain.Scope{})
	job := fx.Job
	job.RunID, job.AttemptID = domain.NewID(), domain.NewID()
	job.AllowRepositoryCode = true
	p, err := plans(job)
	if err != nil || len(p) != 2 {
		t.Fatalf("plan %+v, %v", p, err)
	}
	h := New(nil, Config{Node: self, Npm: self})
	for _, tc := range []struct {
		key, options string
	}{{jsUnit, "--test-reporter=tap"}, {jsModule, ""}} {
		at := slices.IndexFunc(p, func(p testPlan) bool { return p.spec.Key == tc.key })
		if at < 0 || p[at].runner != "node-test" {
			t.Fatalf("%s not planned as node --test: %+v", tc.key, p)
		}
		spec, reason := h.command(job, p[at], "javascript-x", t.TempDir(), job.Snapshot.WorkspaceDir)
		if reason != "" || spec.Env["NODE_OPTIONS"] != tc.options {
			t.Fatalf("%s: NODE_OPTIONS %q, reason %q", tc.key, spec.Env["NODE_OPTIONS"], reason)
		}
	}

	node, npm := os.Getenv("CODEYE_TEST_NODE"), os.Getenv("CODEYE_TEST_NPM")
	if node == "" || npm == "" {
		t.Skip("set CODEYE_TEST_NODE and CODEYE_TEST_NPM to run the script")
	}
	at := slices.IndexFunc(p, func(p testPlan) bool { return p.spec.Key == jsUnit })
	got := New(nil, Config{Node: node, Npm: npm}).Run(context.Background(), job, p[at].spec, &executor.Executor{})
	if got.Status == domain.TaskUnsupported && got.Reason == isolationUnavailable {
		t.Skip("isolated loopback namespace unavailable")
	}
	if got.Status != domain.TaskSucceeded || len(got.Artifacts) != 1 {
		t.Fatalf("node --test without a reporter: %+v", got)
	}
}

// TC-1487: unittest on Python 3.12 and later ends a discovery without tests
// with exit code 5 and "NO TESTS RAN". That is no_tests_executed, as for
// pytest. Any other failure stays failed.
func TestUnittestWithoutTestsIsNoTestsExecuted(t *testing.T) {
	none := "\n----------------------------------------------------------------------\nRan 0 tests in 0.000s\n\nNO TESTS RAN\n"
	for _, tc := range []struct {
		name, stderr string
		exit         int
		status       domain.TaskStatus
		reason       string
	}{
		{"none", none, 5, domain.TaskUnsupported, "no_tests_executed"},
		{"other exit", none, 1, domain.TaskFailed, "test_command_failed"},
		{"failed test", "test_a (t.T.test_a) ... FAIL\n\nRan 1 test in 0.001s\n\nFAILED (failures=1)\n", 1, domain.TaskFailed, "test_command_failed"},
		{"exit 5 with tests", "Ran 2 tests in 0.001s\n\nOK\n", 5, domain.TaskFailed, "test_command_failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			self, err := os.Executable()
			if err != nil {
				t.Fatal(err)
			}
			h := New(nil, Config{Python: self})
			needSandbox(t, h)
			fx := packtest.NewFixture(t, "", map[string]string{
				"pyproject.toml":    "[project]\nname = 'empty'\nversion = '1.0'\n",
				"tests/test_any.py": "# no test case here\n",
			}, domain.Scope{})
			job := fx.Job
			job.RunID, job.AttemptID = domain.NewID(), domain.NewID()
			job.AllowRepositoryCode = true
			r := &sandboxRunner{exit: tc.exit, stderr: tc.stderr}
			got := h.Run(context.Background(), job, analysis.TaskSpec{Key: pythonKey}, r)
			if got.Status != tc.status || got.Reason != tc.reason {
				t.Fatalf("%s/%s, want %s/%s", got.Status, got.Reason, tc.status, tc.reason)
			}
		})
	}
}

// TC-1488: a failed test command whose own tool says what the node lacks
// keeps its failed status and names that: a Go toolchain older than go.mod
// requires, a Playwright browser that was never installed. Anything less
// certain stays test_command_failed.
func TestFailedTestsNameWhatTheNodeLacks(t *testing.T) {
	result := func(stdout, stderr string) executor.Result {
		return executor.Result{Stdout: executor.Stream{Data: []byte(stdout)}, Stderr: executor.Stream{Data: []byte(stderr)}}
	}
	toolchain := "go: go.mod requires go >= 1.27.5 (running go 1.27.4; GOTOOLCHAIN=local)\n"
	browser := "Error: browserType.launch: Executable doesn't exist at /h/.cache/ms-playwright/chromium_headless_shell-1259/chrome-headless-shell-linux64/chrome-headless-shell\n"
	ran := testResults{counts: resultdoc.Counts{Passed: 1}}
	failedOnly := testResults{counts: resultdoc.Counts{Failed: 3}}
	for _, tc := range []struct {
		name, key, runner string
		res               executor.Result
		results           testResults
		want              string
	}{
		{"go toolchain", "go", "", result("", toolchain), testResults{}, govet.ReasonToolchain},
		{"go toolchain after tests ran", "go", "", result("", toolchain), ran, ""},
		{"go toolchain text from a test", "go", "", result(toolchain, "FAIL\n"), testResults{}, ""},
		{"go toolchain text inside a line", "go", "", result("", "note: go: go.mod requires go >= 1.27.5 (running go 1.27.4; GOTOOLCHAIN=local)\n"), testResults{}, ""},
		{"playwright browser", "javascript-e2e", "playwright", result(browser, ""), failedOnly, toolUnavailable},
		{"playwright browser with a passed test", "javascript-e2e", "playwright", result(browser, ""), ran, ""},
		{"browser text without the playwright runner", "javascript-e2e", "", result(browser, ""), failedOnly, ""},
		{"python module", "python", "unittest", result("", "ModuleNotFoundError: No module named 'x'\n"), testResults{}, dependenciesUnavailable},
		{"plain failure", "go", "", result("", "FAIL\texample.test/env\n"), testResults{}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := missingEnvironment(tc.key, tc.runner, tc.res, tc.results); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}

	h, job := goHandler(t, Config{})
	needSandbox(t, h)
	r := &sandboxRunner{exit: 1, stderr: toolchain}
	got := h.Run(context.Background(), job, analysis.TaskSpec{Key: goKey}, r)
	if got.Status != domain.TaskFailed || got.Reason != govet.ReasonToolchain {
		t.Fatalf("old Go toolchain: %s/%s", got.Status, got.Reason)
	}
}

// TC-1491: when the node cannot map the platform account inside the
// namespace (util-linux unshare before 2.36, or the kernel refuses the
// nested user namespace), the tests still run as before, as the namespace
// root, and the result says so. Otherwise the test command maps the
// account and carries no such limitation.
func TestNamespaceRootFallbackIsRecorded(t *testing.T) {
	for _, tc := range []struct {
		name        string
		accountExit int
		mapped      bool
	}{{"account", 0, true}, {"fallback", 1, false}} {
		t.Run(tc.name, func(t *testing.T) {
			h, job := goHandler(t, Config{})
			needSandbox(t, h)
			r := &sandboxRunner{accountExit: tc.accountExit, stdout: `{"Action":"run","Package":"example.test/env","Test":"TestLocal"}
{"Action":"pass","Package":"example.test/env","Test":"TestLocal"}
{"Action":"pass","Package":"example.test/env"}
`}
			got := h.Run(context.Background(), job, analysis.TaskSpec{Key: goKey}, r)
			if got.Status != domain.TaskSucceeded {
				t.Fatalf("%+v", got)
			}
			names := []string{}
			for _, ex := range got.Executions {
				names = append(names, ex.Name)
			}
			if !slices.Equal(names, []string{isolationName, accountName, "test.go-module", runName}) {
				t.Fatalf("executions %v", names)
			}
			args := strings.Join(r.last().Args, " ")
			mapUser := "--map-user=" + strconv.Itoa(os.Getuid())
			if strings.Contains(args, mapUser) != tc.mapped || slices.Contains(got.Limitations, LimRunAsNamespaceRoot) == tc.mapped {
				t.Fatalf("mapped=%v: args %q, limitations %v", tc.mapped, args, got.Limitations)
			}
		})
	}
}

// TC-1492: test commands get their home and temp below the worker's short
// temp root when it exists, and below the task scratch otherwise.
func TestTestTempBelowTheShortRoot(t *testing.T) {
	root := t.TempDir()
	for _, tc := range []struct {
		name, root string
		short      bool
	}{{"short root", root, true}, {"missing root", filepath.Join(root, "gone"), false}, {"no root", "", false}} {
		t.Run(tc.name, func(t *testing.T) {
			h, job := goHandler(t, Config{TempRoot: tc.root})
			needSandbox(t, h)
			r := &sandboxRunner{}
			h.Run(context.Background(), job, analysis.TaskSpec{Key: goKey}, r)
			for _, spec := range r.specs {
				want, prefix := filepath.Join(job.Scratch, "tests", goKey), ""
				if tc.short {
					want, prefix = tc.root, shortTempPrefix
				}
				if spec.TempParent != want || spec.TempPrefix != prefix {
					t.Fatalf("temp parent %q prefix %q, want %q %q", spec.TempParent, spec.TempPrefix, want, prefix)
				}
			}
		})
	}
}

// The worker supplies a short root. t.TempDir includes the test name,
// which can use up the space for a UNIX socket before the test starts.
func workerTempForTest(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "s")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
			t.Errorf("worker temp after tests: %d entries, err=%v", len(entries), err)
		}
		if err := os.RemoveAll(dir); err != nil {
			t.Error(err)
		}
	})
	return dir
}

// TC-1492 with a real interpreter: a unittest that binds a UNIX socket in
// tempfile.TemporaryDirectory fails below a deep task scratch and passes
// below the short temp root.
func TestUnixSocketTestBelowTheShortRoot(t *testing.T) {
	python := os.Getenv("CODEYE_TEST_PYTHON")
	if python == "" {
		t.Skip("set CODEYE_TEST_PYTHON to the operator-installed interpreter")
	}
	short := workerTempForTest(t)
	for _, tc := range []struct {
		name, root string
		status     domain.TaskStatus
	}{{"deep scratch", "", domain.TaskFailed}, {"short root", short, domain.TaskSucceeded}, {"deep worker root", t.TempDir(), domain.TaskSucceeded}} {
		t.Run(tc.name, func(t *testing.T) {
			fx := packtest.NewFixture(t, "", map[string]string{
				"pyproject.toml": "[project]\nname = 'sockets'\nversion = '1.0'\n",
				"tests/test_socket.py": `import os, socket, tempfile, unittest

class TestSocket(unittest.TestCase):
    def test_bind(self):
        with tempfile.TemporaryDirectory() as folder:
            with socket.socket(socket.AF_UNIX, socket.SOCK_DGRAM) as server:
                server.bind(os.path.join(folder, 'notify.sock'))
`,
			}, domain.Scope{})
			job := fx.Job
			job.RunID, job.AttemptID = domain.NewID(), domain.NewID()
			job.AllowRepositoryCode = true
			// The depth of <state>/agent/workers/<id>/scratch/<attempt>.
			if tc.name == "deep worker root" {
				box, ok := New(nil, Config{}).sandbox()
				if !ok || box.tempAlias(executor.Spec{TempParent: tc.root, TempPrefix: shortTempPrefix}, "") == "" {
					t.Skip("short bind target unavailable")
				}
			}
			job.Scratch = filepath.Join(job.Scratch, "agent", "workers", domain.NewID(), "scratch", domain.NewID())
			if err := os.MkdirAll(job.Scratch, 0o700); err != nil {
				t.Fatal(err)
			}
			got := New(nil, Config{Python: python, TempRoot: tc.root}).Run(context.Background(), job, analysis.TaskSpec{Key: pythonKey}, &executor.Executor{})
			if got.Status == domain.TaskUnsupported && got.Reason == isolationUnavailable {
				t.Skip("isolated loopback namespace unavailable")
			}
			if got.Status != tc.status {
				t.Fatalf("%s/%s", got.Status, got.Reason)
			}
			if tc.status == domain.TaskFailed {
				out := got.Executions[len(got.Executions)-1].Result.Stderr.Data
				if !strings.Contains(string(out), "AF_UNIX path too long") {
					t.Fatalf("deep scratch failed for another reason: %s", out)
				}
			}
		})
	}
}

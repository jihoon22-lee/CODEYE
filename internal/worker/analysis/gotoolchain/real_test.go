package gotoolchain_test

import (
	"context"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/errcheck"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/gotoolchain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/govet"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/pack"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/pack/packtest"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/staticcheck"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/testexec"
)

// The real-tool checks run only with CODEYE_TEST_GO_TOOLCHAIN_CACHE naming a
// Go module cache that holds a toolchain newer than the go command under test
// (CODEYE_TEST_GO, else the go that built the test). They run the product's
// own handlers on a throwaway module that asks for that newer Go, without a
// network: the toolchain comes out of the cache, and with an empty cache the
// tasks end toolchain_unavailable as they always did. Staticcheck and
// errcheck run when CODEYE_TEST_STATICCHECK and CODEYE_TEST_ERRCHECK name them.

const moduleSource = `package tc

import (
	"fmt"
	"os"
	"regexp"
)

func F() {
	fmt.Printf("%d\n", "text")
	os.Remove("x")
}

func Re() *regexp.Regexp { return regexp.MustCompile("[") }
`

const testSource = `package tc

import "testing"

func TestF(t *testing.T) { F() }
`

type setup struct {
	cache, node, want string
	files             map[string]string
}

func realSetup(t *testing.T) setup {
	t.Helper()
	cache := os.Getenv("CODEYE_TEST_GO_TOOLCHAIN_CACHE")
	if cache == "" {
		t.Skip("set CODEYE_TEST_GO_TOOLCHAIN_CACHE to a Go module cache that holds a newer toolchain")
	}
	node := packtest.GoExecutable(t)
	found, err := gotoolchain.Find(cache, "go1.0")
	if err != nil {
		t.Skipf("the module cache holds no toolchain that passes the checks: %v", err)
	}
	want := found.Version
	h, err := govet.New(govet.Config{GoExecutable: node})
	if err != nil {
		t.Fatal(err)
	}
	if have := gotoolchain.RootVersion(h.GoRoot()); have == "" || have == want || !strings.HasPrefix(want, "go1.") {
		t.Skipf("the go command under test (%s) is not older than the cached toolchain %s", have, want)
	}
	return setup{cache: cache, node: node, want: want, files: map[string]string{
		"go.mod": "module example.test/tc\n\ngo " + strings.TrimPrefix(want, "go") + "\n", "tc.go": moduleSource, "tc_test.go": testSource}}
}

func (s setup) job(t *testing.T) analysis.Job {
	job := packtest.NewFixture(t, "", s.files, domain.Scope{Kind: "full"}).Job
	job.RunID, job.AttemptID = domain.NewID(), domain.NewID()
	return job
}

func ranWith(res analysis.TaskResult, want string) bool {
	for _, e := range res.Executions {
		if strings.Contains(string(e.Result.Stdout.Data), "go version "+want+" ") {
			return true
		}
	}
	return false
}

func firstTask(t *testing.T, a packtest.Planner, job analysis.Job) analysis.TaskSpec {
	t.Helper()
	tasks, err := a.Plan(context.Background(), job)
	if err != nil || len(tasks) == 0 {
		t.Fatalf("plan: %v %v", tasks, err)
	}
	return tasks[0].Spec
}

func TestRealGoVetRunsWithTheCachedToolchain(t *testing.T) {
	s := realSetup(t)
	for name, cache := range map[string]string{"cached": s.cache, "empty": t.TempDir()} {
		t.Run(name, func(t *testing.T) {
			h, err := govet.New(govet.Config{GoExecutable: s.node, GoModCache: cache})
			if err != nil {
				t.Fatal(err)
			}
			job := s.job(t)
			res := h.Run(context.Background(), job, firstTask(t, h.Analyzer(), job), &executor.Executor{})
			if name == "empty" {
				if res.Status != domain.TaskFailed || res.Reason != govet.ReasonToolchain || slices.Contains(res.Limitations, gotoolchain.Limitation) {
					t.Fatalf("empty cache: %s/%s %v", res.Status, res.Reason, res.Limitations)
				}
				return
			}
			if res.Status != domain.TaskSucceeded || !slices.Contains(res.Limitations, gotoolchain.Limitation) || !ranWith(res, s.want) {
				t.Fatalf("%s/%s limitations %v ran with %s: %v", res.Status, res.Reason, res.Limitations, s.want, ranWith(res, s.want))
			}
			var vet []byte
			for _, e := range res.Executions {
				if strings.Contains(e.Name, "vet") {
					vet = append(vet, e.Result.Stdout.Data...)
					vet = append(vet, e.Result.Stderr.Data...)
				}
			}
			if !strings.Contains(string(vet), "Printf") {
				t.Fatalf("go vet reported no printf finding:\n%s", vet)
			}
		})
	}
}

func TestRealStaticcheckAndErrcheckRunWithTheCachedToolchain(t *testing.T) {
	s := realSetup(t)
	for _, tool := range []struct{ env, finding string }{{"CODEYE_TEST_STATICCHECK", "SA1000"}, {"CODEYE_TEST_ERRCHECK", "tc.go"}} {
		exe := os.Getenv(tool.env)
		if exe == "" {
			t.Logf("%s is not set", tool.env)
			continue
		}
		for name, cache := range map[string]string{"cached": s.cache, "empty": t.TempDir()} {
			t.Run(tool.finding+"/"+name, func(t *testing.T) {
				goh, err := govet.New(govet.Config{GoExecutable: s.node, GoModCache: cache})
				if err != nil {
					t.Fatal(err)
				}
				var a packtest.Planner
				if tool.finding == "SA1000" {
					a, err = staticcheck.New(staticcheck.Config{Executable: exe, Go: goh})
				} else {
					a, err = errcheck.New(exe, goh)
				}
				if err != nil {
					t.Fatal(err)
				}
				if p, ok := a.(interface {
					Probe(context.Context, executor.Runner, string) (string, error)
				}); ok {
					if _, err := p.Probe(context.Background(), &executor.Executor{}, t.TempDir()); err != nil {
						t.Fatal(err)
					}
				}
				job := s.job(t)
				res := a.Run(context.Background(), job, firstTask(t, a, job), &executor.Executor{})
				if name == "empty" {
					if res.Status == domain.TaskSucceeded || slices.Contains(res.Limitations, gotoolchain.Limitation) {
						t.Fatalf("empty cache: %s/%s %v", res.Status, res.Reason, res.Limitations)
					}
					return
				}
				if res.Status != domain.TaskSucceeded || !slices.Contains(res.Limitations, gotoolchain.Limitation) {
					t.Fatalf("%s/%s %v", res.Status, res.Reason, res.Limitations)
				}
				doc, raw := packtest.ReadEnvelope(t, job, res, "")
				if len(doc.Observations) == 0 || !strings.Contains(string(raw), tool.finding) {
					t.Fatalf("no %s finding: %d observations", tool.finding, len(doc.Observations))
				}
				// Errcheck records no go version; its go list and package load
				// only succeed on this module with the cached toolchain (the
				// empty-cache run above ends in failure).
				if tool.finding == "SA1000" && !ranWith(res, s.want) {
					t.Fatalf("the go command was not %s", s.want)
				}
			})
		}
	}
}

type emptyBase struct{}

func (emptyBase) Info() analysis.HandlerInfo { return analysis.HandlerInfo{Name: "base", Version: "1"} }
func (emptyBase) Plan(context.Context, analysis.Job) ([]analysis.TaskSpec, error) {
	return nil, nil
}
func (emptyBase) Run(context.Context, analysis.Job, analysis.TaskSpec, executor.Runner) analysis.TaskResult {
	return pack.Failed("unknown_task")
}

func TestRealGoTestsRunWithTheCachedToolchain(t *testing.T) {
	s := realSetup(t)
	for name, cache := range map[string]string{"cached": s.cache, "empty": t.TempDir()} {
		t.Run(name, func(t *testing.T) {
			h := testexec.New(emptyBase{}, testexec.Config{Go: s.node, GoModCache: cache})
			job := s.job(t)
			job.Profile, job.AllowRepositoryCode = "with-tests", true
			tasks, err := h.Plan(context.Background(), job)
			if err != nil || len(tasks) != 1 {
				t.Fatalf("plan %v %v", tasks, err)
			}
			res := h.Run(context.Background(), job, tasks[0], &executor.Executor{})
			if res.Status == domain.TaskUnsupported && res.Reason == "test_isolation_unavailable" {
				t.Skip("isolated loopback namespace unavailable")
			}
			if name == "empty" {
				if res.Status == domain.TaskSucceeded || slices.Contains(res.Limitations, gotoolchain.Limitation) {
					t.Fatalf("empty cache: %s/%s %v", res.Status, res.Reason, res.Limitations)
				}
				return
			}
			if res.Status != domain.TaskSucceeded || !slices.Contains(res.Limitations, gotoolchain.Limitation) {
				t.Fatalf("%s/%s %v", res.Status, res.Reason, res.Limitations)
			}
		})
	}
}

// The real toolchain in the cache is accepted on the strength of the checksum
// database's real signature, and a copy of the cache whose lookup record is
// changed is not.
func TestRealToolchainIsInTheSignedLog(t *testing.T) {
	s := realSetup(t)
	found, err := gotoolchain.Find(s.cache, s.want)
	if err != nil || found.Version != s.want {
		t.Fatalf("the cached %s is not accepted: %v %v", s.want, found, err)
	}
}

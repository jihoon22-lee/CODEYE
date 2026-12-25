package testexec

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/pack/packtest"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/testexec/faildoc"
	"github.com/jihoon22-lee/CODEYE/internal/worker/testexec/resultdoc"
)

// A real Go module in a private copy. In the optional long run four packages
// each take over seven and a half minutes. All executions use the native
// runner and the normal isolation checks, including the interrupted one.
func TestGoPackagesKeepCompletedResults(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("needs Linux test isolation")
	}
	long := os.Getenv("CODEYE_LONG_TESTS") == "1"
	files := map[string]string{"go.mod": "module example.test/partition\n\ngo 1.22\n"}
	for i := 1; i <= 6; i++ {
		delay := 0
		if long && i > 2 {
			delay = 455
		}
		if i == 2 {
			delay = 600
		}
		files[fmt.Sprintf("unit%d/unit_test.go", i)] = fmt.Sprintf("package unit%d\nimport (\"testing\";\"time\")\nfunc TestPart%d(t *testing.T) { time.Sleep(%d*time.Second); if %d==6 { t.Fatal(\"sample failure\") } }\n", i, i, delay, i)
	}
	fx := packtest.NewFixture(t, "", files, domain.Scope{Kind: "full"})
	job := fx.Job
	job.AllowRepositoryCode = true
	job.RunID, job.AttemptID = domain.NewID(), domain.NewID()
	before := packtest.TreeHash(t, job.Snapshot.SnapshotDir)
	h := New(nil, Config{Go: filepath.Join(runtime.GOROOT(), "bin", "go")})
	plan, err := plans(job)
	if err != nil || len(plan) != 6 {
		t.Fatalf("plans %v, %v", plan, err)
	}
	actual := &executor.Executor{}
	start := time.Now()
	var passed, failed, unfinished int
	for i, p := range plan {
		part := time.Now()
		key := p.spec.Key
		if key != fmt.Sprintf("test.go.p%02d", i+1) {
			t.Fatalf("unexpected task %s", key)
		}
		runner := fakeGoTestRunner(func(ctx context.Context, spec executor.Spec) executor.Result {
			if i == 1 && slices.Contains(spec.Args, "-json") && slices.Contains(spec.Args, "test") {
				// Exercise the executor's actual timeout and process cleanup,
				// without adding ten more minutes to every run of this test.
				spec.Timeout = 2 * time.Second
			}
			return actual.Run(ctx, spec)
		})
		result := h.Run(t.Context(), job, p.spec, runner)
		if result.Status == domain.TaskUnsupported && result.Reason == isolationUnavailable {
			assertNoTestRun(t, result)
			if long {
				t.Fatal("long test requested without isolation")
			}
			t.Skip("isolated loopback namespace unavailable")
		}
		if len(result.Executions) == 0 {
			t.Fatalf("no executions for %s: %s %s", key, result.Status, result.Reason)
		}
		last := result.Executions[len(result.Executions)-1]
		if last.Name != runName || last.Result.Cleanup != executor.CleanupConfirmed {
			t.Fatalf("%s ended at %s, %s: %s %s", key, last.Name, last.Result.Cleanup, result.Status, result.Reason)
		}
		var cases resultdoc.Counts
		hasFailure := false
		for _, a := range result.Artifacts {
			if a.MediaType == faildoc.MediaType {
				hasFailure = true
			}
			if a.MediaType != resultdoc.MediaType {
				continue
			}
			body, err := os.ReadFile(a.Path)
			if err != nil {
				t.Fatal(err)
			}
			doc, err := resultdoc.Decode(body, resultdoc.Expect{RunID: job.RunID, AttemptID: job.AttemptID, Snapshot: job.Snapshot.Digest, TaskKey: key, StdoutSHA256: domain.Digest(last.Result.Stdout.Data), StderrSHA256: domain.Digest(last.Result.Stderr.Data)})
			if err != nil {
				t.Fatalf("%s: %v", key, err)
			}
			cases = doc.Counts
		}
		line, _ := json.Marshal(map[string]any{"task": key, "duration": time.Since(part).Seconds(), "elapsed": time.Since(start).Seconds(), "status": result.Status, "reason": result.Reason, "cases": cases, "cleanup": last.Result.Cleanup})
		t.Logf("MEASURE %s", line)
		switch i {
		case 1:
			if result.Status != domain.TaskTimedOut || cases.Total() != 0 {
				t.Fatalf("timeout: %s", line)
			}
			unfinished++
		case 5:
			if result.Status != domain.TaskFailed || cases.Failed != 1 || !hasFailure {
				t.Fatalf("failure: %s, located %t", line, hasFailure)
			}
			failed++
		default:
			if result.Status != domain.TaskSucceeded || cases.Passed != 1 {
				t.Fatalf("%s: %s %s", line, last.Result.Stdout.Data, last.Result.Stderr.Data)
			}
			passed++
		}
	}
	if passed != 4 || unfinished != 1 || failed != 1 || before != packtest.TreeHash(t, job.Snapshot.SnapshotDir) {
		t.Fatal("lost a result or changed the snapshot")
	}
	if long && time.Since(start) < 30*time.Minute {
		t.Fatal("long suite did not actually run for 30 minutes")
	}
}

func TestGoPackageBuildConstraintsKeepWildcard(t *testing.T) {
	for _, tc := range []struct {
		name, path, body string
		parts            int
	}{
		{"root files", "app.go", "package a", 4},
		{"conditional parent", "app.go", "//go:build integration\n\npackage a", 1},
		{"platform parent", "app_windows.go", "package a", 1},
		{"conditional leaf", "unit1/unit_test.go", "//go:build other\n\npackage x", 1},
		{"cgo parent", "app.go", "package a\nimport \"C\"", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			files := map[string]string{"go.mod": "module example.test/condition\n\ngo 1.22\n"}
			for i := 1; i <= 4; i++ {
				files[fmt.Sprintf("unit%d/unit_test.go", i)] = "package x"
			}
			files[tc.path] = tc.body
			fx := packtest.NewFixture(t, "", files, domain.Scope{Kind: "full"})
			got, err := plans(fx.Job)
			if err != nil || len(got) != tc.parts || tc.parts == 1 && (got[0].spec.Key != "test.go" || !slices.Equal(got[0].args, []string{"./..."})) {
				t.Fatalf("plan %+v, err %v", got, err)
			}
		})
	}
}

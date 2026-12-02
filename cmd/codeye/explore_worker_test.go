package main

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/instance"
	"github.com/jihoon22-lee/CODEYE/internal/worker/explore"
	"github.com/jihoon22-lee/CODEYE/internal/worker/review"
	"github.com/jihoon22-lee/CODEYE/internal/workerproto"
)

// TC-437: the worker's review caller explores exactly as the attempt's model
// configuration says, through the review package's own interface: with the
// agent's --model-explore flags (the hello) and with agent.model.explore of
// the service configuration, which a later attempt reads again. An attempt
// the caller did not prepare does not explore.
func TestWorkerExploresAsTheAttemptConfigures(t *testing.T) {
	type want struct{ investigate, verify, documents bool }
	check := func(t *testing.T, c review.Caller, scratch string, w want, budget explore.Budget) {
		t.Helper()
		for role, on := range map[string]bool{"investigate": w.investigate, "verify": w.verify, "documents": w.documents} {
			got, b := c.Exploration(scratch, role)
			if got != on {
				t.Errorf("%s in %s: explores %v, want %v", role, filepath.Base(scratch), got, on)
			}
			if got && b != budget {
				t.Errorf("%s: budget %+v, want %+v", role, b, budget)
			}
		}
	}
	off := false
	t.Run("agent flags", func(t *testing.T) {
		root := t.TempDir()
		h := &workerproto.Hello{ModelExecutable: filepath.Join(root, "opencode"), ModelName: "codeye-gateway/claude-sonnet-5-5",
			ModelRelayFile: filepath.Join(root, "relay.json"), ModelExplore: true,
			ModelExploreBudget: &workerproto.ExploreBudget{ToolCalls: 6},
			ModelRoles:         map[string]workerproto.ModelRole{"verify": {Explore: &off}}}
		worker := &instanceModelCaller{static: workerModel(h)}
		first := filepath.Join(root, "first")
		check(t, worker, first, want{}, explore.Budget{})
		worker.prepareAttempt(first)
		check(t, worker, first, want{investigate: true}, explore.Budget{ToolCalls: 6}.Resolved())
		check(t, worker, filepath.Join(root, "other"), want{}, explore.Budget{})
		plain := &instanceModelCaller{static: workerModel(&workerproto.Hello{ModelExecutable: h.ModelExecutable, ModelName: h.ModelName, ModelRelayFile: h.ModelRelayFile})}
		plain.prepareAttempt(first)
		check(t, plain, first, want{}, explore.Budget{})
	})
	t.Run("service configuration", func(t *testing.T) {
		root := t.TempDir()
		state, service := filepath.Join(root, "state"), filepath.Join(root, "service.json")
		write := func(explore string) {
			t.Helper()
			body := fmt.Sprintf(`{"schema_version":"0.1","database":{"mode":"external"},"agent":{"model":{"opencode":%q,"name":"codeye-gateway/claude-sonnet-5-5","relay_file":%q%s}}}`,
				filepath.Join(root, "opencode"), filepath.Join(root, "relay.json"), explore)
			if err := os.WriteFile(service, []byte(body), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		write(`,"explore":true,"explore_budget":{"bytes":32768}`)
		worker := &instanceModelCaller{settings: localModelSettings(service, state, instance.ModelEnv{})}
		first, next := filepath.Join(root, "first"), filepath.Join(root, "next")
		worker.prepareAttempt(first)
		check(t, worker, first, want{investigate: true, verify: true}, explore.Budget{Bytes: 32768}.Resolved())
		write(``)
		worker.prepareAttempt(first)
		check(t, worker, first, want{investigate: true, verify: true}, explore.Budget{Bytes: 32768}.Resolved())
		worker.prepareAttempt(next)
		check(t, worker, next, want{}, explore.Budget{})
		check(t, worker, first, want{}, explore.Budget{})
	})
}

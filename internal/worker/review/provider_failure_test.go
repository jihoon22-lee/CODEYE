package review

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/discovery"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/opencode"
	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
)

// deadProvider is a fake OpenCode 2.x whose provider answers every request
// with HTTP 530: each model run prints OpenCode's retry notices of the
// first 31 seconds (stamped on OpenCode's clock), then waits in silence
// until the call is ended.
type deadProvider struct{ runs atomic.Int32 }

func (d *deadProvider) Run(ctx context.Context, s executor.Spec) executor.Result {
	code := 0
	if reflect.DeepEqual(s.Args, []string{"--version"}) {
		return executor.Result{Status: executor.StatusExited, ExitCode: &code, Cleanup: executor.CleanupConfirmed, Stdout: executor.Stream{Data: []byte("opencode v2.4.5\n")}}
	}
	d.runs.Add(1)
	var out strings.Builder
	out.WriteString(`{"type":"step_start","sessionID":"s","part":{"sessionID":"s","messageID":"m","type":"step-start"}}` + "\n")
	for attempt := 2; attempt <= 3; attempt++ {
		stamp := time.Now().Add(time.Duration(attempt-2) * 31 * time.Second)
		line, _ := json.Marshal(map[string]any{"type": "retry", "timestamp": stamp.UnixMilli(), "sessionID": "s", "messageID": "m", "attempt": attempt, "nextRetryAt": stamp.Add(2 * time.Second).UnixMilli(),
			"error": map[string]any{"type": "provider.internal", "status": 530, "message": "Provider request failed with HTTP 530"}})
		out.Write(line)
		out.WriteByte('\n')
	}
	if s.OnStdout != nil {
		s.OnStdout([]byte(out.String()))
	}
	<-ctx.Done()
	return executor.Result{Status: executor.StatusCancelled, Reason: "context_cancelled", Cleanup: executor.CleanupConfirmed, Stdout: executor.Stream{Data: []byte(out.String())}}
}

// A provider that keeps failing costs the attempt one call: the first call
// ends at OpenCode's second retry notice with the provider's status, every
// later review call of the attempt ends at once with the same reason and
// is recorded as not sent, and the static analysis runs as before.
func TestProviderFailureEndsTheAttemptsLaterCallsEarly(t *testing.T) {
	j := modulesJob(t, nil)
	cfg := opencode.Config{Executable: filepath.Join(t.TempDir(), "opencode"), Model: "opencode/fixture", Timeout: 10 * time.Minute}
	h, err := discovery.Wrap(Handler{Static: vetStub{obs: gatewayObservation}, Caller: cfg}, discovery.Config{Observer: discovery.StaticObserver{Versions: map[string]string{"go": "1.27.4"}}})
	if err != nil {
		t.Fatal(err)
	}
	ctx := WithAttemptSourceIndex(t.Context(), j)
	plan, err := h.Plan(ctx, j)
	if err != nil {
		t.Fatal(err)
	}
	provider := &deadProvider{}
	begin := time.Now()
	results := map[string]analysis.TaskResult{}
	for _, task := range plan {
		results[task.Key] = h.Run(ctx, j, task, provider)
	}
	if provider.runs.Load() != 1 || time.Since(begin) > time.Minute {
		t.Fatalf("%d model runs in %s", provider.runs.Load(), time.Since(begin))
	}
	if r := results["go-vet"]; r.Status != domain.TaskSucceeded {
		t.Fatalf("static analysis %+v", r)
	}
	sent, held := 0, 0
	for key, r := range results {
		if !strings.HasPrefix(key, "review.") || key == record.TaskScope || r.Status == domain.TaskSkippedPolicy || r.Status == domain.TaskUnsupported {
			continue
		}
		name := strings.TrimPrefix(key, "review.")
		if _, err := os.Stat(recordPath(j, name)); errors.Is(err, fs.ErrNotExist) {
			continue
		}
		rec := readRecord(t, j, name)
		for _, c := range rec.Calls {
			if c.Outcome != "model_unavailable" || c.ProviderStatus != 530 || c.ProviderError != "provider.internal" {
				t.Fatalf("%s call %+v", key, c)
			}
			if c.ProviderEarlier {
				held++
				if c.RequestDigest != "" || c.RequestBytes != 0 || c.Version != "" || c.Usage != nil {
					t.Fatalf("%s: a held call claims a request %+v", key, c)
				}
			} else {
				sent++
			}
		}
		if r.Status != domain.TaskFailed || r.Reason != "model_unavailable" {
			t.Fatalf("%s %+v", key, r)
		}
	}
	t.Logf("calls sent %d, not sent %d", sent, held)
	if sent != 1 || held == 0 {
		t.Fatalf("sent %d, held %d", sent, held)
	}
}

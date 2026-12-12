//go:build linux

package run

import (
	"context"
	"encoding/json"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/workerproto"
)

// uncertainRunner runs the process for real, then reports its cleanup as
// uncertain with note, as the executor does when it cannot confirm the end.
type uncertainRunner struct{ note string }

func (u uncertainRunner) Run(ctx context.Context, spec executor.Spec) executor.Result {
	res := (&executor.Executor{}).Run(ctx, spec)
	res.Cleanup, res.CleanupNote = executor.CleanupUncertain, u.note
	return res
}

// TC-1174: the worker passes the executor's cleanup notes on in the
// process-ended report and in the result manifest's execution; the manifest
// keeps only codes of the closed set, the task that ran is not a success and
// the attempt ends uncertain.
func TestUncertainCleanupNotesReachProcessEndAndManifest(t *testing.T) {
	e := newEnv(t)
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	done := make(chan int, 1)
	h := &testHandler{script: "echo ok"}
	go func() {
		code := Main(context.Background(), Config{In: inR, Out: outW, Runner: uncertainRunner{note: "escaped_descendant_alive,not_a_code"},
			Handlers: func(context.Context, *workerproto.Hello, executor.Runner) ([]analysis.Handler, []string, error) {
				return []analysis.Handler{h}, nil, nil
			}})
		outW.Close()
		done <- code
	}()
	fa := &fakeAgent{t: t, started: make(chan *workerproto.ProcessStarted, 8), complete: make(chan *workerproto.Complete, 1), ready: make(chan *workerproto.Ready, 1), artifacts: map[string][]byte{}, roles: map[string]string{}, media: map[string]string{}, serverIDs: map[string]string{}}
	fa.conn = workerproto.NewConn(outR, inW)
	fa.conn.Start()
	go fa.loop()
	fa.hello(e)
	if err := fa.conn.Send(localJob(e)); err != nil {
		t.Fatal(err)
	}
	c := waitComplete(t, fa)
	if c.CleanupState != "uncertain" || c.ResultManifestClientArtifact == nil {
		t.Fatalf("complete %+v", c)
	}
	var ended []*workerproto.ProcessEnded
	fa.mu.Lock()
	for _, m := range fa.msgs {
		if v, ok := m.(*workerproto.ProcessEnded); ok {
			ended = append(ended, v)
		}
	}
	manifest := fa.artifacts[*c.ResultManifestClientArtifact]
	fa.mu.Unlock()
	if len(ended) != 1 || ended[0].Cleanup != "uncertain" || !slices.Equal(ended[0].CleanupNotes, []string{"escaped_descendant_alive", "not_a_code"}) {
		t.Fatalf("process ended %+v", ended)
	}
	var m analysis.ResultManifest
	if err := json.Unmarshal(manifest, &m); err != nil {
		t.Fatal(err)
	}
	if err := m.Validate(); err != nil {
		t.Fatalf("manifest invalid: %v", err)
	}
	ex := m.Tasks[0].Executions
	if m.CleanupState != "uncertain" || m.Tasks[0].Status == "succeeded" || len(ex) != 1 || !slices.Equal(ex[0].CleanupNotes, []string{"escaped_descendant_alive"}) {
		t.Fatalf("manifest %s", manifest)
	}
	if !strings.Contains(string(manifest), `"cleanup_notes":["escaped_descendant_alive"]`) {
		t.Fatalf("manifest field %s", manifest)
	}
	inW.Close()
	<-done
}

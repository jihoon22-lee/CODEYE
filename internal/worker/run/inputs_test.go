//go:build linux

package run

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/nodeproto"
	"github.com/jihoon22-lee/CODEYE/internal/workerproto"
)

// Analysis inputs on the worker (A97, TC-495).

func staticEnvironment(string) (json.RawMessage, error) {
	return json.RawMessage(`{"worker_build":"test","versions":{"go vet":"go1.27.4"}}`), nil
}

func (fa *fakeAgent) inputsPayloads() []nodeproto.InputsIdentifiedPayload {
	fa.mu.Lock()
	defer fa.mu.Unlock()
	var out []nodeproto.InputsIdentifiedPayload
	for _, m := range fa.msgs {
		if v, ok := m.(*workerproto.Event); ok && v.Kind == nodeproto.EventInputsIdentified {
			var p nodeproto.InputsIdentifiedPayload
			if err := json.Unmarshal(v.Payload, &p); err != nil {
				fa.t.Fatal(err)
			}
			out = append(out, p)
		}
	}
	return out
}

// TC-495: after acquiring the source the worker reports its inputs before
// fixing the snapshot. A skip answer ends the attempt skipped without a
// snapshot, task or artifact and removes the fresh copy; an answer from a
// controller that predates the event, or no environment facts at all,
// analyses as before. Two acquisitions of the same folder report the same
// digests.
func TestTC495WorkerReportsInputsAndSkips(t *testing.T) {
	e := newEnv(t)
	fa, in, done, _ := startWorkerWith(t, &testHandler{script: "true"}, staticEnvironment)
	fa.inputs = nodeproto.InputsSkip
	fa.hello(e)
	if err := fa.conn.Send(localJob(e)); err != nil {
		t.Fatal(err)
	}
	c := waitComplete(t, fa)
	if c.Outcome != nodeproto.OutcomeSkipped || c.Reason == nil || *c.Reason != nodeproto.ReasonInputsUnchanged || c.CleanupState != "confirmed" || c.ResultManifestClientArtifact != nil {
		t.Fatalf("complete %+v", c)
	}
	want := "intent:source_acquire_started,intent:source_acquire_done,event:inputs_identified,complete"
	if got := strings.Join(fa.kinds(), ","); got != want {
		t.Fatalf("sequence\n got %s\nwant %s", got, want)
	}
	if entries, _ := os.ReadDir(e.data); len(entries) != 0 {
		t.Fatalf("the skipped acquisition is not kept: %v", entries)
	}
	first := fa.inputsPayloads()
	in.Close()
	<-done

	// The same folder again, answered by an older controller: it analyses.
	fa, in, done, _ = startWorkerWith(t, &testHandler{script: "true"}, staticEnvironment)
	fa.inputs = "invalid"
	fa.hello(e)
	if err := fa.conn.Send(localJob(e)); err != nil {
		t.Fatal(err)
	}
	if c := waitComplete(t, fa); c.Outcome != "succeeded" {
		t.Fatalf("an unanswered report analyses: %+v", c)
	}
	if got := strings.Join(fa.kinds(), ","); !strings.HasPrefix(got, "intent:source_acquire_started,intent:source_acquire_done,event:inputs_identified,artifact:source_manifest,event:snapshot_fixed") {
		t.Fatalf("sequence %s", got)
	}
	second := fa.inputsPayloads()
	if len(first) != 1 || len(second) != 1 || first[0] != second[0] {
		t.Fatalf("same folder, same job, same node: %+v %+v", first, second)
	}
	in.Close()
	<-done

	// A changed file is a new source digest.
	if err := os.WriteFile(e.src+"/main.go", []byte("package main\n\nfunc main() {}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	fa, in, done, _ = startWorkerWith(t, &testHandler{script: "true"}, staticEnvironment)
	fa.inputs = nodeproto.InputsAnalyse
	fa.hello(e)
	if err := fa.conn.Send(localJob(e)); err != nil {
		t.Fatal(err)
	}
	waitComplete(t, fa)
	third := fa.inputsPayloads()
	if len(third) != 1 || third[0].SourceDigest == first[0].SourceDigest || third[0].EnvironmentDigest != first[0].EnvironmentDigest {
		t.Fatalf("changed file: %+v %+v", first, third)
	}
	in.Close()
	<-done

	// Without environment facts nothing is reported.
	fa, in, done, _ = startWorker(t, &testHandler{script: "true"})
	fa.hello(e)
	if err := fa.conn.Send(localJob(e)); err != nil {
		t.Fatal(err)
	}
	if c := waitComplete(t, fa); c.Outcome != "succeeded" || len(fa.inputsPayloads()) != 0 {
		t.Fatalf("no facts: %+v %v", c, fa.kinds())
	}
	in.Close()
	<-done
}

// The environment digest covers the job's analysis choices.
func TestEnvironmentDigestCoversJobChoices(t *testing.T) {
	e := newEnv(t)
	env, _ := staticEnvironment("")
	base := localJob(e)
	d0, err := environmentDigest(env, base, nil)
	if err != nil {
		t.Fatal(err)
	}
	other := localJob(e)
	if d, _ := environmentDigest(env, other, nil); d != d0 {
		t.Fatal("attempt and run identities must not enter the digest")
	}
	for name, change := range map[string]func(j *workerproto.Job){
		"scope":        func(j *workerproto.Job) { j.Scope = json.RawMessage(`{"kind":"paths","paths":["a"]}`) },
		"model review": func(j *workerproto.Job) { j.AllowModelReview = true },
		"withheld":     func(j *workerproto.Job) { j.ModelReviewWithheld = true },
		"build code":   func(j *workerproto.Job) { j.AllowRepositoryCode = true },
		"fetch":        func(j *workerproto.Job) { j.AllowDependencyFetch = true },
		"profile":      func(j *workerproto.Job) { j.Profile = "with-tests" },
		"branch":       func(j *workerproto.Job) { j.Source.Branch = "release" },
	} {
		j := localJob(e)
		change(j)
		if d, _ := environmentDigest(env, j, nil); d == d0 {
			t.Errorf("%s does not change the digest", name)
		}
	}
	if d, _ := environmentDigest(json.RawMessage(`{"worker_build":"other"}`), base, nil); d == d0 {
		t.Error("node facts do not change the digest")
	}
	if _, err := environmentDigest(nil, base, nil); err == nil {
		t.Error("missing node facts must not produce a digest")
	}
}

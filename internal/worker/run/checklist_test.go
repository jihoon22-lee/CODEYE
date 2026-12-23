//go:build linux

package run

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/checklist"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
)

// planned keeps the job a handler was given.
type planned struct {
	*testHandler
	job analysis.Job
}

func (h *planned) Plan(ctx context.Context, job analysis.Job) ([]analysis.TaskSpec, error) {
	h.job = job
	return h.testHandler.Plan(ctx, job)
}

// TC-1731 and TC-1891: what the controller answers the snapshot with is what
// the handler starts from, over the worker's own pipe, at the largest size a
// revision has and with as much of the last analysis as fits beside it.
func TestSavedChecklistReachesTheHandler(t *testing.T) {
	saved := &checklist.Saved{Revision: 4, Complete: true, Compared: true, Changes: []checklist.FileChange{{Path: "main.go", Kind: checklist.FileChanged}}, MoreChanges: 2,
		Content: checklist.Content{Items: []checklist.Item{{ID: "sign-in", Kind: "feature", Name: "로그인", HowToCheck: strings.Repeat("가", 150<<10), Location: "main.go:1", Origin: checklist.ByUser}}}.Whole()}
	full, last := *saved, checklist.Earlier{RunID: "r", FinishedAt: "2026-12-22T03:00:00Z", Blockers: []checklist.Blocker{{ID: "mail", Title: "메일 서버", Reason: "없다"}}, Documents: &checklist.Documents{Status: "done"}}
	for i := range 60 {
		last.NotTried = append(last.NotTried, checklist.NotTried{Stage: "app", Reason: strings.Repeat("<", 2000), Checks: []checklist.Untried{{ID: fmt.Sprint(i), Name: "본다"}}})
	}
	full.Carry(last)
	if b, err := json.Marshal(full); err != nil || len(b) < checklist.MaxSavedBytes-20<<10 || full.Earlier.LeftOut == 0 {
		t.Fatalf("%d bytes, %d left out, %v", len(b), full.Earlier.LeftOut, err)
	}
	for _, want := range []*checklist.Saved{saved, &full, nil} {
		e := newEnv(t)
		h := &planned{testHandler: &testHandler{script: "true"}}
		fa, in, done, _ := startWorker(t, h)
		fa.saved = want
		fa.hello(e)
		if err := fa.conn.Send(localJob(e)); err != nil {
			t.Fatal(err)
		}
		if c := waitComplete(t, fa); c.Outcome != "succeeded" {
			t.Fatalf("complete %+v", c)
		}
		in.Close()
		<-done
		if !reflect.DeepEqual(h.job.Checklist, want) {
			t.Errorf("the handler got %+v, want %+v", h.job.Checklist, want)
		}
	}
}

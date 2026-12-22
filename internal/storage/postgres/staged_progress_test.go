package postgres

import (
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/nodeproto"
)

const stagedRun = `{"profile":"stages","source_policy":"latest_at_acquire","scope":{"kind":"full"}}`

// A staged run is taken only by a node that offers the profile, its tasks
// keep all thirteen stages, and both views show them in order; a run of
// another profile keeps the stages it had (TC-1692).
func TestStagedRunProgress(t *testing.T) {
	e := newStageEnv(t)
	n := e.enroll("a", e.root.ID)
	e.idle(n)
	r := e.enqueue("staged", stagedRun)
	want := []string{"source"}
	for _, s := range domain.TaskStages {
		want = append(want, string(s))
	}
	shown := func(run string) string {
		var keys []string
		for _, s := range e.runStages(run).Stages {
			keys = append(keys, s.Key)
		}
		return strings.Join(keys, ",")
	}
	if got := shown(r.ID); got != strings.Join(want, ",") {
		t.Fatalf("queued stages %s", got)
	}
	e.noClaim(n, n.workers[0], "k1")
	sqlExec(t, e.s, "UPDATE nodes SET capabilities=array_append(capabilities,$2::text) WHERE id=$1", n.id, nodeproto.AnalysisCapability(domain.ProfileStages))
	o, run := e.startRun(n, n.workers[0])
	var decls []taskDecl
	for _, s := range domain.TaskStages {
		decls = append(decls, taskDecl{"stage." + string(s), string(s)})
	}
	tasks := e.plan(n, o, true, decls...)
	e.move(n, o, tasks["stage.environment"], "running", "")
	if got := shown(run); got != strings.Join(want, ",") {
		t.Fatalf("running stages %s", got)
	}
	if s := stageOf(t, e.runStages(run).View, "environment"); s.State != "running" {
		t.Fatalf("environment %+v", s)
	}
	if s := stageOf(t, e.runStages(run).View, "load"); s.State != "waiting" || *s.Planned != 1 {
		t.Fatalf("load %+v", s)
	}
}

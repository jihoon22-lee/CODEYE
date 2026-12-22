//go:build codeye_fixture

// Package fixture is a TEST-ONLY analysis handler compiled only with
// -tags codeye_fixture. It exercises the worker/agent path with real
// processes; it performs no analysis and its results are not findings.
//
// Mode is the first line of "codeye-fixture-mode" at the snapshot root:
// succeed (default) | fail | partial | sleep | pause | unsupported |
// no_model; for pause the second line is the number of seconds to work.
// no_model leaves the gaps of a real analysis without a model, which the
// same inputs give again (A97, A244): each stage has a record that says no
// model is configured, and the fixture's own task is not required, because
// it writes no analysis record and a required one without it leaves
// analysis_artifact_missing. Every other mode records no stage. Linux only
// (/bin/sh). No network, no user-provided strings reach a shell.
package fixture

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/guide"
	"github.com/jihoon22-lee/CODEYE/internal/nodeproto"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/stages/stagedoc"
)

// ModeFile is read from the snapshot root.
const ModeFile = "codeye-fixture-mode"

// noModel is the mode that records the stages.
const noModel = "no_model"

type handler struct{}

// New returns the fixture handler. It takes the place of the staged analysis,
// the one capability a worker offers.
func New() analysis.Handler { return handler{} }

func (handler) Info() analysis.HandlerInfo {
	return analysis.HandlerInfo{Name: "codeye-fixture", Version: "1", Capability: nodeproto.AnalysisCapability(domain.ProfileStages)}
}

func mode(job analysis.Job) string {
	b, err := os.ReadFile(filepath.Join(job.Snapshot.SnapshotDir, ModeFile))
	if err != nil {
		return "succeed"
	}
	m := strings.TrimSpace(strings.SplitN(string(b), "\n", 2)[0])
	switch m {
	case "succeed", "fail", "partial", "sleep", "pause", "unsupported", noModel:
		return m
	}
	return "succeed"
}

// pauseSeconds is the second line of the mode file for "pause" (1..600,
// default 15). Only the parsed integer reaches the shell script.
func pauseSeconds(job analysis.Job) int {
	b, err := os.ReadFile(filepath.Join(job.Snapshot.SnapshotDir, ModeFile))
	if err != nil {
		return 15
	}
	lines := strings.SplitN(string(b), "\n", 3)
	if len(lines) < 2 {
		return 15
	}
	n, err := strconv.Atoi(strings.TrimSpace(lines[1]))
	if err != nil || n < 1 || n > 600 {
		return 15
	}
	return n
}

func (handler) Plan(_ context.Context, job analysis.Job) ([]analysis.TaskSpec, error) {
	// The fixture's shell tasks stand in for tool runs (display stage only).
	tasks := []analysis.TaskSpec{{Key: "fixture.scan", Required: mode(job) != noModel, Title: "fixture scan", Stage: domain.StageStaticAnalysis}}
	if mode(job) == "partial" {
		tasks = append(tasks, analysis.TaskSpec{Key: "fixture.extra", Required: true, Title: "fixture extra", Stage: domain.StageStaticAnalysis})
	}
	if mode(job) == noModel {
		p, err := guide.Default()
		if err != nil {
			return nil, err
		}
		for _, s := range p.Stages {
			tasks = append(tasks, analysis.TaskSpec{Key: stagedoc.TaskPrefix + s.ID, Required: true, Title: s.Title, Stage: domain.Stage(s.ID)})
		}
	}
	return tasks, nil
}

// withoutModel records a stage as one no model was configured for.
func withoutModel(job analysis.Job, task analysis.TaskSpec) analysis.TaskResult {
	failed := analysis.TaskResult{Status: domain.TaskFailed, Reason: "handler_error"}
	p, err := guide.Default()
	if err != nil {
		return failed
	}
	order := slices.IndexFunc(p.Stages, func(s guide.Stage) bool { return string(task.Stage) == s.ID })
	now := time.Now().UTC()
	b, err := stagedoc.Encode(stagedoc.Document{RunID: job.RunID, AttemptID: job.AttemptID, Snapshot: job.Snapshot.Digest, TaskKey: task.Key, Stage: string(task.Stage), Title: task.Title, Order: order + 1,
		GuideSHA256: p.SHA256, Result: json.RawMessage(`{"status":"not_done","reason":"fixture: no model","unblock":"fixture"}`), Why: "model_not_configured", Condition: "model_not_configured", StartedAt: now, EndedAt: now})
	if err != nil {
		return failed
	}
	path := filepath.Join(job.Scratch, "exec", task.Key, "stage.json")
	if os.MkdirAll(filepath.Dir(path), 0700) != nil || os.WriteFile(path, b, 0600) != nil {
		return failed
	}
	return analysis.TaskResult{Status: domain.TaskUnsupported, Reason: "model_not_configured", Artifacts: []analysis.ArtifactFile{{Path: path, Role: "other", MediaType: stagedoc.MediaType}}}
}

func (handler) Run(ctx context.Context, job analysis.Job, task analysis.TaskSpec, runner executor.Runner) analysis.TaskResult {
	m := mode(job)
	if m == noModel && strings.HasPrefix(task.Key, stagedoc.TaskPrefix) {
		return withoutModel(job, task)
	}
	if m == "unsupported" || runtime.GOOS != "linux" {
		return analysis.TaskResult{Status: domain.TaskUnsupported, Reason: "analysis_unsupported", Limitations: []string{"fixture_mode_unsupported"}}
	}
	script := `find . -type f | wc -l`
	switch {
	case m == "fail", m == "partial" && task.Key == "fixture.extra":
		script = `echo fixture failure >&2; exit 3`
	case m == "sleep":
		// Background grandchild + foreground child: cancel must clean both.
		script = `sleep 300 & sleep 300; wait`
	case m == "pause":
		// Finite work that outlasts a few heartbeats, then succeeds.
		script = "sleep " + strconv.Itoa(pauseSeconds(job)) + "; find . -type f | wc -l"
	}
	spec := executor.Spec{
		Executable:    "/bin/sh",
		Args:          []string{"-c", script},
		WorkspaceRoot: job.Snapshot.WorkspaceDir,
		Dir:           job.Snapshot.WorkspaceDir,
		Env:           map[string]string{"PATH": "/usr/bin:/bin", "LANG": "C.UTF-8"},
		Timeout:       10 * time.Minute,
	}
	res := runner.Run(ctx, spec)
	ex, err := analysis.WriteExecution(filepath.Join(job.Scratch, "exec", task.Key), "sh", res)
	out := analysis.TaskResult{Status: domain.TaskFailed, Reason: "handler_error"}
	if err == nil {
		out.Executions = []analysis.Execution{ex}
	}
	switch {
	case res.Status == executor.StatusCancelled:
		out.Status, out.Reason = domain.TaskCancelled, "cancelled"
		return out
	case res.Status == executor.StatusTimedOut:
		out.Status, out.Reason = domain.TaskTimedOut, "timed_out"
		return out
	case res.Status != executor.StatusExited || res.ExitCode == nil || *res.ExitCode != 0 || err != nil:
		return out
	}
	n, perr := strconv.Atoi(strings.TrimSpace(string(bytes.TrimSpace(res.Stdout.Data))))
	if perr != nil || res.Stdout.Truncated {
		return out
	}
	obs, _ := json.Marshal(map[string]any{"schema_version": "fixture-0", "file_count": n, "note": "fixture handler; not an analysis result"})
	path := filepath.Join(job.Scratch, "exec", task.Key, "observations.json")
	if os.WriteFile(path, obs, 0600) != nil {
		return out
	}
	out.Status, out.Reason = domain.TaskSucceeded, ""
	out.Artifacts = []analysis.ArtifactFile{{Path: path, Role: "observations", MediaType: "application/json"}}
	return out
}

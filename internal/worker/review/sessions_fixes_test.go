package review

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/explore"
	"github.com/jihoon22-lee/CODEYE/internal/worker/opencode"
	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
	"github.com/jihoon22-lee/CODEYE/internal/worker/source"
)

// filesJob is a job over a snapshot of the given files only.
func filesJob(t *testing.T, files map[string]string) analysis.Job {
	t.Helper()
	root := t.TempDir()
	for name, body := range files {
		writeFile(t, root, name, body)
	}
	s, err := source.AcquireLocal(t.Context(), root, ".", t.TempDir(), source.DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	return analysis.Job{RunID: domain.NewID(), AttemptID: domain.NewID(), Epoch: 1, Profile: "deep-review", Snapshot: s, Scratch: t.TempDir(), Scope: domain.Scope{Kind: "full"}, AllowModelReview: true}
}

func goFile(pkg string, lines int) string {
	return "package " + pkg + "\n" + strings.Repeat("var _ = 1\n", lines)
}

func layoutOf(t *testing.T, j analysis.Job) sessionLayoutDoc {
	t.Helper()
	doc, err := sessionLayout(t.Context(), j.ReviewView(), record.DefaultSecondary)
	if err != nil {
		t.Fatal(err)
	}
	return doc
}

// TC-1546: a starting area the record cannot hold (credential-shaped) is
// never planned, so the session's record is written and keeps its findings.
func TestSessionAreasAreScreened(t *testing.T) {
	secretDir := "sk-" + "abcdefghijklmnop"
	j := filesJob(t, map[string]string{secretDir + "/main.go": goFile("main", 400), "app/run.go": goFile("app", 10)})
	if !slices.ContainsFunc(j.Snapshot.Manifest.Entries, func(e source.Entry) bool { return e.Path == secretDir+"/main.go" }) {
		t.Skip("the snapshot leaves the file out; nothing to screen")
	}
	doc := layoutOf(t, j)
	for _, p := range doc.sessions {
		for _, a := range p.areas {
			if !record.ValidSessionArea(a) {
				t.Fatalf("area %q planned", a)
			}
		}
	}
	c := &sessionCaller{t: t, choice: directChoice, script: [][]sessionStep{{func(tool func(string, any) string, _ opencode.Message) opencode.Reply {
		tool(explore.ToolRead, map[string]any{"path": "app/run.go", "start_line": 1, "end_line": 5})
		tool(explore.ToolSubmit, map[string]any{"title": "Unused var", "claim": "The var is unused.", "reason": "nothing reads it", "category": "maintainability",
			"severity": "low", "locations": []any{map[string]any{"path": "app/run.go", "start_line": 2, "end_line": 2}}})
		return answered("끝")
	}}}}
	h := Handler{Static: vetStub{}, Caller: c}
	s := &roleStage{h: h, ctx: t.Context(), j: j.ReviewView(), full: &j, task: "review.session.d01", role: record.StageSession, screen: screenSecrets(t.Context(), h.Static, j)}
	if r := s.sessionTask("d01"); r.Status != domain.TaskSucceeded {
		t.Fatalf("status %s %s", r.Status, r.Reason)
	}
	if rec := readSession(t, j, "d01"); len(rec.Session.Findings) != 1 || len(rec.Session.Candidates) != 1 {
		t.Fatalf("session %+v", rec.Session)
	}
}

// TC-1546: areas that collapse at two levels go deeper until the plain
// sessions start apart; no more than two plain sessions share their areas,
// and with fewer areas than that, fewer are planned and the record says so.
func TestSessionAreasStayDistinct(t *testing.T) {
	j := filesJob(t, map[string]string{
		"src/main/java/a/A.go": goFile("a", 300), "src/main/java/b/B.go": goFile("b", 200), "src/main/java/c/C.go": goFile("c", 100),
	})
	doc := layoutOf(t, j)
	if doc.plain != 2 || len(doc.sessions) != 2 || slices.Equal(doc.sessions[0].areas, doc.sessions[1].areas) {
		t.Fatalf("layout %+v", doc)
	}
	if a := doc.sessions[0].areas[0]; a != "src/main/java/a" {
		t.Fatalf("first area %q", a)
	}
	pair := layoutOf(t, filesJob(t, map[string]string{"main.go": goFile("main", 50), "util.go": goFile("main", 50)}))
	if pair.plainWanted != 2 || pair.plain != 2 || !slices.Equal(pair.sessions[0].areas, pair.sessions[1].areas) {
		t.Fatalf("one area, two sessions: %+v", pair)
	}
	one := filesJob(t, map[string]string{"a.go": goFile("main", 30000), "b.go": goFile("main", 30000), "c.go": goFile("main", 30000)})
	doc = layoutOf(t, one)
	if doc.plainWanted != 3 || doc.plain != 2 || len(doc.sessions) != 2 {
		t.Fatalf("one area, three wanted: %+v", doc)
	}
	c := &sessionCaller{t: t, choice: directChoice, script: [][]sessionStep{{func(tool func(string, any) string, _ opencode.Message) opencode.Reply {
		tool(explore.ToolList, map[string]any{"path": "."})
		return answered("결함 없음")
	}}}}
	h := Handler{Static: vetStub{}, Caller: c}
	s := &roleStage{h: h, ctx: t.Context(), j: one.ReviewView(), full: &one, task: "review.session.d01", role: record.StageSession, screen: screenSecrets(t.Context(), h.Static, one)}
	s.sessionTask("d01")
	rec := readSession(t, one, "d01")
	if rec.Session.PlainWanted != 3 || rec.Session.PlainPlanned != 2 || !slices.Contains(rec.Limitations, record.LimSessionAreasFewer) {
		t.Fatalf("record %+v %v", rec.Session, rec.Limitations)
	}
}

// TC-1547: a session whose tools served no line of code fails with its own
// reason, completed or time-limited, also when it only listed or its only
// read was refused; and a final-text item whose citation the session's tools
// never served is no candidate.
func TestSessionWithoutToolUseFails(t *testing.T) {
	text := "## 1. Forward retries once too often\n근거: gateway.go:10-14\n"
	bare := func(func(string, any) string, opencode.Message) opencode.Reply { return answered(text) }
	timeout := func(func(string, any) string, opencode.Message) opencode.Reply {
		return opencode.Reply{Reason: "model_timeout"}
	}
	refused := func(tool func(string, any) string, _ opencode.Message) opencode.Reply {
		tool(explore.ToolRead, map[string]any{"path": "missing.go", "start_line": 1, "end_line": 5})
		return answered(text)
	}
	listed := func(tool func(string, any) string, _ opencode.Message) opencode.Reply {
		tool(explore.ToolList, map[string]any{"path": "."})
		return answered(text)
	}
	for name, script := range map[string][]sessionStep{"completed": {bare}, "time limit": {timeout, bare}, "refused read": {refused}, "list only": {listed}} {
		j := modulesJob(t, nil)
		c := &sessionCaller{t: t, choice: directChoice, script: [][]sessionStep{script}}
		h := Handler{Static: vetStub{obs: gatewayObservation}, Caller: c}
		s := &roleStage{h: h, ctx: t.Context(), j: j.ReviewView(), full: &j, task: "review.session.d01", role: record.StageSession, screen: screenSecrets(t.Context(), h.Static, j)}
		r := s.sessionTask("d01")
		rec := readSession(t, j, "d01")
		if r.Status != domain.TaskFailed || rec.Session.Outcome != record.SessionFailed || rec.Session.Reason != reasonSessionNoToolUse || len(rec.Session.Candidates) != 0 {
			t.Fatalf("%s: %s %s %+v", name, r.Status, r.Reason, rec.Session)
		}
	}
	// A read elsewhere: the item's lines were never served.
	j := modulesJob(t, nil)
	c := &sessionCaller{t: t, choice: directChoice, script: [][]sessionStep{{func(tool func(string, any) string, _ opencode.Message) opencode.Reply {
		tool(explore.ToolRead, map[string]any{"path": "gateway.go", "start_line": 1, "end_line": 3})
		return answered(text)
	}}}}
	h := Handler{Static: vetStub{obs: gatewayObservation}, Caller: c}
	s := &roleStage{h: h, ctx: t.Context(), j: j.ReviewView(), full: &j, task: "review.session.d01", role: record.StageSession, screen: screenSecrets(t.Context(), h.Static, j)}
	s.sessionTask("d01")
	if rec := readSession(t, j, "d01"); len(rec.Session.Candidates) != 0 || rec.Session.FinalTextUnsubmitted != 1 {
		t.Fatalf("unbacked item became a candidate: %+v", rec.Session)
	}
}

// TC-1546: documents without eligible code still plan the document
// comparison; with nothing eligible the direct path plans as the excerpt
// path does.
func TestDirectPlanWithoutCode(t *testing.T) {
	docs := filesJob(t, map[string]string{"README.md": "# Service\n\nThe service retries a request three times.\n", "docs/api.md": "# API\n\nGET /items returns the items.\n"})
	doc := layoutOf(t, docs)
	if len(doc.sessions) != 1 || doc.sessions[0].kind != record.SessionKindDocuments {
		t.Fatalf("documents only: %+v", doc)
	}
	// The documents session reads a document through the tools and its
	// record, without areas, holds.
	c0 := &sessionCaller{t: t, choice: directChoice, script: [][]sessionStep{{func(tool func(string, any) string, _ opencode.Message) opencode.Reply {
		if out := tool(explore.ToolRead, map[string]any{"path": "README.md", "start_line": 1, "end_line": 3}); !strings.Contains(out, "retries") {
			t.Errorf("the document was not served: %q", out)
		}
		return answered("문서와 코드가 맞다")
	}}}}
	h0 := Handler{Static: vetStub{}, Caller: c0}
	s0 := &roleStage{h: h0, ctx: t.Context(), j: docs.ReviewView(), full: &docs, task: "review.session.d01", role: record.StageSession, screen: screenSecrets(t.Context(), h0.Static, docs)}
	if r := s0.sessionTask("d01"); r.Status != domain.TaskSucceeded {
		t.Fatalf("documents session: %s %s", r.Status, r.Reason)
	}
	if rec := readSession(t, docs, "d01"); rec.Session.Kind != record.SessionKindDocuments || len(rec.Session.Areas) != 0 || rec.Session.Tools.Reads != 1 {
		t.Fatalf("documents record %+v", rec.Session)
	}
	empty := filesJob(t, map[string]string{"data.bin": "\x00\x01"})
	c := &sessionCaller{t: t, choice: directChoice}
	plan, _ := planOnly(t, empty, c)
	if slices.ContainsFunc(plan, func(k string) bool { _, ok := record.SessionTask(k); return ok }) || !slices.Contains(plan, "review.investigate") {
		t.Fatalf("nothing eligible: %v", plan)
	}
}

// TC-1548: a record that would not fit record.MaxBytes is written with its
// texts cut, keeping every finding's title, severity and locations.
func TestSessionRecordTooLargeIsCut(t *testing.T) {
	j := modulesJob(t, nil)
	c := &sessionCaller{t: t, choice: directChoice, script: [][]sessionStep{{func(tool func(string, any) string, _ opencode.Message) opencode.Reply {
		tool(explore.ToolRead, map[string]any{"path": "gateway.go", "start_line": 1, "end_line": 20})
		tool(explore.ToolSubmit, submit("Forward retries once too often", 10, 14))
		return answered("끝")
	}}}}
	h := Handler{Static: vetStub{obs: gatewayObservation}, Caller: c}
	s := &roleStage{h: h, ctx: t.Context(), j: j.ReviewView(), full: &j, task: "review.session.d01", role: record.StageSession, screen: screenSecrets(t.Context(), h.Static, j)}
	s.sessionTask("d01")
	rec := readSession(t, j, "d01")
	// The worst case the tool server admits: 60 findings, each with the
	// longest title, claim and reason, written in characters JSON escapes,
	// and ten locations.
	base := rec.Session.Findings[0]
	sess := rec.Session
	sess.Findings, sess.Candidates = nil, nil
	for i := range record.MaxSessionCandidates {
		f := base
		f.ID = "F" + itoa(i+1)
		f.Title = strings.Repeat("<", record.MaxSessionTitle-4) + itoa(i)
		f.Claim, f.Reason = strings.Repeat("<\"", record.MaxSessionProse/2), strings.Repeat("&\\", record.MaxSessionProse/2)
		f.Locations = nil
		for k := range record.MaxSessionLocations {
			f.Locations = append(f.Locations, record.SessionLocation{Path: "gateway.go", StartLine: k + 1, EndLine: k + 1, Overlaps: true, Contained: true})
		}
		sess.Findings = append(sess.Findings, f)
		sess.Candidates = append(sess.Candidates, record.SessionCandidate{ID: record.SessionCandidateID(f.Title, f.Locations), Origin: record.OriginSession,
			Findings: []string{f.ID}, State: record.ReviewStateUnreviewed})
	}
	if raw, err := json.Marshal(rec); err != nil || len(raw) <= record.MaxBytes {
		t.Fatalf("the worst case fits (%d bytes): the test does not reach the cut", len(raw))
	}
	s.rec = rec
	b, err := s.marshalSession()
	if err != nil {
		t.Fatal(err)
	}
	got, err := record.Decode(b, expectStage(j, record.StageSession))
	if err != nil {
		t.Fatal(err)
	}
	g := got.Session
	// Cutting the texts is enough for the tool server's worst case: no
	// finding is left out.
	if !g.TextsCut || !slices.Contains(got.Limitations, record.LimSessionTextsCut) || g.FindingsDropped != 0 || len(g.Findings) != record.MaxSessionCandidates {
		t.Fatalf("cut %v dropped %d kept %d", g.TextsCut, g.FindingsDropped, len(g.Findings))
	}
	for _, f := range g.Findings {
		if f.Title == "" || f.Severity == "" || len(f.Locations) != record.MaxSessionLocations || len(f.Claim) > record.SessionCutText+3 {
			t.Fatalf("finding %+v", f)
		}
	}
}

// TC-1547: the provider retry is only for a transient failure; an
// authentication failure or a refused request is not tried again.
func TestSessionRetryOnlyTransient(t *testing.T) {
	for name, reply := range map[string]opencode.Reply{
		"auth":            {Reason: "model_auth_failed", Provider: &opencode.ProviderFailure{Status: 401, Error: "provider.auth"}},
		"no model":        {Reason: "model_not_found", Provider: &opencode.ProviderFailure{Status: 404, Error: "provider.no-route"}},
		"invalid request": {Reason: "model_unavailable", Provider: &opencode.ProviderFailure{Status: 400, Error: "provider.invalid-request"}},
	} {
		j := modulesJob(t, nil)
		step := func(func(string, any) string, opencode.Message) opencode.Reply { return reply }
		c := &sessionCaller{t: t, choice: directChoice, script: [][]sessionStep{{step}, {step}}}
		h := Handler{Static: vetStub{obs: gatewayObservation}, Caller: c}
		s := &roleStage{h: h, ctx: t.Context(), j: j.ReviewView(), full: &j, task: "review.session.d01", role: record.StageSession, screen: screenSecrets(t.Context(), h.Static, j)}
		s.sessionTask("d01")
		rec := readSession(t, j, "d01")
		if c.opened != 1 || rec.Session.Retried || len(rec.Calls) != 1 {
			t.Fatalf("%s: opened %d retried %v", name, c.opened, rec.Session.Retried)
		}
	}
	for _, r := range []opencode.Reply{{Reason: "model_unavailable"}, {Reason: "model_rate_limited", Provider: &opencode.ProviderFailure{Status: 429}},
		{Reason: "model_unavailable", Provider: &opencode.ProviderFailure{Status: 503, Error: "provider.internal"}},
		{Reason: "model_unavailable", Provider: &opencode.ProviderFailure{Error: "provider.transport"}}} {
		if !opencode.TransientFailure(r) {
			t.Fatalf("%+v not transient", r)
		}
	}
}

// TC-1547: a time-limited session whose source reads failed, or whose
// follow-up ended so, fails with that reason; its submissions stay in the
// record and make no candidate.
func TestSessionSourceFailureFails(t *testing.T) {
	j := modulesJob(t, nil)
	first := func(tool func(string, any) string, _ opencode.Message) opencode.Reply {
		tool(explore.ToolRead, map[string]any{"path": "gateway.go", "start_line": 1, "end_line": 20})
		tool(explore.ToolSubmit, submit("Forward retries once too often", 10, 14))
		return opencode.Reply{Reason: "model_timeout"}
	}
	follow := func(func(string, any) string, opencode.Message) opencode.Reply {
		return opencode.Reply{Reason: opencode.ReasonExplorationSourceFailed, Cleanup: executor.CleanupConfirmed}
	}
	c := &sessionCaller{t: t, choice: directChoice, script: [][]sessionStep{{first, follow}}}
	h := Handler{Static: vetStub{obs: gatewayObservation}, Caller: c}
	s := &roleStage{h: h, ctx: t.Context(), j: j.ReviewView(), full: &j, task: "review.session.d01", role: record.StageSession, screen: screenSecrets(t.Context(), h.Static, j)}
	r := s.sessionTask("d01")
	rec := readSession(t, j, "d01")
	if r.Status != domain.TaskFailed || rec.Session.Outcome != record.SessionFailed || rec.Session.Reason != opencode.ReasonExplorationSourceFailed ||
		len(rec.Session.Findings) != 1 || len(rec.Session.Candidates) != 0 {
		t.Fatalf("%s %s %+v", r.Status, r.Reason, rec.Session)
	}
}

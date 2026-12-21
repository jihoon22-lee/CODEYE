package review

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/report"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
	"github.com/jihoon22-lee/CODEYE/internal/worker/discovery"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/explore"
	"github.com/jihoon22-lee/CODEYE/internal/worker/opencode"
	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
)

// sessionStep is one scripted message of a fake session: tool calls made
// through the platform's real tool server, then the reply.
type sessionStep func(tool func(name string, args any) string, m opencode.Message) opencode.Reply

// sessionCaller is a Caller on the direct path whose sessions follow a
// script: script[n] answers the n-th session opened (0-based), one step per
// message. It fails the test on a model role call.
type sessionCaller struct {
	noExploration
	t      *testing.T
	choice opencode.PathChoice
	script [][]sessionStep
	mu     sync.Mutex
	opened int
	closed int
	leave  executor.Cleanup
	// roles are the roles of the sessions opened, in order; texts the
	// messages sent.
	roles []string
	texts []string
	// auto, when set, answers every message past the script by its text.
	auto func(m opencode.Message) sessionStep
	// failOpen makes the n-th session (0-based) fail to open.
	failOpen map[int]bool
	// model, when set, is the model every answered message names.
	model string
}

func (c *sessionCaller) Review(context.Context, executor.Runner, opencode.Request) opencode.Reply {
	c.t.Error("a model role was called on the direct path")
	return opencode.Reply{Reason: "model_unavailable"}
}

func (c *sessionCaller) ReviewPath(string) opencode.PathChoice { return c.choice }

func (c *sessionCaller) OpenReviewSession(_ executor.Runner, _, _, role string, protected []string) (ReviewSession, error) {
	if (role != opencode.SessionRoleReview && role != opencode.SessionRoleRecheck) || len(protected) != 1 {
		c.t.Errorf("session role %q protected %v", role, protected)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	n := c.opened
	c.opened++
	if c.failOpen[n] {
		return nil, errors.New("session could not be opened")
	}
	var steps []sessionStep
	if n < len(c.script) {
		steps = c.script[n]
	}
	c.roles = append(c.roles, role)
	return &fakeSession{c: c, steps: steps, role: role}, nil
}

type fakeSession struct {
	c     *sessionCaller
	steps []sessionStep
	sent  int
	role  string
}

func (f *fakeSession) Send(ctx context.Context, m opencode.Message) opencode.Reply {
	t := f.c.t
	f.c.mu.Lock()
	f.c.texts = append(f.c.texts, m.Text)
	f.c.mu.Unlock()
	if (f.role == opencode.SessionRoleReview && (m.Tools == nil || m.Explore == nil)) || m.Text == "" {
		t.Error("a session message without its tools or text")
	}
	var step sessionStep
	switch {
	case f.sent < len(f.steps):
		step = f.steps[f.sent]
	case f.c.auto != nil:
		step = f.c.auto(m)
	default:
		f.sent++
		return opencode.Reply{Reason: "model_unavailable", Cleanup: executor.CleanupConfirmed, Model: "fake/session", Version: opencode.Version}
	}
	f.sent++
	if m.Tools == nil {
		r := step(func(string, any) string { t.Error("a tool call in a message without tools"); return "" }, m)
		if r.Cleanup == "" {
			r.Cleanup = executor.CleanupConfirmed
		}
		if r.Reason == "" || r.Reason == "model_timeout" || r.Reason == opencode.ReasonAnswerEmpty || r.Reason == opencode.ReasonStepOutputCap || (r.Reason == opencode.ReasonStepTimeout && !r.StepEarlier) {
			r.Model, r.Version, r.RequestDigest = cmp.Or(f.c.model, "fake/session"), "2.4.5", domain.Digest([]byte(m.Text))
		}
		return r
	}
	srv, err := explore.StartSession(m.Explore, m.Tools, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	tool := func(name string, args any) string {
		body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": name, "arguments": args}})
		ep := srv.Endpoint()
		req, _ := http.NewRequest(http.MethodPost, ep.URL, bytes.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+ep.Token)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var out struct {
			Result struct {
				Content []struct{ Text string } `json:"content"`
			} `json:"result"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&out)
		if len(out.Result.Content) == 0 {
			return ""
		}
		return out.Result.Content[0].Text
	}
	r := step(tool, m)
	if r.Cleanup == "" {
		r.Cleanup = executor.CleanupConfirmed
	}
	if r.Reason == "" || r.Reason == "model_timeout" || r.Reason == opencode.ReasonAnswerEmpty || r.Reason == opencode.ReasonStepOutputCap || (r.Reason == opencode.ReasonStepTimeout && !r.StepEarlier) {
		r.Model, r.Version, r.RequestDigest = cmp.Or(f.c.model, "fake/session"), "2.4.5", domain.Digest([]byte(m.Text))
	}
	return r
}

func (f *fakeSession) Close() executor.Cleanup {
	f.c.mu.Lock()
	defer f.c.mu.Unlock()
	f.c.closed++
	if f.c.leave != "" {
		return f.c.leave
	}
	return executor.CleanupConfirmed
}

var directChoice = opencode.PathChoice{Setting: opencode.ReviewPathDirect, Path: opencode.ReviewPathDirect, Reason: opencode.ReasonPathConfigured}

func submit(title string, start, end int) map[string]any {
	return map[string]any{"title": title, "claim": "Forward retries one time more than MaxRetries says.", "reason": "the loop starts after the first send",
		"category": "correctness", "severity": "medium", "locations": []any{map[string]any{"path": "gateway.go", "start_line": start, "end_line": end}}}
}

func answered(text string) opencode.Reply {
	return opencode.Reply{Text: text, Usage: &opencode.Usage{Input: 100, Output: 20}}
}

// readSession decodes a session record as the report does.
func readSession(t *testing.T, j analysis.Job, slot string) record.Record {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(j.Scratch, "review.session."+slot+".json"))
	if err != nil {
		t.Fatal(err)
	}
	r, err := record.Decode(b, expectStage(j, record.StageSession))
	if err != nil {
		t.Fatal(err)
	}
	return r
}

var excerptRoles = []string{"review.environment", "review.documents", "review.investigate", "review.interpret", record.TaskLeads, "review.verify", record.TaskScope, record.TaskContract}

// TC-1546: the direct path plans sessions instead of the model roles; the
// analyzers and discovery stay.
func TestDirectPlanHoldsSessions(t *testing.T) {
	j := modulesJob(t, nil)
	c := &sessionCaller{t: t, choice: directChoice}
	plan, _ := planOnly(t, j, c)
	var sessions []string
	for _, k := range plan {
		if _, ok := record.SessionTask(k); ok {
			sessions = append(sessions, k)
		}
		if slices.Contains(excerptRoles, k) || strings.HasPrefix(k, "review.investigate.") || strings.HasPrefix(k, "review.triage.") {
			t.Fatalf("excerpt role %s planned on the direct path", k)
		}
	}
	// Two plain sessions and the document comparison (docs/design.md).
	if want := []string{"review.session.d01", "review.session.d02", "review.session.d03"}; !slices.Equal(sessions, want) {
		t.Fatalf("sessions %v", sessions)
	}
	for _, k := range []string{"go-vet", "env.discover", "docs.discover"} {
		if !slices.Contains(plan, k) {
			t.Fatalf("%s missing from %v", k, plan)
		}
	}
	// Each session is a unit of its own: they run review_parallel at once.
	if sch := NewSchedule(plan); len(sch.units) != 3+record.MaxRecheckSlots || sch.end-sch.start != 3+record.MaxRecheckSlots {
		t.Fatalf("schedule %+v", sch.units)
	}
	doc, err := sessionLayout(t.Context(), j.ReviewView(), record.DefaultSecondary)
	layout := doc.sessions
	if err != nil || layout[0].kind != record.SessionKindCode || layout[2].kind != record.SessionKindDocuments || slices.Equal(layout[0].areas, layout[1].areas) {
		t.Fatalf("layout %+v", layout)
	}
}

// TC-1546: one more plain session per 40k lines of shipped code, at most
// six sessions; test code does not count.
func TestDirectPlanGrowsWithShippedLines(t *testing.T) {
	lines := func(n int) string { return "package big\n" + strings.Repeat("var _ = 1\n", n-1) }
	for _, tc := range []struct {
		files, tests int
		want         int
	}{{0, 0, 3}, {1, 0, 3}, {2, 0, 4}, {2, 4, 4}, {9, 0, 6}} {
		j := modulesJob(t, func(root string) {
			for i := range tc.files {
				writeFile(t, root, filepath.Join("svc/big"+string(rune('a'+i)), "x.go"), lines(45000))
			}
			for i := range tc.tests {
				writeFile(t, root, filepath.Join("svc/big", string(rune('a'+i))+"_test.go"), lines(45000))
			}
		})
		doc, _ := sessionLayout(t.Context(), j.ReviewView(), record.DefaultSecondary)
		if got := len(doc.sessions); got != tc.want {
			t.Fatalf("%d shipped files of 45k lines, %d test files: %d sessions, want %d", tc.files, tc.tests, got, tc.want)
		}
	}
}

func planOnly(t *testing.T, j analysis.Job, c Caller) ([]string, Handler) {
	t.Helper()
	h := Handler{Static: vetStub{obs: gatewayObservation}, Caller: c}
	plan, _ := runRoleWithPlanOnly(t, j, h)
	return plan, h
}

func runRoleWithPlanOnly(t *testing.T, j analysis.Job, rh Handler) ([]string, error) {
	t.Helper()
	plan, _ := runRoleWith(t, j, Handler{Static: rh.Static, Caller: planCaller{rh.Caller}}, "1.27.4")
	keys := make([]string, len(plan))
	for i, p := range plan {
		keys[i] = p.Key
	}
	return keys, nil
}

// planCaller plans with the wrapped caller's path and runs nothing: every
// session task finds its caller gone (review_path_changed) and every role
// call is refused.
type planCaller struct{ Caller }

func (p planCaller) ReviewPath(s string) opencode.PathChoice {
	if sc, ok := p.Caller.(SessionCaller); ok {
		return sc.ReviewPath(s)
	}
	return opencode.DirectReviewChoice(opencode.Config{}, "")
}

func (planCaller) OpenReviewSession(executor.Runner, string, string, string, []string) (ReviewSession, error) {
	return nil, os.ErrClosed
}

func (planCaller) Review(context.Context, executor.Runner, opencode.Request) opencode.Reply {
	return opencode.Reply{Reason: "model_unavailable", Cleanup: executor.CleanupNotStarted}
}

// TC-1547: a session that submits through the tool and ends itself is
// completed; its record, candidates, citation checks and tool log hold.
func TestDirectSessionCompleted(t *testing.T) {
	j := modulesJob(t, nil)
	first := func(tool func(string, any) string, m opencode.Message) opencode.Reply {
		if !strings.Contains(m.Text, "먼저 볼 곳:") || strings.Contains(m.Text, "{areas}") {
			t.Errorf("message %q", m.Text)
		}
		tool(explore.ToolRead, map[string]any{"path": "gateway.go", "start_line": 1, "end_line": 20})
		for _, s := range []map[string]any{submit("Forward retries once too often", 10, 14), submit("Forward retries once too often", 10, 14), submit("Retry count unchecked", 30, 30)} {
			if out := tool(explore.ToolSubmit, s); !strings.HasPrefix(out, "accepted") && !strings.Contains(out, "lines") {
				t.Errorf("submission answered %q", out)
			}
		}
		return answered("1. Forward retries once too often — gateway.go:10")
	}
	c := &sessionCaller{t: t, choice: directChoice, script: [][]sessionStep{{first}}}
	_, res := runRole(t, j, vetStub{obs: gatewayObservation}, c, "1.27.4")
	r := res["review.session.d01"]
	if r.Status != domain.TaskSucceeded || !slices.Contains(r.Limitations, record.LimDirectReviewNotShown) {
		t.Fatalf("result %+v", r)
	}
	var media []string
	for _, a := range r.Artifacts {
		media = append(media, a.MediaType)
	}
	if !slices.Contains(media, MediaType) || !slices.Contains(media, explore.SessionLogMediaType) {
		t.Fatalf("artifacts %v", media)
	}
	rec := readSession(t, j, "d01")
	s := rec.Session
	if rec.Schema != record.SchemaVersionSession || s.Outcome != record.SessionCompleted || s.Followup || s.Retried || len(rec.Calls) != 1 || rec.Calls[0].SessionStep != record.StepFirst {
		t.Fatalf("session %+v calls %+v", s, rec.Calls)
	}
	if s.Tools.Reads != 1 || s.Tools.Submissions < 2 || s.Tools.LogSHA256 == "" || s.Tools.Digest == "" || s.Tokens == nil || s.Tokens.Input != 100 {
		t.Fatalf("tools %+v tokens %+v", s.Tools, s.Tokens)
	}
	if len(s.Findings) == 0 || len(s.Candidates) == 0 || s.Candidates[0].Origin != record.OriginSession || s.Candidates[0].State != record.ReviewStateUnreviewed {
		t.Fatalf("findings %+v candidates %+v", s.Findings, s.Candidates)
	}
	// The read served lines 1-20: lines 10-14 overlap and lie inside it.
	// The candidate holds no text of its own: its first finding gives it.
	f := s.CandidateFinding(s.Candidates[0])
	if f == nil || s.Candidates[0].Title != "" || s.Candidates[0].Locations != nil {
		t.Fatalf("candidate %+v", s.Candidates[0])
	}
	if l := f.Locations[0]; !l.Overlaps || !l.Contained || !l.Valid() {
		t.Fatalf("location checks %+v", l)
	}
	if s.FinalTextItems != 1 || s.FinalTextUnsubmitted != 1 {
		t.Fatalf("final text %d/%d", s.FinalTextItems, s.FinalTextUnsubmitted)
	}
	if c.opened != c.closed {
		t.Fatalf("opened %d closed %d", c.opened, c.closed)
	}
}

// TC-1547: the time limit, the follow-up, the provider retry in a new
// session, a failure, a cancellation and an unconfirmed cleanup.
func TestDirectSessionOutcomes(t *testing.T) {
	timeout := func(submits bool) sessionStep {
		return func(tool func(string, any) string, _ opencode.Message) opencode.Reply {
			tool(explore.ToolRead, map[string]any{"path": "gateway.go", "start_line": 1, "end_line": 20})
			if submits {
				tool(explore.ToolSubmit, submit("Forward retries once too often", 10, 14))
			}
			return opencode.Reply{Reason: "model_timeout"}
		}
	}
	silent := func(tool func(string, any) string, _ opencode.Message) opencode.Reply {
		tool(explore.ToolRead, map[string]any{"path": "gateway.go", "start_line": 1, "end_line": 5})
		return opencode.Reply{Reason: "model_timeout"}
	}
	followup := func(_ func(string, any) string, m opencode.Message) opencode.Reply {
		if m.Timeout != SessionFollowup {
			t.Errorf("follow-up limit %v", m.Timeout)
		}
		return answered("남은 것은 없다")
	}
	provider := func(func(string, any) string, opencode.Message) opencode.Reply {
		return opencode.Reply{Reason: "model_unavailable", Provider: &opencode.ProviderFailure{Status: 503, Error: "provider.internal"}}
	}
	held := func(func(string, any) string, opencode.Message) opencode.Reply {
		return opencode.Reply{Reason: "model_unavailable", Provider: &opencode.ProviderFailure{Status: 503, Error: "provider.internal"},
			ProviderEarlier: true, Cleanup: executor.CleanupNotStarted}
	}
	budget := func(tool func(string, any) string, _ opencode.Message) opencode.Reply {
		tool(explore.ToolRead, map[string]any{"path": "gateway.go", "start_line": 1, "end_line": 5})
		return opencode.Reply{Reason: opencode.ReasonExplorationBudget}
	}
	done := func(tool func(string, any) string, _ opencode.Message) opencode.Reply {
		tool(explore.ToolRead, map[string]any{"path": "gateway.go", "start_line": 1, "end_line": 5})
		return answered("결함 없음")
	}
	for _, tc := range []struct {
		name    string
		script  [][]sessionStep
		leave   executor.Cleanup
		cancel  bool
		outcome string
		status  domain.TaskStatus
		steps   []string
	}{
		{"time limit answered", [][]sessionStep{{silent, followup}}, "", false, record.SessionTimeLimit, domain.TaskSucceeded, []string{record.StepFirst, record.StepFollowup}},
		{"time limit with a submission", [][]sessionStep{{timeout(true), silent}}, "", false, record.SessionTimeLimit, domain.TaskSucceeded, []string{record.StepFirst, record.StepFollowup}},
		{"time limit, nothing", [][]sessionStep{{silent, silent}}, "", false, record.SessionFailed, domain.TaskFailed, []string{record.StepFirst, record.StepFollowup}},
		{"provider, retried", [][]sessionStep{{provider}, {done}}, "", false, record.SessionCompleted, domain.TaskSucceeded, []string{record.StepFirst, record.StepRetry}},
		{"tool budget, follow-up answered", [][]sessionStep{{budget, followup}}, "", false, record.SessionTimeLimit, domain.TaskSucceeded, []string{record.StepFirst, record.StepFollowup}},
		{"provider, retry held", [][]sessionStep{{provider}, {held}}, "", false, record.SessionFailed, domain.TaskFailed, []string{record.StepFirst, record.StepRetry}},
		{"provider twice", [][]sessionStep{{provider}, {provider}}, "", false, record.SessionFailed, domain.TaskFailed, []string{record.StepFirst, record.StepRetry}},
		{"cleanup uncertain", [][]sessionStep{{done}}, executor.CleanupUncertain, false, record.SessionRecoveryRequired, domain.TaskFailed, []string{record.StepFirst}},
		{"cancelled", [][]sessionStep{{done}}, "", true, record.SessionCancelled, domain.TaskCancelled, []string{record.StepFirst}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			j := modulesJob(t, nil)
			c := &sessionCaller{t: t, choice: directChoice, script: tc.script, leave: tc.leave}
			h := Handler{Static: vetStub{obs: gatewayObservation}, Caller: c}
			ctx := t.Context()
			if tc.cancel {
				var cancel context.CancelFunc
				ctx, cancel = context.WithCancel(ctx)
				cancel()
			}
			s := &roleStage{h: h, ctx: ctx, j: j.ReviewView(), full: &j, task: "review.session.d01", role: record.StageSession, screen: screenSecrets(t.Context(), h.Static, j)}
			r := s.sessionTask("d01")
			if r.Status != tc.status {
				t.Fatalf("status %s %s", r.Status, r.Reason)
			}
			rec := readSession(t, j, "d01")
			var steps []string
			for _, call := range rec.Calls {
				steps = append(steps, call.SessionStep)
			}
			if rec.Session.Outcome != tc.outcome || !slices.Equal(steps, tc.steps) {
				t.Fatalf("outcome %s steps %v", rec.Session.Outcome, steps)
			}
			if tc.outcome != record.SessionCompleted && tc.outcome != record.SessionTimeLimit && len(rec.Session.Candidates) != 0 {
				t.Fatal("a failed session kept candidates")
			}
			if strings.HasPrefix(tc.name, "provider") && (!rec.Session.Retried || !slices.Contains(rec.Limitations, record.LimSessionRetried) || rec.Calls[0].ProviderStatus != 503) {
				t.Fatalf("retry not recorded: %+v", rec)
			}
		})
	}
}

// TC-1548: a session that submitted nothing gives candidates from the
// numbered items of its last answer whose citation resolves in the
// snapshot (also by its ending); every other item is only counted.
func TestDirectSessionFinalTextCandidates(t *testing.T) {
	j := modulesJob(t, nil)
	text := "## 1. Forward retries once too often\n근거: b/charge.go:3-4 의 반복문\n\n## 2. A file that is not there\n근거: nowhere.go:3\n\n## 3. No citation at all\n설명만 있다\n"
	c := &sessionCaller{t: t, choice: directChoice, script: [][]sessionStep{{func(tool func(string, any) string, _ opencode.Message) opencode.Reply {
		tool(explore.ToolRead, map[string]any{"path": "svc/b/charge.go", "start_line": 1, "end_line": 4})
		return answered(text)
	}}}}
	h := Handler{Static: vetStub{obs: gatewayObservation}, Caller: c}
	s := &roleStage{h: h, ctx: t.Context(), j: j.ReviewView(), full: &j, task: "review.session.d01", role: record.StageSession, screen: screenSecrets(t.Context(), h.Static, j)}
	if r := s.sessionTask("d01"); r.Status != domain.TaskSucceeded {
		t.Fatalf("status %s %s", r.Status, r.Reason)
	}
	sess := readSession(t, j, "d01")
	got := sess.Session
	if got.FinalTextItems != 3 || got.FinalTextUnsubmitted != 2 || len(got.Candidates) != 1 || !slices.Contains(sess.Limitations, record.LimSessionFinalText) {
		t.Fatalf("final text %+v", got)
	}
	c0 := got.Candidates[0]
	if c0.Origin != record.OriginSessionFinal || c0.Title != "Forward retries once too often" || c0.Locations[0].Path != "svc/b/charge.go" ||
		!c0.Locations[0].ResolvedBySuffix || !c0.Locations[0].Valid() || c0.ID != record.SessionCandidateID(c0.Title, c0.Locations) {
		t.Fatalf("candidate %+v", c0)
	}
}

// TC-1548: the same title and locations get one candidate ID in every
// session, whatever the order of the locations; the record refuses a
// candidate whose ID does not match, a failed session with candidates
// and a session record carrying excerpt-path content.
func TestSessionRecordRules(t *testing.T) {
	a := []record.SessionLocation{{Path: "a.go", StartLine: 1, EndLine: 2}, {Path: "b.go", StartLine: 3, EndLine: 3}}
	b := []record.SessionLocation{a[1], a[0]}
	if record.SessionCandidateID("x  y", a) != record.SessionCandidateID("x y", b) || record.SessionCandidateID("x", a) == record.SessionCandidateID("z", a) {
		t.Fatal("candidate ID")
	}
	j := modulesJob(t, nil)
	c := &sessionCaller{t: t, choice: directChoice, script: [][]sessionStep{{func(tool func(string, any) string, _ opencode.Message) opencode.Reply {
		tool(explore.ToolRead, map[string]any{"path": "gateway.go", "start_line": 1, "end_line": 20})
		tool(explore.ToolSubmit, submit("Forward retries once too often", 10, 14))
		return answered("끝")
	}}}}
	h := Handler{Static: vetStub{obs: gatewayObservation}, Caller: c}
	s := &roleStage{h: h, ctx: t.Context(), j: j.ReviewView(), full: &j, task: "review.session.d01", role: record.StageSession, screen: screenSecrets(t.Context(), h.Static, j)}
	s.sessionTask("d01")
	good := readSession(t, j, "d01")
	want := expectStage(j, record.StageSession)
	for name, change := range map[string]func(*record.Record){
		"candidate id": func(r *record.Record) { r.Session.Candidates[0].ID = "sc_00000000000000000000" },
		"state":        func(r *record.Record) { r.Session.Candidates[0].State = "supported" },
		"failed with items": func(r *record.Record) {
			r.Outcome, r.FailureReason, r.Session.Outcome = record.OutcomeFailed, "model_unavailable", record.SessionFailed
		},
		"excerpt content":  func(r *record.Record) { r.Candidates = []record.Candidate{{}} },
		"outside snapshot": func(r *record.Record) { r.Session.Findings[0].Locations[0].Path = "missing.go" },
		"step order": func(r *record.Record) {
			r.Calls[0].SessionStep = record.StepFollowup
			r.Calls = append(r.Calls, r.Calls[0])
			r.Calls[1].Attempt = 2
			r.Calls[1].SessionStep = record.StepFirst
		},
		"tool counts":     func(r *record.Record) { r.Session.Tools.Calls++ },
		"session on 0.7":  func(r *record.Record) { r.Schema = record.SchemaVersionCitedLines },
		"path not direct": func(r *record.Record) { r.Session.ReviewPath.Path = "excerpt" },
		"contained, no read": func(r *record.Record) {
			r.Session.Findings[0].Locations[0].Contained, r.Session.Findings[0].Locations[0].Overlaps = true, false
		},
		"candidate with text":       func(r *record.Record) { r.Session.Candidates[0].Title = r.Session.Findings[0].Title },
		"finding without candidate": func(r *record.Record) { r.Session.Candidates = []record.SessionCandidate{} },
		"area not a path":           func(r *record.Record) { r.Session.Areas = []string{"../up"} },
		"fewer without the limit":   func(r *record.Record) { r.Session.PlainPlanned = r.Session.PlainWanted - 1 },
		"cut without the limit":     func(r *record.Record) { r.Session.TextsCut = true },
	} {
		b, _ := json.Marshal(good)
		var r record.Record
		_ = json.Unmarshal(b, &r)
		change(&r)
		if err := record.Validate(r, want); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if err := record.Validate(good, want); err != nil {
		t.Fatal(err)
	}
}

// TC-1544: review_path excerpt, the default, changes nothing: the same
// plan and byte-identical role records as a caller without the setting;
// auto that chose the excerpt path says why in every role record.
func TestExcerptPathUnchanged(t *testing.T) {
	j := modulesJob(t, nil)
	run := func(c Caller) ([]analysis.TaskSpec, map[string][]byte) {
		job := j
		job.Scratch = t.TempDir()
		plan, _ := runRole(t, job, vetStub{obs: gatewayObservation}, c, "1.27.4")
		out := map[string][]byte{}
		entries, _ := os.ReadDir(job.Scratch)
		for _, e := range entries {
			if strings.HasPrefix(e.Name(), "review.") && strings.HasSuffix(e.Name(), ".json") {
				b, _ := os.ReadFile(filepath.Join(job.Scratch, e.Name()))
				out[e.Name()] = b
			}
		}
		return plan, out
	}
	basePlan, base := run(&scriptedCaller{script: validScript(t)})
	excerpt := &pathScripted{scriptedCaller: scriptedCaller{script: validScript(t)}, choice: opencode.DirectReviewChoice(opencode.Config{ReviewPath: opencode.ReviewPathExcerpt}, "2.4.5")}
	plan, got := run(excerpt)
	if !slices.EqualFunc(basePlan, plan, func(a, b analysis.TaskSpec) bool { return a == b }) || len(base) == 0 || len(base) != len(got) {
		t.Fatalf("plans or records differ: %d / %d records", len(base), len(got))
	}
	for name, b := range base {
		if !bytes.Equal(b, got[name]) {
			t.Fatalf("%s differs", name)
		}
	}
	auto := &pathScripted{scriptedCaller: scriptedCaller{script: validScript(t)}, choice: opencode.DirectReviewChoice(opencode.Config{ReviewPath: opencode.ReviewPathAuto, Model: "openai/gpt-x", CredentialFile: "/k"}, "1.19.5")}
	plan, got = run(auto)
	if !slices.EqualFunc(basePlan, plan, func(a, b analysis.TaskSpec) bool { return a == b }) {
		t.Fatal("auto on OpenCode 1.x planned another path")
	}
	var r record.Record
	if err := json.Unmarshal(got["review.investigate.json"], &r); err != nil || !slices.Contains(r.Limitations, opencode.ReasonPathOpenCodeUnsupported) {
		t.Fatalf("investigate limitations %v (%v)", r.Limitations, err)
	}
}

// pathScripted is a scripted caller with a review path (no session opens).
type pathScripted struct {
	scriptedCaller
	choice opencode.PathChoice
}

func (p *pathScripted) ReviewPath(string) opencode.PathChoice { return p.choice }

func (p *pathScripted) OpenReviewSession(executor.Runner, string, string, string, []string) (ReviewSession, error) {
	return nil, os.ErrClosed
}

// TC-1549: today's builder makes a valid report of a direct run: the
// accepted session's candidate is a finding, the AI review is partial for
// the failed sessions, and no session record is set aside. A failed
// session's record reads as well.
func TestDirectRunReport(t *testing.T) {
	j := modulesJob(t, nil)
	j.RunID, j.AttemptID = "0195f3a0-0000-7000-8000-000000000f01", "0195f3a0-0000-7000-8000-000000000f02"
	pinExampleSnapshot(t, &j)
	done := func(tool func(string, any) string, _ opencode.Message) opencode.Reply {
		tool(explore.ToolRead, map[string]any{"path": "gateway.go", "start_line": 1, "end_line": 20})
		tool(explore.ToolSubmit, submit("Forward retries once too often", 10, 14))
		return answered("끝")
	}
	failed := func(func(string, any) string, opencode.Message) opencode.Reply {
		return opencode.Reply{Reason: "model_auth_failed", Provider: &opencode.ProviderFailure{Status: 401}}
	}
	// d01 and d03 submit the same finding (one candidate), d02 fails at the
	// provider for good (no retry); the candidate's recheck stands twice.
	c := &sessionCaller{t: t, choice: directChoice, script: [][]sessionStep{{done}, {failed}, {done},
		{askQuestions}, {readsGateway, concludes(stands)}, {askQuestions}, {readsGateway, concludes(stands)}}}
	h, err := discovery.Wrap(Handler{Static: vetStub{}, Caller: c}, discovery.Config{Observer: exampleObserver{t: t}})
	if err != nil {
		t.Fatal(err)
	}
	plan, err := h.Plan(t.Context(), j)
	if err != nil {
		t.Fatal(err)
	}
	results := map[string]analysis.TaskResult{}
	for _, task := range plan {
		results[task.Key] = h.Run(t.Context(), j, task, nil)
	}
	if results["review.session.d02"].Status != domain.TaskFailed || results["review.recheck.r001"].Status != domain.TaskSucceeded ||
		results["review.recheck.r002"].Reason != domain.ReasonNoRecheckCandidate {
		t.Fatalf("d02 %+v r001 %+v r002 %+v", results["review.session.d02"], results["review.recheck.r001"], results["review.recheck.r002"])
	}
	r, err := report.Build(exampleInput(t, j, h, plan, results, &exampleIDs{n: 0xf00}), report.DefaultRegistry())
	if err != nil {
		t.Fatal(err)
	}
	if err := report.ValidateBuilt(r); err != nil {
		t.Fatal(err)
	}
	// Two sessions accepted and one failed: the AI review is partial, and
	// the one candidate both submitted is a finding the recheck supported
	// (report.DirectReviewSince).
	ai := r.Coverage.AIReview
	if ai.Status != report.AIReviewPartial || slices.Contains(r.Limitations, record.LimDirectReviewNotShown) || r.CodeReview.Sessions == nil ||
		r.CodeReview.Sessions.Accepted != 2 || r.CodeReview.Recheck.Candidates != 1 || r.CodeReview.Recheck.Supported != 1 || r.CodeReview.Recheck.Planned != 1 {
		t.Fatalf("ai review %+v limitations %v code review %+v", ai, r.Limitations, r.CodeReview)
	}
	if n := slices.IndexFunc(r.Findings, func(f report.Finding) bool { return f.Recheck != nil }); n < 0 || r.Findings[n].Validation != "supported" ||
		len(r.Findings[n].Recheck.Sessions) != 2 || r.Findings[n].Reference != "" {
		t.Fatalf("direct finding %+v", r.Findings)
	}
	for _, lim := range r.Limitations {
		if strings.HasPrefix(lim, "artifact_rejected:review") || strings.HasPrefix(lim, "unrecognized_artifact") {
			t.Fatalf("limitation %s", lim)
		}
	}
}

// TC-1548: examples/review/session.json is the record a direct review
// session writes (a read, two submissions of one finding and another, a
// time limit and its follow-up); CODEYE_UPDATE_EXAMPLES=1 rewrites it.
func TestSessionRecordExample(t *testing.T) {
	j := modulesJob(t, nil)
	// A fixed snapshot digest, as the stage record examples use: the
	// fixture manifest's own digest differs between operating systems.
	j.Snapshot.Digest, j.RunID, j.AttemptID = exampleSnapshot, "0195f3a0-0000-7000-8000-000000000f11", "0195f3a0-0000-7000-8000-000000000f12"
	first := func(tool func(string, any) string, _ opencode.Message) opencode.Reply {
		tool(explore.ToolRead, map[string]any{"path": "gateway.go", "start_line": 1, "end_line": 20})
		tool(explore.ToolSubmit, submit("Forward retries once too often", 10, 14))
		tool(explore.ToolSubmit, submit("Forward retries once too often", 10, 14))
		tool(explore.ToolSubmit, submit("The retry count is not checked against the guidance", 30, 30))
		return opencode.Reply{Reason: "model_timeout", Usage: &opencode.Usage{Input: 9000, Output: 700}}
	}
	followup := func(func(string, any) string, opencode.Message) opencode.Reply {
		return opencode.Reply{Text: "1. Forward retries once too often — gateway.go:10-14", Usage: &opencode.Usage{Input: 9500, Output: 80}}
	}
	c := &sessionCaller{t: t, choice: directChoice, script: [][]sessionStep{{first, followup}}}
	h := Handler{Static: vetStub{obs: gatewayObservation}, Caller: c}
	s := &roleStage{h: h, ctx: t.Context(), j: j.ReviewView(), full: &j, task: "review.session.d01", role: record.StageSession, screen: screenSecrets(t.Context(), h.Static, j)}
	if r := s.sessionTask("d01"); r.Status != domain.TaskSucceeded {
		t.Fatalf("%+v", r)
	}
	raw, err := os.ReadFile(filepath.Join(j.Scratch, "review.session.d01.json"))
	if err != nil {
		t.Fatal(err)
	}
	matchExample(t, raw, "session.json")
}

// matchExample compares a written record with its example under
// examples/review (indented), or rewrites the example when
// CODEYE_UPDATE_EXAMPLES=1.
func matchExample(t *testing.T, raw []byte, name string) {
	t.Helper()
	var pretty bytes.Buffer
	if err := json.Indent(&pretty, raw, "", "  "); err != nil {
		t.Fatal(err)
	}
	pretty.WriteByte('\n')
	path := filepath.Join(exampleDir, name)
	if os.Getenv("CODEYE_UPDATE_EXAMPLES") == "1" {
		if err := os.WriteFile(path, pretty.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	have, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(have, pretty.Bytes()) {
		a, b := strings.Split(string(have), "\n"), strings.Split(pretty.String(), "\n")
		for i := range min(len(a), len(b)) {
			if a[i] != b[i] {
				t.Fatalf("%s differs from the regenerated record at line %d:\n have %s\n want %s\nrerun with CODEYE_UPDATE_EXAMPLES=1 and review the diff", path, i+1, a[i], b[i])
			}
		}
		t.Fatalf("%s differs from the regenerated record; rerun with CODEYE_UPDATE_EXAMPLES=1 and review the diff", path)
	}
}

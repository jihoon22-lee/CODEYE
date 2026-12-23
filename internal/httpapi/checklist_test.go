package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/checklist"
	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/nodeproto"
	"github.com/jihoon22-lee/CODEYE/internal/report"
	"github.com/jihoon22-lee/CODEYE/internal/storage/postgres"
)

// The project's checklist over real HTTP and PostgreSQL. Skips (NOT
// executed) without CODEYE_TEST_DATABASE_URL.

type checklistDoc struct {
	Revision  int64   `json:"revision"`
	CreatedAt *string `json:"created_at"`
	Author    *struct {
		Kind, Name string
		RunID      *string `json:"run_id"`
		UserID     *string `json:"user_id"`
	} `json:"author"`
	Items        []map[string]any `json:"items"`
	Removed      []map[string]any `json:"removed"`
	Recipes      []map[string]any `json:"recipes"`
	LastAnalysis *struct {
		RunID string           `json:"run_id"`
		Items []map[string]any `json:"items"`
	} `json:"last_analysis"`
}

// TC-1730: everyone in the project reads the newest revision; an owner or
// manager writes the whole list with the revision they read. A newer one is
// a conflict, a value that looks like a secret is refused by its place, and
// neither saves anything.
func TestChecklistOverHTTP(t *testing.T) {
	e := newEnv(t)
	fx := e.nodeFixture()
	path := "/api/v1/projects/" + fx.projectID + "/checklist"
	read := func(u user) checklistDoc {
		t.Helper()
		var d checklistDoc
		if err := json.Unmarshal(e.do("GET", path, nil, u.o()).want(t, 200, "").raw, &d); err != nil {
			t.Fatal(err)
		}
		return d
	}
	if d := read(fx.user); d.Revision != 0 || d.CreatedAt != nil || d.Author != nil || d.LastAnalysis != nil || d.Items == nil || d.Removed == nil || d.Recipes == nil || len(d.Items)+len(d.Removed)+len(d.Recipes) != 0 {
		t.Fatalf("nothing saved %+v", d)
	}
	item := map[string]any{"kind": "feature", "name": "Sign in", "how_to_check": "맞는 비밀번호로 들어가 본다"}
	recipe := map[string]any{"component_id": "web", "install": "npm ci", "build": "", "test": "npm test", "start": "", "ready_check": "", "stop": "", "settings": []string{"PORT"}, "services": []string{}}
	edit := func(revision int64, items, removed, recipes []any) map[string]any {
		return map[string]any{"revision": revision, "items": items, "removed": removed, "recipes": recipes}
	}
	var d checklistDoc
	if err := json.Unmarshal(e.do("PUT", path, edit(0, []any{item}, []any{}, []any{recipe}), fx.user.o()).want(t, 200, "").raw, &d); err != nil {
		t.Fatal(err)
	}
	if d.Revision != 1 || d.CreatedAt == nil || d.Author == nil || d.Author.Kind != "user" || d.Author.RunID != nil || *d.Author.UserID != fx.user.id || len(d.Items) != 1 || d.Items[0]["id"] != "sign-in" || d.Items[0]["origin"] != "user" || len(d.Recipes) != 1 {
		t.Fatalf("saved %+v", d)
	}
	if again := read(fx.user); again.Revision != 1 || again.Items[0]["name"] != "Sign in" {
		t.Fatalf("read back %+v", again)
	}

	item["id"] = "sign-in"
	kept := []any{recipe}
	e.do("PUT", path, edit(0, []any{item}, []any{}, kept), fx.user.o()).want(t, 409, "CONFLICT")
	// Leaving an item out without taking it out is refused, as is an empty
	// name; both are named together.
	faults := func(r resp) []string {
		t.Helper()
		var out []string
		for _, f := range r.want(t, 422, "VALIDATION_FAILED").body["error"].(map[string]any)["details"].(map[string]any)["faults"].([]any) {
			m := f.(map[string]any)
			out = append(out, m["field"].(string)+" "+m["reason"].(string))
		}
		return out
	}
	if got := faults(e.do("PUT", path, edit(1, []any{map[string]any{"kind": "feature", "name": "", "how_to_check": "본다"}}, []any{}, kept), fx.user.o())); !slices.Equal(got, []string{"items[0].name required", "sign-in left_out"}) {
		t.Fatalf("faults %v", got)
	}
	// A secret value in a command or a setting: refused, never repeated.
	value := "s3cr" + "et-Value-77"
	secret := map[string]any{"component_id": "web", "install": "npm ci", "build": "", "test": "", "start": "DB_PASSWORD=" + value + " npm start", "ready_check": "", "stop": "", "settings": []string{"DB_PASSWORD=" + value}, "services": []string{}}
	r := e.do("PUT", path, edit(1, []any{item}, []any{}, []any{secret}), fx.user.o())
	if got := faults(r); !slices.Equal(got, []string{"recipes[0].start secret_value", "recipes[0].settings[0] setting_value"}) || strings.Contains(string(r.raw), value) {
		t.Fatalf("faults %v in %s", got, r.raw)
	}
	for name, body := range map[string]any{
		"not a list":       `[]`,
		"no revision":      map[string]any{"items": []any{}, "removed": []any{}, "recipes": []any{}},
		"no recipes":       map[string]any{"revision": 1, "items": []any{}, "removed": []any{}},
		"an unknown field": edit(1, []any{map[string]any{"id": "sign-in", "kind": "feature", "name": "a", "how_to_check": "b", "origin": "analysis"}}, []any{}, kept),
	} {
		if got := e.do("PUT", path, body, fx.user.o()); got.status != 400 || got.code() != "INVALID_REQUEST" {
			t.Fatalf("%s: %d %s", name, got.status, got.raw)
		}
	}
	// Larger than other requests, still bounded.
	e.do("PUT", path, `{"revision":1,`+strings.Repeat(" ", maxBodyBytes)+`"items":[{"id":"sign-in","kind":"feature","name":"Sign in","how_to_check":"맞는 비밀번호로 들어가 본다"}],"removed":[],"recipes":[]}`, fx.user.o()).want(t, 200, "")
	e.do("PUT", path, strings.Repeat(" ", maxChecklistBody+1), fx.user.o()).want(t, 413, "PAYLOAD_TOO_LARGE")
	if d = read(fx.user); d.Revision != 2 || len(d.Recipes) != 0 {
		t.Fatalf("after the refusals %+v", d)
	}

	viewer, manager, stranger := e.newUser(), e.newUser(), e.newUser()
	for u, role := range map[string]domain.Role{viewer.id: domain.RoleViewer, manager.id: domain.RoleManager} {
		if err := e.store.SetMember(context.Background(), fx.user.id, fx.projectID, u, role); err != nil {
			t.Fatal(err)
		}
	}
	takeOut := edit(2, []any{}, []any{map[string]any{"id": "sign-in", "reason": "없앤 기능"}}, []any{})
	e.do("PUT", path, takeOut, viewer.o()).want(t, 403, "FORBIDDEN")
	e.do("PUT", path, takeOut, stranger.o()).want(t, 404, "NOT_FOUND")
	e.do("GET", path, nil, stranger.o()).want(t, 404, "NOT_FOUND")
	e.do("PUT", path, takeOut, manager.o()).want(t, 200, "")
	audit := e.do("GET", "/api/v1/projects/"+fx.projectID+"/audit?action="+postgres.AuditProjectChecklistSaved, nil, manager.o()).want(t, 200, "")
	if n := len(audit.body["items"].([]any)); n != 3 {
		t.Fatalf("%d audit rows for three saved revisions: %s", n, audit.raw)
	}
	if d = read(viewer); d.Revision != 3 || *d.Author.UserID != manager.id || len(d.Items) != 0 || len(d.Removed) != 1 || d.Removed[0]["removed_by"] != "user" || d.Removed[0]["reason"] != "없앤 기능" {
		t.Fatalf("taken out %+v", d)
	}
}

type storedReport struct {
	Store
	rec  postgres.ReportRecord
	list *postgres.RunChecklist
	err  error
}

func (s storedReport) GetReport(context.Context, string, string, int) (postgres.ReportRecord, error) {
	return s.rec, s.err
}

func (s storedReport) AttemptChecklist(context.Context, string) (*postgres.RunChecklist, error) {
	return s.list, s.err
}

// TC-1730: the results of the last analysis are read from its report. A
// report that cannot be read hides them, not the list. TC-1932: an item's
// problems are those the result lists, not the ones that were found wrong or
// fixed or that a person put aside.
func TestChecklistLastAnalysis(t *testing.T) {
	body := []byte(`{"analysis":{"results":{"error":{"finding_ids":["f1","f9"],"wrong_finding_ids":["f3"],"fixed_finding_ids":["f4"],"hidden_finding_ids":["f5"]},"vulnerability":{"finding_ids":[],"wrong_finding_ids":[],"outside_finding_ids":["f2"]}},
		"checklist":[{"id":"sign-in","level":"broken","test":{"result":"pass"},"code_review":{"errors":{"result":"clear"},"security":{"result":"not_tried"}},"app":{"result":"fail","checks":[]},"finding_ids":["f1","f2","f3","f4","f5"]}]}}`)
	at := func(rec postgres.ReportRecord, err error) ([]checklistChecked, error) {
		s := &Server{store: storedReport{rec: rec, err: err}, log: slog.New(slog.NewTextHandler(io.Discard, nil))}
		return s.lastChecked(context.Background(), "u", "r")
	}
	got, err := at(postgres.ReportRecord{Body: body, BodySHA256: domain.Digest(body)}, nil)
	if want := (checklistChecked{ID: "sign-in", Level: "broken", Test: "pass", Errors: "clear", Security: "not_tried", App: "fail", Problems: 2}); err != nil || len(got) != 1 || got[0] != want {
		t.Fatalf("%+v %v", got, err)
	}
	if got, err := at(postgres.ReportRecord{Body: body, BodySHA256: domain.Digest(nil)}, nil); err != nil || got != nil {
		t.Fatalf("a changed report: %+v %v", got, err)
	}
	if got, err := at(postgres.ReportRecord{}, domain.ErrNotFound); err != nil || got != nil {
		t.Fatalf("no report: %+v %v", got, err)
	}
	if _, err := at(postgres.ReportRecord{}, domain.ErrUnavailable); err == nil {
		t.Fatal("an unavailable store answered")
	}
}

// TC-1890: what the last analysis left is read from its report and goes with
// the list, whether or not its source could be compared. A report that cannot
// be read, or that is of a part of the project, leaves the list as it was.
func TestTheLastAnalysisGoesWithTheChecklist(t *testing.T) {
	stored, err := os.ReadFile("../../examples/report-stages.json")
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(stored, &doc); err != nil {
		t.Fatal(err)
	}
	saved := func(list postgres.RunChecklist) *checklist.Saved {
		t.Helper()
		list.Revision, list.Complete = 3, true
		s := &Server{store: storedReport{list: &list}, log: slog.New(slog.NewTextHandler(io.Discard, nil))}
		out, err := s.savedChecklist(context.Background(), "a")
		if err != nil || out == nil || out.Revision != 3 || !out.Complete || out.Changes == nil {
			t.Fatalf("%+v %v", out, err)
		}
		return out
	}
	rec := func(body []byte) *postgres.ReportRecord {
		return &postgres.ReportRecord{Body: body, BodySHA256: domain.Digest(body)}
	}
	for _, same := range []bool{true, false} {
		out := saved(postgres.RunChecklist{SameSource: same, Report: rec(stored)})
		if e := out.Earlier; out.Compared != same || e == nil || e.RunID != doc["run_id"] || e.FinishedAt == "" || e.Documents == nil || len(e.Documents.Promises) == 0 || len(e.NotTried) == 0 || len(e.Problems) != 11 {
			t.Errorf("the same source %v: %+v", same, out)
		}
	}
	// TC-1916: a problem a person hid since goes on marked, only the one they
	// judged of two with the same identity. One they opened again does not.
	const lend = "review-create-loan-double-lend"
	hidden := func(change func(*postgres.FindingReview)) string {
		var names []string
		r := rec(stored)
		r.RunID, r.Revision = doc["run_id"].(string), 1
		for _, p := range saved(postgres.RunChecklist{SameSource: true, Report: r}).Earlier.Problems {
			if p.Entry["id"] != lend {
				continue
			}
			review := postgres.FindingReview{Fingerprint: p.Fingerprint, Version: 3, Disposition: "false_positive", RunID: r.RunID, ReportRevision: 1, FindingID: "problem_" + lend}
			change(&review)
			for _, q := range saved(postgres.RunChecklist{SameSource: true, Report: r, Reviews: []postgres.FindingReview{review}, ReadAt: time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC)}).Earlier.Problems {
				if q.Hidden {
					names = append(names, q.Entry["id"].(string))
				}
			}
		}
		return strings.Join(names, " ")
	}
	past := time.Date(2026, 12, 23, 0, 0, 0, 0, time.UTC)
	for name, c := range map[string]struct {
		change func(*postgres.FindingReview)
		want   string
	}{
		"not a defect":           {func(*postgres.FindingReview) {}, lend},
		"only seen":              {func(r *postgres.FindingReview) { r.Disposition = "acknowledged" }, ""},
		"opened again":           {func(r *postgres.FindingReview) { r.Disposition = "open" }, ""},
		"until yesterday":        {func(r *postgres.FindingReview) { r.ExpiresAt = &past }, ""},
		"of another finding":     {func(r *postgres.FindingReview) { r.FindingID = "problem_test-create-loan-limit" }, "test-create-loan-limit"},
		"of an earlier analysis": {func(r *postgres.FindingReview) { r.RunID = domain.NewID() }, ""},
	} {
		if got := hidden(c.change); got != c.want {
			t.Errorf("%s: hidden %q, want %q", name, got, c.want)
		}
	}
	part := maps.Clone(doc)
	part["coverage"] = map[string]any{"scope_mode": "paths"}
	for name, r := range map[string]*postgres.ReportRecord{
		"no report":             nil,
		"a changed body":        {Body: stored, BodySHA256: domain.Digest(nil)},
		"not a report":          rec([]byte("[]")),
		"a part of the project": rec(canonicalJSON(t, part)),
	} {
		if out := saved(postgres.RunChecklist{SameSource: true, Report: r}); out.Earlier != nil || !out.Compared {
			t.Errorf("%s: %+v", name, out.Earlier)
		}
	}
}

// TC-1891, TC-1917: what a large analysis left travels with the list: a
// hundred problems with their verdicts, the most promises, what blocked it and
// every check not tried. Beside the largest list only some of those checks
// stay behind.
func TestTheLastOfALargeAnalysisFits(t *testing.T) {
	stored, err := os.ReadFile("../../examples/report-stages.json")
	if err != nil {
		t.Fatal(err)
	}
	var r report.Report
	if err := json.Unmarshal(stored, &r); err != nil {
		t.Fatal(err)
	}
	text := func(n int) string { return strings.Repeat("가", n) }
	fill := func(n int, one func(i int)) {
		for i := range n {
			one(i)
		}
	}
	f := r.Findings[slices.IndexFunc(r.Findings, func(f report.Finding) bool { return f.ID == "problem_review-create-loan-double-lend" })]
	p, c := r.Analysis.Promises[0], r.Analysis.Checklist[0]
	r.Findings, r.Analysis.Promises, r.Analysis.Checklist = nil, nil, nil
	f.Title, f.Impact, f.Recommendation.Summary, f.Conditions[0].Statement = text(60), text(120), text(150), text(120)
	fill(100, func(i int) {
		x, q := f, *f.Problem
		q.ID, q.VerdictReason, q.BrokenPromise, q.UserHarm = fmt.Sprintf("problem-%d", i), text(300), text(80), text(80)
		x.ID, x.Problem = "problem_"+q.ID, &q
		r.Findings = append(r.Findings, x)
	})
	fill(60, func(i int) {
		p.ID, p.Text, p.Result, p.Note = fmt.Sprintf("promise-%d", i), text(200), "not_tried", text(200)
		r.Analysis.Promises = append(r.Analysis.Promises, p)
	})
	fill(100, func(i int) {
		c.ID, c.Name = fmt.Sprintf("item-%d", i), text(60)
		c.Test = report.AnalysisTestCheck{Result: "not_tried", Note: fmt.Sprint(i, text(200))}
		r.Analysis.Checklist = append(r.Analysis.Checklist, c)
	})
	for i, st := range r.Analysis.Stages {
		if st.ID == string(domain.StageBuild) {
			blockers := []map[string]any{}
			fill(20, func(n int) {
				blockers = append(blockers, map[string]any{"id": fmt.Sprintf("blocker-%d", n), "title": "막힌 곳", "reason": text(200), "unblock": text(200)})
			})
			r.Analysis.Stages[i].Records["blockers"] = blockers
		}
	}
	body := canonicalJSON(t, r)
	for _, x := range []struct {
		list      int // bytes the list takes
		allTheWay bool
	}{{100 << 10, true}, {checklist.MaxBytes, false}} {
		content := checklist.Content{Items: []checklist.Item{{ID: "a", Kind: "feature", Name: "a"}}}.Whole()
		raw, err := content.Encode()
		if err != nil {
			t.Fatal(err)
		}
		content.Items[0].HowToCheck = strings.Repeat("a", x.list-len(raw))
		s := &Server{store: storedReport{list: &postgres.RunChecklist{Content: content, SameSource: true, Report: &postgres.ReportRecord{Body: body, BodySHA256: domain.Digest(body)}}}, log: slog.New(slog.NewTextHandler(io.Discard, nil))}
		out, err := s.savedChecklist(context.Background(), "a")
		if err != nil {
			t.Fatal(err)
		}
		b, err := json.Marshal(out)
		if err != nil || len(b) > checklist.MaxSavedBytes {
			t.Fatalf("%d bytes, %v", len(b), err)
		}
		if e := out.Earlier; e == nil || len(e.Problems) != 100 || e.MoreProblems != 0 || e.Problems[99].Verdict["locations"] == nil || len(e.Blockers) != 20 || e.Documents == nil || len(e.Documents.Promises) != 60 || len(e.NotTried) == 0 || (e.LeftOut == 0) != x.allTheWay {
			t.Errorf("beside a list of %d bytes: %d bytes, %d left out, %d problems and %d more, %d blockers, documents %v, %d reasons", x.list, len(b), e.LeftOut, len(e.Problems), e.MoreProblems, len(e.Blockers), e.Documents != nil, len(e.NotTried))
		}
	}
}

// TC-1731: the answer to snapshot_fixed carries the saved list the run
// started from, with the files that changed since the analysis that last
// went through it. A repeated event gets the same list again; a file list
// that cannot be read leaves the comparison out.
func TestChecklistReachesTheWorker(t *testing.T) {
	e := newEnv(t)
	fx := e.nodeFixture()
	node := e.enrollNode(fx.root.ID)
	sec, worker := nreq{secret: node.NodeSecret}, domain.NewID()
	type claimed struct {
		run, attempt string
		event        map[string]any
		answer       nodeproto.EventResponse
	}
	hash := func(s string) string { return domain.Digest([]byte(s)) }
	manifest := func(files map[string]string) []byte {
		entries := []any{}
		for _, p := range slices.Sorted(maps.Keys(files)) {
			entries = append(entries, map[string]any{"path": p, "kind": "file", "size_bytes": 10, "mode": 420, "sha256": files[p], "encoding": "utf-8"})
		}
		return canonicalJSON(t, map[string]any{"schema_version": "0.1", "kind": "local", "consistency": "stable_copy_best_effort", "source_fixed_at": "2026-12-22T00:00:00Z", "entries": entries, "limitations": []any{"local_copy_is_not_atomic"}})
	}
	send := func(c claimed) nodeproto.EventResponse {
		t.Helper()
		var out nodeproto.EventResponse
		if err := json.Unmarshal(e.node("POST", "/api/v1/attempts/"+c.attempt+"/events", c.event, sec).want(t, 200, "").raw, &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	start := func(src []byte) claimed {
		t.Helper()
		run := e.do("POST", "/api/v1/projects/"+fx.projectID+"/runs", map[string]any{"profile": "stages", "source_policy": "latest_at_acquire", "scope": map[string]any{"kind": "full"}}, opts{cookie: fx.user.cookie, csrf: fx.user.csrf, idem: domain.NewID()}).want(t, 202, "")
		e.node("POST", "/api/v1/nodes/"+node.NodeID+"/heartbeat", heartbeatBody([]string{worker}, []string{nodeproto.AnalysisCapability("stages"), nodeproto.LocalSourceCapability(fx.root.ID)}), sec).want(t, 200, "")
		var claim nodeproto.ClaimResponse
		_ = json.Unmarshal(e.node("POST", "/api/v1/nodes/"+node.NodeID+"/claims", nodeproto.ClaimRequest{WorkerID: worker}, nreq{secret: node.NodeSecret, header: map[string]string{"Idempotency-Key": domain.NewID()}}).want(t, 200, "").raw, &claim)
		c := claimed{run: run.body["id"].(string), attempt: claim.Lease.AttemptID}
		mid := e.node("PUT", "/api/v1/attempts/"+c.attempt+"/artifacts/"+domain.NewID(), src, nreq{secret: node.NodeSecret, ctype: "application/json", header: map[string]string{nodeproto.HeaderWorkerID: worker, nodeproto.HeaderLeaseEpoch: "1", nodeproto.HeaderArtifactRole: "source_manifest", nodeproto.HeaderContentSHA256: domain.Digest(src)}}).want(t, 201, "").body["artifact_id"]
		c.event = map[string]any{"worker_id": worker, "lease_epoch": 1, "client_event_id": domain.NewID(), "kind": "snapshot_fixed", "payload": map[string]any{"manifest_digest": domain.Digest(src), "kind": "local", "consistency": "stable_copy_best_effort", "source_sha": nil, "manifest_artifact_id": mid}}
		c.answer = send(c)
		return c
	}
	finish := func(c claimed) {
		t.Helper()
		e.node("POST", "/api/v1/attempts/"+c.attempt+"/complete", nodeproto.CompleteRequest{WorkerID: worker, LeaseEpoch: 1, Outcome: "failed", CleanupState: "confirmed"}, sec).want(t, 202, "")
	}
	// checked records c as the last analysis that went through the list.
	checked := func(c claimed) {
		t.Helper()
		if _, err := e.pool.Exec(context.Background(), "UPDATE project_checklists k SET checked_run_id=r.id,checked_snapshot_id=r.snapshot_id,checked_complete=true FROM runs r WHERE r.id=$1 AND k.project_id=r.project_id", c.run); err != nil {
			t.Fatal(err)
		}
	}

	one := manifest(map[string]string{"a.go": hash("a"), "b.go": hash("b"), "c.go": hash("c")})
	first := start(one)
	if first.answer.Checklist != nil || first.answer.SnapshotID == nil {
		t.Fatalf("nothing is saved: %+v", first.answer)
	}
	finish(first)
	e.do("PUT", "/api/v1/projects/"+fx.projectID+"/checklist", map[string]any{"revision": 0, "items": []any{map[string]any{"kind": "feature", "name": "Sign in", "how_to_check": "본다", "location": "a.go:1"}}, "removed": []any{}, "recipes": []any{}}, fx.user.o()).want(t, 200, "")
	second := start(one)
	if c := second.answer.Checklist; c == nil || c.Revision != 1 || c.Items[0].ID != "sign-in" || c.Compared || c.Complete {
		t.Fatalf("no analysis went through the list: %+v", c)
	}
	finish(second)
	checked(second)
	same := start(one)
	if c := same.answer.Checklist; c == nil || !c.Compared || !c.Complete || c.Changes == nil || len(c.Changes) != 0 {
		t.Fatalf("the same source: %+v", c)
	}
	finish(same)
	other := start(manifest(map[string]string{"a.go": hash("a"), "b.go": hash("b2"), "d.go": hash("d")}))
	want := []checklist.FileChange{{Path: "b.go", Kind: "changed"}, {Path: "c.go", Kind: "removed"}, {Path: "d.go", Kind: "added"}}
	if c := other.answer.Checklist; c == nil || !c.Compared || !slices.Equal(c.Changes, want) {
		t.Fatalf("another source: %+v", c)
	}
	if again := send(other); again.Checklist == nil || !slices.Equal(again.Checklist.Changes, want) || *again.SnapshotID != *other.answer.SnapshotID {
		t.Fatalf("the event repeated: %+v", again)
	}
	if err := os.WriteFile(filepath.Join(e.artifacts, "sha256", domain.Digest(one)[:2], domain.Digest(one)), one[1:], 0o600); err != nil {
		t.Fatal(err)
	}
	if c := send(other).Checklist; c == nil || c.Compared || c.Revision != 1 || len(c.Items) != 1 {
		t.Fatalf("a file list that cannot be read: %+v", c)
	}
}

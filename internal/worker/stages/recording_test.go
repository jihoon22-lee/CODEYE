package stages

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/guide"
	"github.com/jihoon22-lee/CODEYE/internal/worker/stagetools"
)

func testGuide(t *testing.T) *guide.Pack {
	t.Helper()
	p, err := guide.Default()
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func testPen(t *testing.T, stage string, open ...guide.Gap) (*pen, *guide.Book) {
	t.Helper()
	p := testGuide(t)
	files := newPlaces(testSnapshot(t, map[string]string{"app/main.py": "a\nb\n"}))
	mask := newMask([]string{"hunter" + "-of-the-lake"})
	failed := 1
	b := p.NewBook(p.Stage(stage), &guide.Result{Stages: map[string]*guide.StageResult{}}, guide.World{Files: files, Mask: mask,
		Command: func(id string) (guide.Command, bool) {
			return guide.Command{ID: id, Finished: true, ExitCode: &failed}, true
		}})
	return newPen(p.Stage(stage), b.Hand(nil), func() []guide.Gap { return open }, mask, func() time.Duration { return time.Hour }), b
}

func call(t *testing.T, s stagetools.Toolset, tool string, args any) stagetools.Result {
	t.Helper()
	b, err := json.Marshal(args)
	if err != nil {
		t.Fatal(err)
	}
	return s.Call(context.Background(), tool, b)
}

type object = map[string]any

// TC-1704: a model records one entry at a time. A wrong one comes back with
// the field and how to put it right, the same name replaces the entry, and
// what was recorded can be read back.
func TestRecordingTools(t *testing.T) {
	p, b := testPen(t, "environment")
	good := object{"id": "shop", "kind": "web_app", "path": "app", "role": "주문을 받는다"}
	if r := call(t, p, "record", object{"list": "components", "entry": good}); r.IsError || r.Text != "기록했다. components 1건." {
		t.Fatalf("%+v", r)
	}
	r := call(t, p, "record", object{"list": "components", "entry": object{"id": "shop", "kind": "website", "path": "app", "role": "주문"}})
	if !r.IsError || !strings.HasPrefix(r.Text, "refused: invalid_entry\n") || !strings.Contains(r.Text, "- kind: ") || !strings.Contains(r.Text, "web_app") {
		t.Fatalf("%+v", r)
	}
	good["role"] = "주문과 결제를 받는다"
	if r = call(t, p, "record", object{"list": "components", "entry": good}); r.IsError || !strings.HasPrefix(r.Text, "바꿔 기록했다") {
		t.Fatalf("%+v", r)
	}
	if r = call(t, p, "records", object{"list": "components"}); r.IsError || !strings.Contains(r.Text, "주문과 결제") || len(b.Lists()["components"]) != 1 {
		t.Fatalf("%+v", r)
	}
	for _, args := range []any{object{}, object{"list": "components"}, object{"list": 3, "entry": good}} {
		if r = call(t, p, "record", args); !r.IsError || !strings.HasPrefix(r.Text, "refused: invalid_arguments") {
			t.Errorf("%v: %+v", args, r)
		}
	}
	for _, d := range p.Definitions() {
		if d.Name == "record" && !strings.Contains(string(d.InputSchema), `"enum":["languages","components","entry_points","applicability"]`) {
			t.Errorf("the lists of the stage are named: %s", d.InputSchema)
		}
	}
}

// TC-1704: finish is asked for a reason where one is due, and a done that
// leaves something open is sent back twice before it is taken.
func TestFinishIsSentBackWhileSomethingIsOpen(t *testing.T) {
	p, _ := testPen(t, "environment", guide.Gap{What: "비어 있는 목록", Names: []string{"components"}})
	for _, args := range []object{{}, {"status": "finished"}, {"status": "partial"}, {"status": "not_done", "reason": "막혔다"}} {
		if r := call(t, p, "finish", args); !r.IsError || p.finished() != nil {
			t.Errorf("%v: %+v", args, r)
		}
	}
	for range finishRefusals {
		if r := call(t, p, "finish", object{"status": "done"}); !r.IsError || !strings.Contains(r.Text, "비어 있는 목록: components") {
			t.Fatalf("%+v", r)
		}
	}
	select {
	case <-p.done:
		t.Fatal("not finished yet")
	default:
	}
	if r := call(t, p, "finish", object{"status": "done", "reason": " "}); r.IsError {
		t.Fatalf("%+v", r)
	}
	<-p.done
	if got := p.finished(); got == nil || got.Status != "done" {
		t.Fatalf("%+v", got)
	}
	if r := call(t, p, "finish", object{"status": "not_done", "reason": "x", "unblock": "y"}); r.IsError || p.finished().Status != "done" {
		t.Errorf("the first word stays: %+v", r)
	}
}

// TC-1817: with little time left a conversation ends as it says. A stage
// whose records cannot say not_tried goes by its own rule at any time.
func TestFinishIsTakenWhenLittleTimeIsLeft(t *testing.T) {
	open := guide.Gap{What: "써 보지 않은 점검 항목", Names: []string{"sign-in"}}
	for _, c := range []struct {
		stage, status string
		left          time.Duration
		refused       int
	}{
		{"app", "done", time.Hour, 2}, {"app", "partial", time.Hour, 1}, {"app", "not_done", time.Hour, 0}, {"app", "not_applicable", time.Hour, 0},
		{"app", "done", retryTime, 2}, {"app", "partial", retryTime, 1}, {"app", "done", retryTime - time.Second, 0}, {"app", "partial", retryTime - time.Second, 0},
		{"load", "partial", time.Hour, 1}, {"code_review", "partial", time.Hour, 1}, {"conformance", "partial", time.Hour, 1},
		{"test", "partial", time.Hour, 0}, {"test", "done", time.Minute, 2}, {"environment", "partial", time.Hour, 0},
	} {
		p, _ := testPen(t, c.stage, open)
		p.left = func() time.Duration { return c.left }
		n := 0
		for ; p.finished() == nil && n < 5; n++ {
			call(t, p, "finish", object{"status": c.status, "reason": "까닭", "unblock": "할 일"})
		}
		if n-1 != c.refused {
			t.Errorf("%s said %s with %s left: sent back %d times", c.stage, c.status, c.left, n-1)
		}
	}
	// Nothing open: nothing to go back for.
	p, _ := testPen(t, "app")
	if r := call(t, p, "finish", object{"status": "partial", "reason": "까닭"}); r.IsError {
		t.Errorf("%+v", r)
	}
}

// TC-1866: tests that could not be run are asked for once, together with
// what else is open, and only while there is time to run them.
func TestTestsThatCouldNotRunAreAskedForOnce(t *testing.T) {
	open := guide.Gap{What: "결과가 없는 점검 항목", Names: []string{"sign-in"}}
	for _, c := range []struct {
		status string
		left   time.Duration
		open   []guide.Gap
		// refused are the finishes sent back, naming the tests in the first.
		refused int
	}{
		{"done", time.Hour, nil, 1}, {"partial", time.Hour, nil, 1}, {"not_done", time.Hour, nil, 0}, {"not_applicable", time.Hour, nil, 0},
		{"done", retryTime, nil, 1}, {"done", retryTime - time.Second, nil, 0}, {"partial", retryTime - time.Second, nil, 0},
		{"done", time.Hour, []guide.Gap{open}, finishRefusals}, {"partial", time.Hour, []guide.Gap{open}, 1},
	} {
		p, _ := testPen(t, "test", c.open...)
		p.left = func() time.Duration { return c.left }
		if r := call(t, p, "record", object{"list": "suites", "entry": object{"command_id": "C7", "name": "pytest", "result": "could_not_run", "note": strings.Repeat("길", maxWhy+1)}}); r.IsError {
			t.Fatal(r.Text)
		}
		n := 0
		for ; p.finished() == nil && n < 5; n++ {
			r := call(t, p, "finish", object{"status": c.status, "reason": "까닭", "unblock": "할 일"})
			if named := strings.Contains(r.Text, "- pytest(C7): "+strings.Repeat("길", maxWhy)+"..."); named != (n == 0 && c.refused > 0) {
				t.Errorf("%s with %s left, answer %d: %s", c.status, c.left, n+1, r.Text)
			}
		}
		if n-1 != c.refused {
			t.Errorf("%s with %s left: sent back %d times", c.status, c.left, n-1)
		}
	}
}

// TC-1709: a key or a value the secrets analysis found does not get into the
// records, whichever tool the model writes it with.
func TestRecordingToolsMaskSecrets(t *testing.T) {
	key, found := "gh"+"p_"+strings.Repeat("a1B2", 9), "hunter"+"-of-the-lake"
	p, b := testPen(t, "environment")
	r := call(t, p, "record", object{"list": "components", "entry": object{"id": "shop", "kind": "web_app", "path": "app", "role": "키 " + key + "와 " + found + "를 쓴다"}})
	if r.IsError || !strings.Contains(r.Text, "가렸다") || b.Lists()["components"][0].Str("role") != "키 [REDACTED]와 [REDACTED]를 쓴다" {
		t.Errorf("%+v %v", r, b.Lists())
	}
	for field, entry := range map[string]object{
		"id":   {"id": found, "kind": "web_app", "path": "app", "role": "주문"},
		"path": {"id": "shop", "kind": "web_app", "path": "app/" + found, "role": "주문"},
	} {
		r = call(t, p, "record", object{"list": "components", "entry": entry})
		if !r.IsError || !strings.Contains(r.Text, "- "+field+": 비밀번호나 키") || strings.Contains(r.Text, found) {
			t.Errorf("%s: %+v", field, r)
		}
	}
	if len(b.Lists()["components"]) != 1 {
		t.Errorf("a refused entry was kept: %v", b.Lists())
	}
	if r = call(t, p, "records", object{}); strings.Contains(r.Text, key) || strings.Contains(r.Text, found) {
		t.Errorf("read back: %s", r.Text)
	}
	for _, args := range []object{{"status": found, "reason": "x"}, {"status": object{"is": found}}, {"status": "partial", "reason": []string{found}}} {
		if r = call(t, p, "finish", args); !r.IsError || strings.Contains(r.Text, found) || p.finished() != nil {
			t.Errorf("%+v", r)
		}
	}
	call(t, p, "finish", object{"status": "not_done", "reason": "토큰 " + key + " 때문에 막혔다", "unblock": found + "를 바꾼다"})
	if got := p.finished(); got == nil || got.Reason != "토큰 [REDACTED] 때문에 막혔다" || got.Unblock != "[REDACTED]를 바꾼다" {
		t.Errorf("%+v", got)
	}
}

// TC-1709: a value that holds another goes first, and one of several lines
// is known by each of them.
func TestMaskOfFoundValues(t *testing.T) {
	long, inner := "value-inner-one-outer", "value-inner-one"
	mask := newMask([]string{inner, long, "short", "line-one-of-it\n  line-two-of-it\n"})
	for in, want := range map[string]string{
		"a " + long + " b " + inner: "a [REDACTED] b [REDACTED]",
		"short":                     "short",
		"x line-two-of-it y":        "x [REDACTED] y",
		"plain":                     "plain",
	} {
		if got := mask(in); got != want {
			t.Errorf("%q: %q", in, got)
		}
	}
}

type plainSet struct {
	text   string
	images []stagetools.Image
	calls  int
}

func (s *plainSet) Definitions() []stagetools.Definition { return nil }
func (s *plainSet) Call(context.Context, string, json.RawMessage) stagetools.Result {
	s.calls++
	return stagetools.Result{Text: s.text, Images: s.images}
}

// TC-1704: a conversation that used up what its tools may hand out, or its
// time, hears it and can still record and finish.
func TestToolsStopAtTheConversationsLimits(t *testing.T) {
	now := time.Unix(1000, 0)
	over := false
	m := &meter{limit: 100, pictures: 8, deadline: now.Add(30 * time.Minute), over: func() bool { return over }, now: func() time.Time { return now }}
	reading := &plainSet{text: strings.Repeat("x", 60)}
	read, write := metered{Toolset: reading, meter: m}, metered{Toolset: &plainSet{text: "ok"}, meter: m, recording: true}
	if r := read.Call(t.Context(), "read_file", nil); r.IsError || r.Text != reading.text {
		t.Fatalf("%+v", r)
	}
	if r := read.Call(t.Context(), "read_file", nil); !strings.HasPrefix(r.Text, "refused: output_limit") {
		t.Fatalf("%+v", r)
	}
	reading.text, reading.images = "화면", []stagetools.Image{{Data: make([]byte, 80), MediaType: "image/png"}}
	if r := read.Call(t.Context(), "browser", nil); r.IsError || r.Images != nil || !strings.HasPrefix(r.Text, "화면") {
		t.Fatalf("the text of a picture too large is kept: %+v", r)
	}
	m.served = m.limit
	before := reading.calls
	if r := read.Call(t.Context(), "run", nil); !r.IsError || reading.calls != before {
		t.Error("nothing runs once the limit is reached")
	}
	if r := write.Call(t.Context(), "record", nil); r.Text != "ok" {
		t.Errorf("%+v", r)
	}
	now = now.Add(21 * time.Minute)
	if r := write.Call(t.Context(), "record", nil); !strings.Contains(r.Text, "남은 시간 9분") {
		t.Errorf("%+v", r)
	}
	if r := write.Call(t.Context(), "record", nil); r.Text != "ok" {
		t.Errorf("said once: %+v", r)
	}
	now = now.Add(7 * time.Minute)
	if r := write.Call(t.Context(), "record", nil); !strings.Contains(r.Text, "남은 시간 2분") {
		t.Errorf("%+v", r)
	}
	over = true
	if r := read.Call(t.Context(), "run", nil); !strings.HasPrefix(r.Text, "refused: conversation_finished") {
		t.Errorf("%+v", r)
	}
}

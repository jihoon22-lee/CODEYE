package stagetools

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/worker/space"
)

// scripted is a space that records what it is asked and gives one answer.
type scripted struct {
	reply space.Reply
	err   error
	asked []any
}

func (s *scripted) Offers() space.Offers { return space.Offers{Browser: true, Database: true} }
func (s *scripted) answer(v ...any) (space.Reply, error) {
	s.asked = v
	return s.reply, s.err
}
func (s *scripted) Run(_ context.Context, command, purpose string) (space.Reply, error) {
	return s.answer("run", command, purpose)
}
func (s *scripted) Output(_ context.Context, id string, wait time.Duration) (space.Reply, error) {
	return s.answer("output", id, wait)
}
func (s *scripted) Stop(_ context.Context, id string) (space.Reply, error) {
	return s.answer("stop", id)
}
func (s *scripted) StartApp(_ context.Context, command, readyURL string) (space.Reply, error) {
	return s.answer("app", command, readyURL)
}
func (s *scripted) StartDatabase(context.Context) (space.Reply, error) { return s.answer("database") }
func (s *scripted) Browser(_ context.Context, a space.BrowserAction) (space.Reply, error) {
	return s.answer("browser", a)
}
func (s *scripted) Load(_ context.Context, r space.LoadRequest) (space.Reply, error) {
	return s.answer("load", r)
}
func (s *scripted) WriteFile(_ context.Context, path, content string) error {
	_, err := s.answer("write", path, content)
	return err
}

func ended(id string, exit int, took time.Duration) space.Command {
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	end := at.Add(took)
	return space.Command{ID: id, Kind: space.KindShell, State: space.StateExited, StartedAt: at, EndedAt: &end, ExitCode: &exit}
}

// What a model reads of a command: its number first, how it ended, what it
// printed and what to do about one that goes on (TC-1663).
func TestCommandAnswersSayHowTheCommandEnded(t *testing.T) {
	running := space.Command{ID: "C7", Kind: space.KindShell, State: space.StateRunning, StartedAt: time.Now().Add(-3 * time.Second)}
	app := running
	app.Kind = space.KindApp
	app.Ready = true
	stopped := ended("C2", 0, time.Second)
	stopped.State, stopped.ExitCode, stopped.Signal = space.StateStopped, nil, "SIGTERM"
	crashed := ended("C4", 0, 1500*time.Millisecond)
	crashed.ExitCode, crashed.Signal = nil, "SIGSEGV"
	undone := ended("C6", 0, 0)
	undone.Kind, undone.State, undone.ExitCode = space.KindBrowser, space.StateNotStarted, nil
	dropped := ended("C5", 1, 61*time.Second)
	dropped.OutputDropped = 10
	for name, c := range map[string]struct {
		reply space.Reply
		want  []string
		not   []string
	}{
		"ended":      {reply: space.Reply{Command: ended("C3", 0, 2100*time.Millisecond), Output: "ok\n"}, want: []string{"C3: exit code 0 after 2.1 s\nok\n"}},
		"failed":     {reply: space.Reply{Command: ended("C3", 2, 30*time.Millisecond), Output: "no"}, want: []string{"C3: exit code 2 after 0.0 s\nno"}},
		"no output":  {reply: space.Reply{Command: ended("C3", 0, 0)}, want: []string{"exit code 0", "(no output)"}},
		"goes on":    {reply: space.Reply{Command: running, Output: "half\n"}, want: []string{"C7: still running", "output", "stop", "half\n"}, not: []string{"exit code"}},
		"an app":     {reply: space.Reply{Command: app, Output: "listening\n", Note: "it answers at http://127.0.0.1:1/ with HTTP 200"}, want: []string{"C7: running; it answers at http://127.0.0.1:1/ with HTTP 200\nlistening\n"}},
		"stopped":    {reply: space.Reply{Command: stopped}, want: []string{"C2: stopped (SIGTERM) after 1.0 s"}},
		"crashed":    {reply: space.Reply{Command: crashed}, want: []string{"C4: ended by SIGSEGV after 1.5 s"}},
		"not done":   {reply: space.Reply{Command: undone, Output: "there is no such control"}, want: []string{"C6: not done\nthere is no such control"}, not: []string{": done"}},
		"cut":        {reply: space.Reply{Command: dropped, Output: "x"}, want: []string{"after 61.0 s", "10 bytes"}},
		"left a job": {reply: space.Reply{Command: ended("C3", 0, 0), Left: 2, Output: "x"}, want: []string{"2 processes", "stop"}},
	} {
		s := &scripted{reply: c.reply}
		r := NewCommandSet(s).Call(t.Context(), "run", json.RawMessage(`{"command":"x","purpose":"y"}`))
		if r.IsError {
			t.Errorf("%s: an error: %s", name, r.Text)
		}
		var checked string
		switch name {
		case "ended", "failed", "no output", "an app", "cut", "left a job":
			checked = c.reply.Command.ID
		}
		if r.CheckedCommand != checked {
			t.Errorf("%s: checked %q, want %q", name, r.CheckedCommand, checked)
		}
		for _, w := range c.want {
			if !strings.Contains(r.Text, w) {
				t.Errorf("%s: no %q in %q", name, w, r.Text)
			}
		}
		for _, w := range c.not {
			if strings.Contains(r.Text, w) {
				t.Errorf("%s: %q in %q", name, w, r.Text)
			}
		}
	}
}

func TestCommandToolsPassTheirArgumentsOn(t *testing.T) {
	for _, c := range []struct {
		tool, args string
		want       []any
	}{
		{"run", `{"command":"npm test","purpose":"the tests"}`, []any{"run", "npm test", "the tests"}},
		{"output", `{"id":"C3"}`, []any{"output", "C3", time.Duration(0)}},
		{"output", `{"id":3,"wait_seconds":"30"}`, []any{"output", "C3", 30 * time.Second}},
		{"output", `{"id":" c3 ","wait_seconds":5.0}`, []any{"output", "C3", 5 * time.Second}},
		{"output", `{"id":"C3","wait_seconds":100000}`, []any{"output", "C3", 100000 * time.Second}},
		{"stop", `{"id":"C12"}`, []any{"stop", "C12"}},
		{"app_start", `{"command":"npm start","ready_url":"http://127.0.0.1:3000/"}`, []any{"app", "npm start", "http://127.0.0.1:3000/"}},
		{"database_start", ``, []any{"database"}},
		{"database_start", `{}`, []any{"database"}},
		{"browser", `{"action":"click","ref":"4","times":2}`, []any{"browser", space.BrowserAction{Action: "click", Ref: 4, Times: 2}}},
		{"browser", `{"action":"type","ref":1,"text":5}`, []any{"browser", space.BrowserAction{Action: "type", Ref: 1, Text: "5"}}},
		{"browser", `{"action":"resize","width":390,"height":844}`, []any{"browser", space.BrowserAction{Action: "resize", Width: 390, Height: 844}}},
		{"load", `{"url":"http://127.0.0.1:1/","concurrency":8,"seconds":5,"headers":{"X-A":1},"body":"{}"}`, []any{"load", space.LoadRequest{URL: "http://127.0.0.1:1/", Concurrency: 8, Seconds: 5, Headers: map[string]string{"X-A": "1"}, Body: "{}"}}},
		{"load", `{"url":"http://127.0.0.1:1/","requests":50,"headers":"{\"X-A\":\"b\"}","body":{"a":1}}`, []any{"load", space.LoadRequest{URL: "http://127.0.0.1:1/", Requests: 50, Headers: map[string]string{"X-A": "b"}, Body: `{"a":1}`}}},
		{"write_file", `{"path":"tests/a.py","content":""}`, []any{"write", "tests/a.py", ""}},
	} {
		s := &scripted{reply: space.Reply{Command: ended("C1", 0, 0)}}
		if r := NewCommandSet(s).Call(t.Context(), c.tool, json.RawMessage(c.args)); r.IsError || !reflect.DeepEqual(s.asked, c.want) {
			t.Errorf("%s %s: %+v, asked %+v", c.tool, c.args, r, s.asked)
		}
	}
}

func TestCommandToolsRefuseWhatTheyCannotRead(t *testing.T) {
	for _, c := range []struct{ tool, args, want string }{
		{"run", `{"purpose":"x"}`, "command is missing"}, {"run", `{"command":["ls"]}`, "command has to be a string"}, {"run", `[1]`, "JSON object"}, {"run", `{"command":" "}`, "command is missing"},
		{"output", `{}`, "id is missing"}, {"output", `{"id":"C1","wait_seconds":-1}`, "wait_seconds"}, {"output", `{"id":"C1","wait_seconds":"soon"}`, "wait_seconds"},
		{"app_start", `{"command":"x"}`, "ready_url is missing"}, {"browser", `{}`, "action is missing"}, {"browser", `{"action":"click","ref":1.5}`, "ref"},
		{"load", `{"url":"http://127.0.0.1/","concurrency":65}`, "concurrency"}, {"load", `{"url":"http://127.0.0.1/","headers":[1]}`, "headers"},
		{"write_file", `{"path":"a"}`, "content is missing"}, {"write_file", `{"content":"a"}`, "path is missing"},
	} {
		s := &scripted{}
		if r := NewCommandSet(s).Call(t.Context(), c.tool, json.RawMessage(c.args)); !r.IsError || !strings.HasPrefix(r.Text, "refused: invalid_arguments") || !strings.Contains(r.Text, c.want) || s.asked != nil {
			t.Errorf("%s %s: %q, asked %v", c.tool, c.args, r.Text, s.asked)
		}
	}
	s := &scripted{reply: space.Reply{Command: ended("C1", 0, 0)}}
	if r := NewCommandSet(s).Call(t.Context(), "run", json.RawMessage(`{"command":"x","purpose":"y","timeout":5}`)); r.IsError || !strings.Contains(r.Text, `no argument "timeout"`) {
		t.Errorf("%q", r.Text)
	}
	s = &scripted{err: &space.Refusal{Code: space.RefuseNoCommand, Detail: "there is no command C9"}}
	if r := NewCommandSet(s).Call(t.Context(), "stop", json.RawMessage(`{"id":"C9"}`)); r.Text != "refused: unknown_command (there is no command C9)" || !r.IsError {
		t.Errorf("%q", r.Text)
	}
	s = &scripted{err: errors.New("dial /srv/private/state: no")}
	if r := NewCommandSet(s).Call(t.Context(), "stop", json.RawMessage(`{"id":"C9"}`)); !r.IsError || strings.Contains(r.Text, "/srv") {
		t.Errorf("%q", r.Text)
	}
	s = &scripted{err: context.Canceled}
	if r := NewCommandSet(s).Call(t.Context(), "stop", json.RawMessage(`{"id":"C9"}`)); r.Text != "refused: session_ended" {
		t.Errorf("%q", r.Text)
	}
}

func TestAPictureComesWithItsNumberAndFile(t *testing.T) {
	c := ended("C8", 0, time.Second)
	c.Kind, c.Image, c.ExitCode = space.KindBrowser, "orders.png", nil
	s := &scripted{reply: space.Reply{Command: c, Output: "saved orders.png\n", Image: []byte("png")}}
	r := NewCommandSet(s).Call(t.Context(), "browser", json.RawMessage(`{"action":"screenshot","name":"orders"}`))
	if len(r.Images) != 1 || r.Images[0].MediaType != "image/png" || string(r.Images[0].Data) != "png" || r.Text != "C8: done after 1.0 s\nsaved orders.png\n" {
		t.Errorf("%+v", r)
	}
}

func TestWriteFileSaysWhatItWrote(t *testing.T) {
	r := NewCommandSet(&scripted{}).Call(t.Context(), "write_file", json.RawMessage(`{"path":"tests/a.py","content":"abc"}`))
	if r.IsError || r.Text != "wrote tests/a.py (3 bytes)" {
		t.Errorf("%+v", r)
	}
}

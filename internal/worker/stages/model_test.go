package stages

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/opencode"
)

// fakeModel stands in for the model: turn answers each message by calling
// the conversation's own tool server, as OpenCode does for a model.
type fakeModel struct {
	mu     sync.Mutex
	t      *testing.T
	reason string
	rule   string
	turn   func(c *chat) opencode.Reply
	chats  []*chat
	// takes is how many pictures the model's server takes in one request, 0
	// for any number.
	takes int
	// lenient: a refused call is the test's own to look at.
	lenient bool
}

func (m *fakeModel) ToolSessions(string) (string, string) { return m.reason, m.rule }

func (m *fakeModel) OpenStageSession(executor.Runner, string, []string) (Session, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c := &chat{model: m, n: len(m.chats) + 1}
	m.chats = append(m.chats, c)
	return c, nil
}

// of are the conversations of one stage.
func (m *fakeModel) of(stage string) []*chat {
	return slices.DeleteFunc(slices.Clone(m.chats), func(c *chat) bool { return c.stage != stage })
}

// chat is one conversation.
type chat struct {
	model *fakeModel
	n     int
	// stage is read from the first message, as a model reads it.
	stage  string
	texts  []string
	now    opencode.Message
	closed bool
	// pictures are the ones it was shown: every later request holds them.
	pictures int
}

// tooMany is the refusal of a request with more pictures than the server
// takes, in the middle of a message.
type tooMany struct{}

func (c *chat) full() bool { return c.model.takes > 0 && c.pictures > c.model.takes }

func (c *chat) Close() executor.Cleanup { c.closed = true; return executor.CleanupConfirmed }

func (c *chat) Send(_ context.Context, m opencode.Message) opencode.Reply {
	c.texts = append(c.texts, m.Text)
	if len(c.texts) == 1 {
		for _, s := range testGuide(c.model.t).Stages {
			if strings.Contains(m.Text, "지금 단계는 \""+s.Title+"\"이다") {
				c.stage = s.ID
			}
		}
	}
	c.now = m
	r := c.answer()
	if r.Cleanup == "" {
		r.Cleanup = executor.CleanupConfirmed
	}
	r.Model = "fake/model"
	if !opencode.ProviderReason(r.Reason) {
		r.Steps = 1
	}
	return r
}

// answer is what the message ends with.
func (c *chat) answer() (r opencode.Reply) {
	refused := opencode.Reply{Reason: "model_unavailable", Provider: &opencode.ProviderFailure{Status: http.StatusBadRequest, Error: "provider.invalid-request"}}
	if c.full() {
		return refused
	}
	defer func() {
		if x := recover(); x == (tooMany{}) {
			refused.StepDone = true
			r = refused
		} else if x != nil {
			panic(x)
		}
	}()
	return c.model.turn(c)
}

func (c *chat) rpc(method string, params any) map[string]any {
	c.model.t.Helper()
	body, _ := json.Marshal(object{"jsonrpc": "2.0", "id": 1, "method": method, "params": params})
	ep := c.now.Server.Endpoint()
	req, _ := http.NewRequest(http.MethodPost, ep.URL, bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+ep.Token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		c.model.t.Error(err)
		return nil
	}
	defer resp.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	r, _ := out["result"].(map[string]any)
	return r
}

// tools are the names the conversation is offered.
func (c *chat) tools() []string {
	var out []string
	l, _ := c.rpc("tools/list", object{})["tools"].([]any)
	for _, x := range l {
		name, _ := x.(map[string]any)["name"].(string)
		out = append(out, name)
	}
	return out
}

// says is the description a tool is offered with.
func (c *chat) says(tool string) string {
	l, _ := c.rpc("tools/list", object{})["tools"].([]any)
	for _, x := range l {
		if d := x.(map[string]any); d["name"] == tool {
			s, _ := d["description"].(string)
			return s
		}
	}
	return ""
}

// try calls a tool and returns its text and whether it was refused.
func (c *chat) try(tool string, args any) (string, bool) {
	r := c.rpc("tools/call", object{"name": tool, "arguments": args})
	text := ""
	l, _ := r["content"].([]any)
	for _, x := range l {
		s, _ := x.(map[string]any)["text"].(string)
		text += s
		if x.(map[string]any)["type"] == "image" {
			c.pictures++
		}
	}
	if c.full() {
		panic(tooMany{})
	}
	refused, _ := r["isError"].(bool)
	return text, refused
}

// use is try for a call that has to work.
func (c *chat) use(tool string, args any) string {
	c.model.t.Helper()
	text, refused := c.try(tool, args)
	if refused && !c.model.lenient {
		c.model.t.Errorf("%s, conversation %d: %s: %s", c.stage, c.n, tool, text)
	}
	return text
}

func (c *chat) record(list string, entries ...object) {
	c.model.t.Helper()
	for _, e := range entries {
		c.use("record", object{"list": list, "entry": e})
	}
}

func (c *chat) finish(status, reason, unblock string) opencode.Reply {
	c.model.t.Helper()
	c.use("finish", object{"status": status, "reason": reason, "unblock": unblock})
	return opencode.Reply{Text: "끝"}
}

// share are the ids the first message makes the conversation responsible
// for.
func (c *chat) share() []string {
	_, rest, ok := strings.Cut(c.texts[0], "이 대화는 다음만 맡는다: ")
	if !ok {
		_, rest, ok = strings.Cut(c.texts[0], "\n점검 기록(checklist_id) · ")
	}
	if !ok {
		return nil
	}
	line, _, _ := strings.Cut(rest, "\n")
	return strings.Split(line, ", ")
}

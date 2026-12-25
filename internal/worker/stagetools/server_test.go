package stagetools

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeSet offers the named tools; do answers them.
type fakeSet struct {
	names []string
	do    func(ctx context.Context, name string, args json.RawMessage) Result
}

func (f fakeSet) Definitions() []Definition {
	var out []Definition
	for _, n := range f.names {
		out = append(out, Definition{Name: n, Description: "about " + n, InputSchema: json.RawMessage(`{"type":"object","properties":{}}`)})
	}
	return out
}

func (f fakeSet) Call(ctx context.Context, name string, args json.RawMessage) Result {
	if f.do == nil {
		return Result{Text: name + " " + string(args)}
	}
	return f.do(ctx, name, args)
}

// rpc sends one request to s as OpenCode does and returns the result.
func rpc(t *testing.T, s *Server, method string, params any) json.RawMessage {
	t.Helper()
	b, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": params})
	if err != nil {
		t.Fatal(err)
	}
	ep := s.Endpoint()
	req, _ := http.NewRequest(http.MethodPost, ep.URL, bytes.NewReader(b))
	req.Header.Set("Authorization", "Bearer "+ep.Token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var out struct {
		Result json.RawMessage `json:"result"`
		Error  json.RawMessage `json:"error"`
	}
	if err := json.Unmarshal(raw, &out); err != nil || out.Error != nil {
		t.Fatalf("%s: %s", method, raw)
	}
	return out.Result
}

func TestServeOffersEverySetUnderOneEndpoint(t *testing.T) {
	s, err := Serve(t.Context(), fakeSet{names: []string{"one"}}, fakeSet{names: []string{"two"}})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if ep := s.Endpoint(); !strings.HasPrefix(ep.URL, "http://127.0.0.1:") || !strings.HasSuffix(ep.URL, "/mcp") || len(ep.Token) < 32 {
		t.Fatalf("endpoint %q with a token of %d characters", ep.URL, len(ep.Token))
	}
	if listed, called := s.ToolActivity(); !listed.IsZero() || called {
		t.Fatal("listed before the list was asked for")
	}
	list := string(rpc(t, s, "tools/list", nil))
	for _, want := range []string{`"name":"one"`, `"name":"two"`, `"description":"about two"`, `"inputSchema":{`} {
		if !strings.Contains(list, want) {
			t.Errorf("list %s lacks %s", list, want)
		}
	}
	first, called := s.ToolActivity()
	if first.IsZero() || called {
		t.Fatal("the list was not noted")
	}
	if again := string(rpc(t, s, "tools/list", nil)); again != list {
		t.Fatal("a repeated tool list changed")
	}
	if listed, called := s.ToolActivity(); !listed.Equal(first) || called {
		t.Fatal("a repeated list reset the time or counted as a call")
	}
	// OpenCode names the tool with or without the server's prefix.
	for _, name := range []string{"two", "codeye_two"} {
		got := string(rpc(t, s, "tools/call", map[string]any{"name": name, "arguments": map[string]int{"a": 1}}))
		if listed, called := s.ToolActivity(); !listed.Equal(first) || !called {
			t.Fatal("a tool call was not distinguished from a list")
		}
		if !strings.Contains(got, `two {\"a\":1}`) || !strings.Contains(got, `"isError":false`) {
			t.Errorf("%s: %s", name, got)
		}
	}
}

func TestServeRejectsToolsetsThatDoNotFit(t *testing.T) {
	bad := func(d Definition) Toolset { return definitions{d} }
	object := json.RawMessage(`{"type":"object"}`)
	for name, sets := range map[string][]Toolset{
		"same name twice": {fakeSet{names: []string{"one"}}, fakeSet{names: []string{"one"}}},
		"prefixed":        {bad(Definition{Name: "codeye_one", Description: "x", InputSchema: object})},
		"empty name":      {bad(Definition{Description: "x", InputSchema: object})},
		"no description":  {bad(Definition{Name: "one", InputSchema: object})},
		"no schema":       {bad(Definition{Name: "one", Description: "x"})},
		"array schema":    {bad(Definition{Name: "one", Description: "x", InputSchema: json.RawMessage(`[]`)})},
	} {
		if s, err := Serve(t.Context(), sets...); err == nil {
			s.Close()
			t.Errorf("%s: served", name)
		}
	}
}

type definitions []Definition

func (d definitions) Definitions() []Definition                          { return d }
func (definitions) Call(context.Context, string, json.RawMessage) Result { return Result{} }

func TestServeRecordsEveryCall(t *testing.T) {
	shaped := "pass" + `word="` + strings.Repeat("ab12", 8) + `"`
	s, err := Serve(t.Context(), fakeSet{names: []string{"ok", "bad", "boom"}, do: func(_ context.Context, name string, _ json.RawMessage) Result {
		switch name {
		case "bad":
			return Result{Text: "refused: no", IsError: true}
		case "boom":
			panic("tool broke")
		}
		return Result{Text: "fine", Images: []Image{{Data: []byte{1}, MediaType: "image/png"}}}
	}})
	if err != nil {
		t.Fatal(err)
	}
	rpc(t, s, "tools/call", map[string]any{"name": "ok", "arguments": map[string]string{"path": "a.go"}})
	rpc(t, s, "tools/call", map[string]any{"name": "bad", "arguments": map[string]string{"command": "env " + shaped + " ./run"}})
	if got := string(rpc(t, s, "tools/call", map[string]any{"name": "boom"})); !strings.Contains(got, `"isError":true`) {
		t.Errorf("a broken tool answered %s", got)
	}
	if got := string(rpc(t, s, "tools/call", map[string]any{"name": "none"})); !strings.Contains(got, "unknown_tool") {
		t.Errorf("an unknown tool answered %s", got)
	}
	calls := s.Close()
	if len(calls) != 4 {
		t.Fatalf("%d calls recorded", len(calls))
	}
	if c := calls[0]; c.Tool != "ok" || c.IsError || c.Images != 1 || c.ResultBytes != 4 || string(c.Arguments) != `{"path":"a.go"}` || c.EndedAt.Before(c.StartedAt) {
		t.Errorf("first call %+v", c)
	}
	if c := calls[1]; !c.IsError || c.Refusal != "no" || c.Arguments != nil || c.ArgumentBytes == 0 {
		t.Errorf("a call with a credential-shaped argument kept %+v", c)
	}
	if c := calls[2]; !c.IsError || c.Refusal != "tool_failed" {
		t.Errorf("broken call %+v", c)
	}
	if c := calls[3]; c.Tool != "unknown" || c.Refusal != "unknown_tool" {
		t.Errorf("unknown call %+v", c)
	}
}

func TestServeTakesABodyAWrittenFileNeeds(t *testing.T) {
	s, err := Serve(t.Context(), fakeSet{names: []string{"take"}, do: func(_ context.Context, _ string, args json.RawMessage) Result {
		return Result{Text: "got it"}
	}})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	got := string(rpc(t, s, "tools/call", map[string]any{"name": "take", "arguments": map[string]string{"content": strings.Repeat("x", 500<<10)}}))
	if !strings.Contains(got, "got it") {
		t.Errorf("%s", got)
	}
}

func TestCloseEndsACallThatIsStillWaiting(t *testing.T) {
	started := make(chan struct{})
	s, err := Serve(t.Context(), fakeSet{names: []string{"wait"}, do: func(ctx context.Context, _ string, _ json.RawMessage) Result {
		close(started)
		<-ctx.Done()
		return Result{Text: "ended"}
	}})
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	wg.Go(func() { rpc(t, s, "tools/call", map[string]any{"name": "wait"}) })
	<-started
	begin := time.Now()
	calls := s.Close()
	wg.Wait()
	if len(calls) != 1 || calls[0].EndedAt.IsZero() || time.Since(begin) > 3*time.Second {
		t.Errorf("%d calls after %s", len(calls), time.Since(begin))
	}
	if again := s.Close(); len(again) != 1 {
		t.Errorf("a second close returned %d calls", len(again))
	}
	if _, err := http.Post(s.Endpoint().URL, "application/json", nil); err == nil {
		t.Error("the port still answers")
	}
}

func TestTheServerEndsWithItsContext(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	s, err := Serve(ctx, fakeSet{names: []string{"one"}})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	cancel()
	for range 100 {
		if _, err := http.Post(s.Endpoint().URL, "application/json", nil); err != nil {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Error("the port still answers after the context ended")
}

package toolrpc

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func handler(t *testing.T) *Handler {
	t.Helper()
	token, err := NewToken()
	if err != nil {
		t.Fatal(err)
	}
	return &Handler{Token: token, MaxBody: 1024,
		Tools: func() any { return []map[string]any{{"name": "echo"}} },
		Call: func(_ context.Context, name string, args json.RawMessage) any {
			return Result{Content: []Content{Text(name + " " + string(args)), Image([]byte{1, 2}, "image/png")}}
		}}
}

func post(t *testing.T, h *Handler, method, path, token, body string) (int, string) {
	t.Helper()
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	b, _ := io.ReadAll(w.Result().Body)
	return w.Code, string(b)
}

func TestHandlerServesOnlyItsBearerOnThePost(t *testing.T) {
	h := handler(t)
	if len(h.Token) != 64 {
		t.Fatalf("token of %d characters", len(h.Token))
	}
	ping := `{"jsonrpc":"2.0","id":1,"method":"ping"}`
	for _, c := range []struct {
		method, path, token string
		want                int
	}{
		{http.MethodPost, "/mcp", h.Token, http.StatusOK},
		{http.MethodPost, "/mcp", "", http.StatusUnauthorized},
		{http.MethodPost, "/mcp", h.Token + "x", http.StatusUnauthorized},
		{http.MethodPost, "/other", h.Token, http.StatusNotFound},
		{http.MethodGet, "/mcp", h.Token, http.StatusMethodNotAllowed},
	} {
		if got, _ := post(t, h, c.method, c.path, c.token, ping); got != c.want {
			t.Errorf("%s %s: %d, want %d", c.method, c.path, got, c.want)
		}
	}
}

func TestHandlerAnswersTheProtocol(t *testing.T) {
	h := handler(t)
	for _, c := range []struct{ name, body, want string }{
		{"asked revision", `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26"}}`, `"protocolVersion":"2025-03-26"`},
		{"unknown revision", `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"1999-01-01"}}`, `"protocolVersion":"2025-06-18"`},
		{"list", `{"jsonrpc":"2.0","id":"a","method":"tools/list"}`, `{"id":"a","jsonrpc":"2.0","result":{"tools":[{"name":"echo"}]}}`},
		{"call", `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"echo","arguments":{"a":1}}}`, `"text":"echo {\"a\":1}"`},
		{"image", `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"echo"}}`,
			`{"type":"image","data":"` + base64.StdEncoding.EncodeToString([]byte{1, 2}) + `","mimeType":"image/png"}`},
		{"unknown method", `{"jsonrpc":"2.0","id":3,"method":"resources/list"}`, `"code":-32601`},
		{"bad params", `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":[]}`, `"code":-32602`},
		{"not json", `{`, `"code":-32700`},
		{"too long", `{"jsonrpc":"2.0","id":3,"method":"ping","params":"` + strings.Repeat("x", 1024) + `"}`, `"code":-32700`},
	} {
		code, got := post(t, h, http.MethodPost, "/mcp", h.Token, c.body)
		if code != http.StatusOK || !strings.Contains(got, c.want) {
			t.Errorf("%s: %d %s, want %s", c.name, code, got, c.want)
		}
	}
	if code, got := post(t, h, http.MethodPost, "/mcp", h.Token, `{"jsonrpc":"2.0","method":"notifications/initialized"}`); code != http.StatusAccepted || got != "" {
		t.Errorf("notification: %d %q", code, got)
	}
}

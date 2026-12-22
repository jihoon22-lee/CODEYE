package opencode

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/stagetools"
)

// onePixel is a PNG.
const onePixel = "\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR\x00\x00\x00\x01\x00\x00\x00\x01\x08\x06\x00\x00\x00\x1f\x15\xc4\x89\x00\x00\x00\rIDATx\x9cc\xf8\xcf\xc0\xf0\x1f\x00\x05\x00\x01\xff\x89\x99=\x1d\x00\x00\x00\x00IEND\xaeB`\x82"

// screenSet is a tool that answers every call with a picture.
type screenSet struct{}

func (screenSet) Definitions() []stagetools.Definition {
	return []stagetools.Definition{{Name: "screen", Description: "Show the screen.", InputSchema: json.RawMessage(`{"type":"object","properties":{},"additionalProperties":false}`)}}
}

func (screenSet) Call(context.Context, string, json.RawMessage) stagetools.Result {
	return stagetools.Result{Text: "the page", Images: []stagetools.Image{{Data: []byte(onePixel), MediaType: "image/png"}}}
}

// pictureUpstream is a loopback chat completions server that takes at most
// limit pictures in one request and answers a request with more with HTTP
// 400. Every other request gets a call of the screen tool.
type pictureUpstream struct {
	limit int
	mu    sync.Mutex
	// got are the pictures of each request.
	got []int
}

func (u *pictureUpstream) pictures() []int {
	u.mu.Lock()
	defer u.mu.Unlock()
	return slices.Clone(u.got)
}

func (u *pictureUpstream) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	raw, _ := io.ReadAll(r.Body)
	if len(offeredTools(raw)) == 0 {
		// The session's title.
		http.Error(w, "not here", http.StatusNotFound)
		return
	}
	pictures := strings.Count(string(raw), "data:image/png;base64")
	u.mu.Lock()
	u.got = append(u.got, pictures)
	n := len(u.got)
	u.mu.Unlock()
	if pictures > u.limit {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		fmt.Fprint(w, `{"error":{"message":"too many pictures","type":"invalid_request_error"}}`)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	for _, c := range []map[string]any{
		{"index": 0, "delta": map[string]any{"role": "assistant", "tool_calls": []any{map[string]any{"index": 0, "id": fmt.Sprintf("call_screen_%d", n), "type": "function",
			"function": map[string]any{"name": "codeye_screen", "arguments": "{}"}}}}, "finish_reason": nil},
		{"index": 0, "delta": map[string]any{}, "finish_reason": "tool_calls"},
	} {
		data, _ := json.Marshal(map[string]any{"id": "c1", "object": "chat.completion.chunk", "created": 1, "model": "m", "choices": []any{c}})
		fmt.Fprintf(w, "data: %s\n\n", data)
	}
	fmt.Fprint(w, "data: [DONE]\n\n")
}

// TC-1829: through the real OpenCode every request of a session holds the
// pictures before it again. The first request with more than the server
// takes ends the message at once with the server's status, and so does every
// later message of that session.
func TestLiveServerRefusesPictures(t *testing.T) {
	bin, release := liveBin(t)
	up := &pictureUpstream{limit: 3}
	upstream := httptest.NewServer(up)
	defer upstream.Close()
	file := map[string]any{"model": "acct/m", "provider": map[string]any{"acct": map[string]any{"npm": "@ai-sdk/openai-compatible",
		"options": map[string]any{"baseURL": upstream.URL + "/v1", "apiKey": "fake-key-" + "0123456789"},
		"models": map[string]any{"m": map[string]any{"name": "m", "tool_call": true, "attachment": true, "modalities": map[string]any{"input": []string{"text", "image"}, "output": []string{"text"}},
			"limit": map[string]any{"context": 60000, "output": 2000}}}}}}
	data, _ := json.Marshal(file)
	path := filepath.Join(t.TempDir(), "opencode.json")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := Config{Executable: bin, Model: "acct/m", ConfigFile: path, Timeout: 2 * time.Minute}.OpenSession(&executor.Executor{}, t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	server, err := stagetools.Serve(t.Context(), screenSet{})
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	for i, want := range [][]int{{0, 1, 2, 3, 4}, {0, 1, 2, 3, 4, 4}} {
		begun := time.Now()
		r := s.Send(t.Context(), Message{Text: fmt.Sprintf("Look at the screen, message %d.", i+1), Server: server, ServerBytes: 1 << 20})
		if r.Reason != "model_unavailable" || r.Provider == nil || *r.Provider != (ProviderFailure{Status: 400, Error: "provider.invalid-request"}) || r.Cleanup != executor.CleanupConfirmed {
			t.Errorf("OpenCode %s, message %d: %+v, provider %+v", release, i+1, r, r.Provider)
		}
		if got := up.pictures(); !slices.Equal(got, want) || len(server.Calls()) != 4 {
			t.Errorf("message %d: pictures of the requests %v, %d calls", i+1, got, len(server.Calls()))
		}
		if took := time.Since(begun); took > 30*time.Second {
			t.Errorf("message %d took %s", i+1, took)
		}
	}
}

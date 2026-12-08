package opencode

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
)

// A model that never calls a tool still answers: the call ends normally, its
// record shows an exploring call with no tool call (the platform's tools
// were listed to OpenCode, so the model was offered them), and nothing is
// reported as a failure.
func TestLiveNativeConfigModelThatNeverCallsATool(t *testing.T) {
	bin := nativeBin(t)
	for _, f := range nativeFiles[:3] {
		t.Run(f.name, func(t *testing.T) {
			base, dump := startFakeUpstream(t)
			path := f.write(t, base, filepath.Join(t.TempDir(), "mcp-started"), "http://127.0.0.1:9/mcp")
			reply := nativeCall(t, bin, f, path)
			if reply.Reason != "" || reply.Exploration == nil || len(reply.Exploration.Calls) != 0 || reply.Exploration.Turns != 1 || reply.Cleanup != executor.CleanupConfirmed {
				t.Fatalf("reason %q, exploration %+v", reply.Reason, reply.Exploration)
			}
			requests := dumpedRequests(t, dump)
			if len(requests) != 1 || len(offeredTools(requests[0])) != 3 {
				t.Fatalf("%d requests, tools offered %v", len(requests), offeredTools(requests[0]))
			}
		})
	}
}

// A tool the platform does not provide, asked for by the model, is not run:
// the call ends policy_blocked, as for every other provider kind.
func TestLiveNativeConfigForeignToolIsBlocked(t *testing.T) {
	bin := nativeBin(t)
	for _, f := range nativeFiles[:2] {
		t.Run(f.name, func(t *testing.T) {
			base, _ := startFakeUpstream(t, "--tools", "foreign")
			path := f.write(t, base, filepath.Join(t.TempDir(), "mcp-started"), "http://127.0.0.1:9/mcp")
			reply := nativeCall(t, bin, f, path)
			if reply.Reason != "policy_blocked" || reply.Cleanup != executor.CleanupConfirmed {
				t.Fatalf("reason %q, cleanup %s", reply.Reason, reply.Cleanup)
			}
		})
	}
}

// chatServer is a loopback chat completions server whose answer to a request
// that offers tools is the function's; a request that offers none is
// answered with a plain stop.
func chatServer(t *testing.T, onTools func(w http.ResponseWriter)) (base string) {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if tools, _ := body["tools"].([]any); len(tools) > 0 {
			onTools(w)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"id\":\"c\",\"object\":\"chat.completion.chunk\",\"created\":1,\"model\":\"m\",\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"content\":\"{}\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
	}))
	t.Cleanup(server.Close)
	return server.URL
}

// A self-served model that cannot do tool calls fails in one of two shapes,
// and the call says which. A server that refuses a request carrying tools
// ends the call as a provider failure; no tool call is recorded and no
// answer is taken. A model that writes the tool call as text instead of
// calling it gives an answer that is not the requested one; no tool call is
// recorded either, and the text is not run.
func TestLiveNativeConfigModelThatCannotCallTools(t *testing.T) {
	bin := nativeBin(t)
	f := nativeFiles[0]
	t.Run("server rejects tools", func(t *testing.T) {
		base := chatServer(t, func(w http.ResponseWriter) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			fmt.Fprint(w, `{"error":{"message":"tools are not supported by this model","type":"invalid_request_error"}}`)
		})
		path := f.write(t, base, filepath.Join(t.TempDir(), "mcp-started"), "http://127.0.0.1:9/mcp")
		reply := nativeCall(t, bin, f, path)
		if reply.Reason == "" || reply.Reason == "policy_blocked" || reply.Exploration == nil || len(reply.Exploration.Calls) != 0 || len(reply.Output) != 0 {
			t.Fatalf("reason %q, exploration %+v, output %s", reply.Reason, reply.Exploration, reply.Output)
		}
		t.Logf("the call ended %q after %d turns", reply.Reason, reply.Exploration.Turns)
	})
	t.Run("tool call written as text", func(t *testing.T) {
		base := chatServer(t, func(w http.ResponseWriter) {
			w.Header().Set("Content-Type", "text/event-stream")
			text, _ := json.Marshal(`{"name":"codeye_list_files","arguments":{}}`)
			fmt.Fprintf(w, "data: {\"id\":\"c\",\"object\":\"chat.completion.chunk\",\"created\":1,\"model\":\"m\",\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"content\":%s},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n", text)
		})
		path := f.write(t, base, filepath.Join(t.TempDir(), "mcp-started"), "http://127.0.0.1:9/mcp")
		reply := nativeCall(t, bin, f, path)
		if reply.Reason == "" || reply.Exploration == nil || len(reply.Exploration.Calls) != 0 {
			t.Fatalf("reason %q, exploration %+v", reply.Reason, reply.Exploration)
		}
		t.Logf("the call ended %q", reply.Reason)
	})
}

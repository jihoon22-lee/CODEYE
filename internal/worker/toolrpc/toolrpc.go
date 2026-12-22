// Package toolrpc is the transport of the platform's tool servers: the part
// of the Model Context Protocol OpenCode speaks to a remote tool server, as
// JSON-RPC over HTTP POST /mcp behind a bearer token. What the tools are and
// what a call does belongs to the server that uses it (internal/worker/explore,
// internal/worker/stagetools).
package toolrpc

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"

	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
)

// protocolVersions are the MCP revisions a server answers in; OpenCode
// 1.19.6 asks for 2025-11-25.
var protocolVersions = []string{"2025-11-25", "2025-06-18", "2025-03-26"}

// NewToken is a fresh bearer token (executor.ToolEndpoint's language).
func NewToken() (string, error) {
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(raw[:]), nil
}

// Result is a tool call's result as the protocol sends it.
type Result struct {
	Content []Content `json:"content"`
	IsError bool      `json:"isError"`
}

// Content is one block of a result: Text or Image makes it.
type Content struct {
	Type     string `json:"type"`
	Text     string `json:"text"`
	data     string
	mimeType string
}

// Text is a text block.
func Text(s string) Content { return Content{Type: "text", Text: s} }

// Image is an image block of the bytes b.
func Image(b []byte, mediaType string) Content {
	return Content{Type: "image", data: base64.StdEncoding.EncodeToString(b), mimeType: mediaType}
}

// MarshalJSON writes only the fields the block's type has.
func (c Content) MarshalJSON() ([]byte, error) {
	if c.Type == "image" {
		return json.Marshal(struct {
			Type     string `json:"type"`
			Data     string `json:"data"`
			MimeType string `json:"mimeType"`
		}{c.Type, c.data, c.mimeType})
	}
	return json.Marshal(struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}{c.Type, c.Text})
}

// Handler serves one tool server's endpoint.
type Handler struct {
	Token string
	// MaxBody bounds one request's body; a longer one is a parse error.
	MaxBody int64
	// Tools is the tools/list answer's tools.
	Tools func() any
	// Call serves one tools/call; its value is the call's result.
	Call func(ctx context.Context, name string, args json.RawMessage) any
}

type request struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	got := r.Header.Get("Authorization")
	if subtle.ConstantTimeCompare([]byte(got), []byte("Bearer "+h.Token)) != 1 {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	if r.URL.Path != "/mcp" {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodPost {
		// No server-initiated stream and no session to end.
		w.Header().Set("Allow", "POST")
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, h.MaxBody+1))
	var req request
	if err != nil || int64(len(body)) > h.MaxBody || json.Unmarshal(body, &req) != nil || req.JSONRPC != "2.0" {
		write(w, nil, nil, &rpcError{Code: -32700, Message: "parse error"})
		return
	}
	if len(req.ID) == 0 {
		// A notification (initialized, cancelled): nothing to answer and
		// nothing served is taken back.
		w.WriteHeader(http.StatusAccepted)
		return
	}
	switch req.Method {
	case "initialize":
		var p struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		_ = json.Unmarshal(req.Params, &p)
		version := protocolVersions[1]
		for _, v := range protocolVersions {
			if v == p.ProtocolVersion {
				version = v
			}
		}
		write(w, req.ID, map[string]any{"protocolVersion": version, "capabilities": map[string]any{"tools": map[string]any{}},
			"serverInfo": map[string]string{"name": executor.ToolServer, "version": "1"}}, nil)
	case "ping":
		write(w, req.ID, map[string]any{}, nil)
	case "tools/list":
		write(w, req.ID, map[string]any{"tools": h.Tools()}, nil)
	case "tools/call":
		var p struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if json.Unmarshal(req.Params, &p) != nil {
			write(w, req.ID, nil, &rpcError{Code: -32602, Message: "invalid params"})
			return
		}
		write(w, req.ID, h.Call(r.Context(), p.Name, p.Arguments), nil)
	default:
		write(w, req.ID, nil, &rpcError{Code: -32601, Message: "method not found"})
	}
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func write(w http.ResponseWriter, id json.RawMessage, result any, e *rpcError) {
	out := map[string]any{"jsonrpc": "2.0", "id": id}
	if id == nil {
		out["id"] = nil
	}
	if e != nil {
		out["error"] = e
	} else {
		out["result"] = result
	}
	b, _ := json.Marshal(out)
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(b)
}

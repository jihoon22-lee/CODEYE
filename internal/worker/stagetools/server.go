// Package stagetools is the tool server of one stage's model session
// (docs/EXECUTION.md#명령-도구): the tools a stage offers, behind one loopback
// endpoint. A Toolset is a group of tools; this package gives the read set
// (the snapshot's files) and the command set (the stage's isolated space),
// and the stage's own recording tools join them as another set.
package stagetools

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/credshape"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/toolrpc"
)

// Definition is one tool as the model sees it. Name has no codeye_ prefix:
// OpenCode puts the server's name in front of it.
type Definition struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"inputSchema"`
}

// Image is a picture a tool returns next to its text.
type Image struct {
	Data      []byte
	MediaType string
}

// Result is what a tool call answers.
type Result struct {
	Text    string
	IsError bool
	Images  []Image

	// Worker-local references only. The stage records them after the
	// answer fits its budget, never by interpreting the returned text.
	Shown          []LineRange `json:"-"`
	CheckedCommand string      `json:"-"`
}

// Refused is the result of a call the tool did not carry out: a stable code
// and, when it helps the next call, why.
func Refused(code, detail string) Result {
	text := refusedPrefix + code
	if detail != "" {
		text += " (" + detail + ")"
	}
	return Result{Text: text, IsError: true}
}

const refusedPrefix = "refused: "

// Toolset is a group of tools. Call may run concurrently: a model can ask
// for several tools at once. Its context ends when the server closes.
type Toolset interface {
	Definitions() []Definition
	Call(ctx context.Context, name string, args json.RawMessage) Result
}

// CallRecord is one tool call. Arguments are kept when they are short and
// hold nothing shaped like a credential; ArgumentBytes is always their size.
type CallRecord struct {
	Tool          string          `json:"tool"`
	StartedAt     time.Time       `json:"started_at"`
	EndedAt       time.Time       `json:"ended_at"`
	Arguments     json.RawMessage `json:"arguments,omitempty"`
	ArgumentBytes int             `json:"argument_bytes"`
	ResultBytes   int             `json:"result_bytes"`
	Images        int             `json:"images,omitempty"`
	IsError       bool            `json:"is_error,omitempty"`
	// Refusal is the code of a refused call.
	Refusal string `json:"refusal,omitempty"`
}

const (
	// maxRequestBody bounds one tool request: a written file (MaxWriteBytes)
	// escaped as JSON fits.
	maxRequestBody = 4 << 20
	// maxRecordedArguments bounds the arguments a CallRecord keeps.
	maxRecordedArguments = 2 << 10
	// closeWait is how long Close waits for a call before it drops the
	// connection.
	closeWait = 5 * time.Second
)

// Codes of calls no toolset answered.
const (
	RefuseUnknownTool = "unknown_tool"
	RefuseToolFailed  = "tool_failed"
)

var (
	toolName    = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)
	refusalCode = regexp.MustCompile(`^` + refusedPrefix + `([a-z0-9_]{1,64})\b`)
)

// Server is the tool endpoint of one model session.
type Server struct {
	token string
	ln    net.Listener
	http  *http.Server
	done  chan struct{}
	ctx   context.Context
	stop  context.CancelFunc
	once  sync.Once

	defs   []Definition
	owners map[string]Toolset

	mu     sync.Mutex
	calls  []CallRecord
	listed time.Time
	open   sync.WaitGroup
	closed bool
}

// Serve binds a fresh loopback port and serves sets until Close or until
// ctx ends. Two sets that name the same tool are an error.
func Serve(ctx context.Context, sets ...Toolset) (*Server, error) {
	s := &Server{done: make(chan struct{}), owners: map[string]Toolset{}, defs: []Definition{}}
	for _, set := range sets {
		for _, d := range set.Definitions() {
			if err := d.validate(); err != nil {
				return nil, err
			}
			if s.owners[d.Name] != nil {
				return nil, fmt.Errorf("two tools are named %s", d.Name)
			}
			s.owners[d.Name] = set
			d.InputSchema = bytes.Clone(d.InputSchema)
			s.defs = append(s.defs, d)
		}
	}
	token, err := toolrpc.NewToken()
	if err != nil {
		return nil, err
	}
	if s.ln, err = net.Listen("tcp4", "127.0.0.1:0"); err != nil {
		return nil, err
	}
	s.token = token
	s.ctx, s.stop = context.WithCancel(ctx)
	s.http = &http.Server{Handler: &toolrpc.Handler{Token: token, MaxBody: maxRequestBody, Tools: s.list, Call: s.call},
		ReadHeaderTimeout: 10 * time.Second, MaxHeaderBytes: 16 << 10}
	go func() {
		defer close(s.done)
		_ = s.http.Serve(s.ln)
	}()
	context.AfterFunc(s.ctx, func() { _ = s.ln.Close() })
	return s, nil
}

func (d Definition) validate() error {
	var schema struct {
		Type string `json:"type"`
	}
	switch {
	case !toolName.MatchString(d.Name) || strings.HasPrefix(d.Name, executor.ToolServer+"_"):
		return fmt.Errorf("tool name %q", d.Name)
	case strings.TrimSpace(d.Description) == "":
		return fmt.Errorf("tool %s has no description", d.Name)
	case json.Unmarshal(d.InputSchema, &schema) != nil || schema.Type != "object":
		return errors.New("tool " + d.Name + ": the input schema is not an object schema")
	}
	return nil
}

// Endpoint is the URL and token OpenCode's managed profile names.
func (s *Server) Endpoint() *executor.ToolEndpoint {
	return &executor.ToolEndpoint{URL: "http://" + s.ln.Addr().String() + "/mcp", Token: s.token}
}

// ToolActivity reports when the catalog was first requested and whether
// the conversation has actually called a tool. A later list request cannot
// move the first one forward or invalidate a cached catalog.
func (s *Server) ToolActivity() (firstList time.Time, called bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.listed, len(s.calls) != 0
}

// Calls are the calls that ended so far, in the order they ended.
func (s *Server) Calls() []CallRecord {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]CallRecord(nil), s.calls...)
}

// Close stops the endpoint and returns the calls. A call still being served
// sees its context end first. Close may be called again.
func (s *Server) Close() []CallRecord {
	s.once.Do(func() {
		s.mu.Lock()
		s.closed = true
		s.mu.Unlock()
		s.stop()
		ctx, cancel := context.WithTimeout(context.Background(), closeWait)
		defer cancel()
		if err := s.http.Shutdown(ctx); err != nil {
			_ = s.http.Close()
		}
		<-s.done
		s.open.Wait()
	})
	return s.Calls()
}

func (s *Server) list() any {
	s.mu.Lock()
	if s.listed.IsZero() {
		s.listed = time.Now()
	}
	s.mu.Unlock()
	return s.defs
}

func (s *Server) call(reqCtx context.Context, name string, args json.RawMessage) any {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return rpcResult(Refused("session_ended", ""))
	}
	s.open.Add(1)
	s.mu.Unlock()
	defer s.open.Done()

	name = strings.TrimPrefix(name, executor.ToolServer+"_")
	rec := CallRecord{Tool: name, StartedAt: time.Now().UTC(), ArgumentBytes: len(args)}
	var res Result
	if set := s.owners[name]; set == nil {
		rec.Tool = "unknown"
		res = Refused(RefuseUnknownTool, "")
	} else {
		ctx, cancel := context.WithCancel(s.ctx)
		stop := context.AfterFunc(reqCtx, cancel)
		res = safeCall(ctx, set, name, args)
		stop()
		cancel()
	}
	rec.EndedAt = time.Now().UTC()
	rec.ResultBytes, rec.Images, rec.IsError = len(res.Text), len(res.Images), res.IsError
	if m := refusalCode.FindStringSubmatch(res.Text); res.IsError && m != nil {
		rec.Refusal = m[1]
	}
	if len(args) > 0 && len(args) <= maxRecordedArguments && !bytes.Equal(args, []byte("null")) && !holdsCredential(args) {
		rec.Arguments = append(json.RawMessage(nil), args...)
	}
	s.mu.Lock()
	s.calls = append(s.calls, rec)
	s.mu.Unlock()
	return rpcResult(res)
}

// holdsCredential looks at the arguments' strings as the tool read them:
// JSON's escapes would hide a quoted value's shape.
func holdsCredential(args json.RawMessage) bool {
	var v any
	if json.Unmarshal(args, &v) != nil {
		return true
	}
	var in func(v any) bool
	in = func(v any) bool {
		switch v := v.(type) {
		case string:
			return credshape.Credential([]byte(v))
		case []any:
			return slices.ContainsFunc(v, in)
		case map[string]any:
			for k, x := range v {
				if in(k) || in(x) {
					return true
				}
			}
		}
		return false
	}
	return in(v) || credshape.Credential(args)
}

// safeCall keeps a broken tool from ending the model's session: the call is
// answered as failed and the session goes on.
func safeCall(ctx context.Context, set Toolset, name string, args json.RawMessage) (res Result) {
	defer func() {
		if recover() != nil {
			res = Refused(RefuseToolFailed, "the tool failed inside the platform; this is not the project's fault")
		}
	}()
	return set.Call(ctx, name, args)
}

func rpcResult(r Result) toolrpc.Result {
	out := toolrpc.Result{Content: []toolrpc.Content{toolrpc.Text(r.Text)}, IsError: r.IsError}
	for _, i := range r.Images {
		out.Content = append(out.Content, toolrpc.Image(i.Data, i.MediaType))
	}
	return out
}

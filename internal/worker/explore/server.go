package explore

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
)

// protocolVersions are the MCP revisions the server answers in; OpenCode
// 1.19.6 asks for 2025-11-25.
var protocolVersions = []string{"2025-11-25", "2025-06-18", "2025-03-26"}

// Server is the tool endpoint of one model call.
type Server struct {
	src    Source
	budget Budget
	cancel func(cause error)
	token  string
	ln     net.Listener
	http   *http.Server
	done   chan struct{}

	// work serves one tool call at a time and is held across its reads;
	// mu guards the log and closed and is never held across I/O, so the
	// tool list and Close do not wait for a read. ctx ends with Close: a
	// search stops between files.
	work sync.Mutex
	ctx  context.Context
	stop context.CancelFunc
	once sync.Once

	mu       sync.Mutex
	log      Log
	used     int // bytes served
	counted  int // tool calls served or refused within the budget
	over     int // tool calls after the budget message
	stored   int // JSON bytes the log adds to the call's record
	closed   bool
	closeLog Log

	// sess is the session this server serves one message of (nil: the
	// per-call profile); message is that message's number in the session.
	sess    *Session
	message int
	// scan bounds the files one search or listing checks; searchTime the
	// wall-clock time of one session search.
	scan       scanBounds
	searchTime time.Duration
}

// scanBounds are the files and manifest bytes one search or listing checks.
type scanBounds struct {
	searchFiles, listFiles int
	bytes                  int64
}

// Start binds a fresh loopback port and serves src under budget until
// Close. cancel is called once with the reason the model call must end:
// ErrBudgetExceeded when the model calls on past the budget's grace,
// ErrSourceFailed when reading the source failed; the caller then cancels
// the model call with that cause.
func Start(src Source, budget Budget, cancel func(cause error)) (*Server, error) {
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return nil, err
	}
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	s := &Server{src: src, budget: budget.Resolved(), cancel: cancel, token: hex.EncodeToString(raw[:]), ln: ln, done: make(chan struct{}),
		scan: scanBounds{searchFiles: MaxSearchFiles, listFiles: maxListEntries, bytes: MaxSearchBytes}}
	s.serve()
	return s, nil
}

// StartSession starts the tool server of one message of sess: the session
// profile's tools and bounds over src, continuing the session's counts,
// budget, served ranges, findings and log. cancel is as Start's; the
// grace after the budget message is counted per message.
func StartSession(src Source, sess *Session, cancel func(cause error)) (*Server, error) {
	if sess == nil {
		return nil, errors.New("no session")
	}
	sess.mu.Lock()
	closed := sess.closed
	sess.mu.Unlock()
	if closed {
		return nil, errors.New("session closed")
	}
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return nil, err
	}
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	p := sess.p
	sess.mu.Lock()
	sess.counts.Messages++
	message := sess.counts.Messages
	if sess.started.IsZero() {
		sess.started = sess.now()
	}
	sess.mu.Unlock()
	s := &Server{src: src, cancel: cancel, token: hex.EncodeToString(raw[:]), ln: ln, done: make(chan struct{}), sess: sess, message: message,
		budget: Budget{ToolCalls: p.ToolCalls, Bytes: p.Bytes, ReadLines: p.ReadLines, ReadBytes: p.ReadBytes, Grace: p.Grace},
		scan:   scanBounds{searchFiles: p.SearchFiles, listFiles: p.SearchFiles, bytes: p.SearchBytes}, searchTime: SearchTime}
	s.serve()
	return s, nil
}

func (s *Server) serve() {
	s.ctx, s.stop = context.WithCancel(context.Background())
	s.http = &http.Server{Handler: s, ReadHeaderTimeout: 10 * time.Second, MaxHeaderBytes: 16 << 10}
	go func() {
		defer close(s.done)
		_ = s.http.Serve(s.ln)
	}()
}

// Endpoint is the URL and token OpenCode's managed profile names.
func (s *Server) Endpoint() *executor.ToolEndpoint {
	return &executor.ToolEndpoint{URL: "http://" + s.ln.Addr().String() + "/mcp", Token: s.token}
}

// Close stops the endpoint (the port is closed when it returns) and
// returns the log. A request still being handled finishes first (a search
// stops at its next file); a request after that is refused unrecorded.
// Close may be called again and returns the same log.
func (s *Server) Close() Log {
	s.once.Do(func() {
		s.mu.Lock()
		s.closed = true
		s.mu.Unlock()
		s.stop()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := s.http.Shutdown(ctx); err != nil {
			_ = s.http.Close()
		}
		<-s.done
		// A call still reading after the shutdown's wait ends first.
		s.work.Lock()
		defer s.work.Unlock()
		s.mu.Lock()
		defer s.mu.Unlock()
		s.closeLog = s.log
	})
	return s.closeLog
}

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}

type toolResult struct {
	Content []textContent `json:"content"`
	IsError bool          `json:"isError"`
}

type textContent struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	got := r.Header.Get("Authorization")
	if subtle.ConstantTimeCompare([]byte(got), []byte("Bearer "+s.token)) != 1 {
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
	body, err := io.ReadAll(io.LimitReader(r.Body, 64<<10+1))
	var req rpcRequest
	if err != nil || len(body) > 64<<10 || json.Unmarshal(body, &req) != nil || req.JSONRPC != "2.0" {
		writeRPC(w, nil, nil, &rpcError{Code: -32700, Message: "parse error"})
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
		writeRPC(w, req.ID, map[string]any{"protocolVersion": version, "capabilities": map[string]any{"tools": map[string]any{}},
			"serverInfo": map[string]string{"name": executor.ToolServer, "version": "1"}}, nil)
	case "ping":
		writeRPC(w, req.ID, map[string]any{}, nil)
	case "tools/list":
		s.mu.Lock()
		s.log.Listed = true
		s.mu.Unlock()
		writeRPC(w, req.ID, map[string]any{"tools": s.tools()}, nil)
	case "tools/call":
		var p struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if json.Unmarshal(req.Params, &p) != nil {
			writeRPC(w, req.ID, nil, &rpcError{Code: -32602, Message: "invalid params"})
			return
		}
		res := s.call(p.Name, p.Arguments)
		writeRPC(w, req.ID, res, nil)
	default:
		writeRPC(w, req.ID, nil, &rpcError{Code: -32601, Message: "method not found"})
	}
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func writeRPC(w http.ResponseWriter, id json.RawMessage, result any, e *rpcError) {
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

// Tool texts as the model sees them (in English, like every provider-facing
// rule of the request). They state what each tool does, its arguments and
// bounds, its output format and what a refusal or a cut note means; how to
// use the tools is the exploration instruction's (prompts/review).
const (
	readText = "Return lines start_line..end_line of one file of the review snapshot. Output: \"path: <path>\", \"evidence_id: <id>\", " +
		"\"lines: <first>-<last> of <total>\", then each line as \"<n>| <text>\" (the number is not part of the file). " +
		"The evidence ID covers exactly lines <first>-<last>. One read returns at most %d lines or %d bytes and also stops at the end of the file " +
		"or of this request's byte budget, so <last> can be below end_line; the lines after it were not returned. " +
		"A read whose start_line alone is longer than one read allows is refused with line_too_long; one whose start_line alone is longer than " +
		"the bytes left is refused with line_exceeds_remaining_budget and the bytes left. Neither spends bytes or ends the budget, and that line " +
		"will not be served later, but a read starting at another line may still be. "
	searchText = "Find the lines that contain text exactly (case-sensitive substring, no patterns) in the files of the review snapshot a read can return, " +
		"in path order. Output: for each file with matches a line \"path: <path>\", then each match as \"  line <n>: <text>\" " +
		"(a line longer than %d bytes is shortened and ends in \"…\"). One search shows at most %d matching lines and reads at most %d files or %d MiB. " +
		"A final line in parentheses starting with \"search cut\" means the search stopped early and more matches may exist. " +
		"Matches carry no evidence ID and cannot be cited; read the lines with " + executor.ToolServer + "_" + ToolRead + " to cite them. "
	listText = "List the files of the review snapshot a read can return, one path per line in path order, without sizes. " +
		"Files a read would refuse are not listed. One listing shows at most %d paths and checks at most %d files or %d MiB. " +
		"A final line in parentheses starting with \"list cut\" means the listing stopped early and more files may exist. "
	// refusalText and budgetText end every tool text.
	refusalText = "A refused call returns \"refused: <code>\", sometimes with a detail in parentheses, and nothing of the file; " +
		"the code (such as not_in_snapshot, secret_withheld, generated_file, outside_scope, outside_change, not_project_source, file_too_large, " +
		"line_too_long, line_exceeds_remaining_budget, unreadable, invalid_arguments) says why the file or argument cannot be served, not what the file contains. "
	budgetText = "Every call, served or refused, counts against this request's exploration budget; once it is spent, every tool returns a fixed message asking for the final answer."
	// Argument texts.
	pathText   = "File path relative to the snapshot root, as " + executor.ToolServer + "_" + ToolList + " and " + executor.ToolServer + "_" + ToolSearch + " print it."
	prefixText = "Optional directory (or file) path relative to the snapshot root; only files at or below it are considered. Omit for the whole snapshot."
	startText  = "First line to return, 1-based; at most the file's line count."
	endText    = "Last line wanted, inclusive; not below start_line. A range past the end of the file stops at its last line."
	queryText  = "Exact text to find: one line of at most %d bytes."
)

func (s *Server) tools() []map[string]any {
	if s.sess != nil {
		return s.sessionTools()
	}
	b := s.budget
	arg := func(typ, text string) map[string]any { return map[string]any{"type": typ, "description": text} }
	line := func(text string) map[string]any {
		return map[string]any{"type": "integer", "minimum": 1, "description": text}
	}
	end := refusalText + budgetText
	return []map[string]any{
		{"name": ToolRead, "description": fmt.Sprintf(readText, b.ReadLines, b.ReadBytes) + end,
			"inputSchema": map[string]any{"type": "object", "properties": map[string]any{"path": arg("string", pathText), "start_line": line(startText), "end_line": line(endText)},
				"required": []string{"path", "start_line", "end_line"}}},
		{"name": ToolSearch, "description": fmt.Sprintf(searchText, maxHitBytes, maxSearchHits, MaxSearchFiles, MaxSearchBytes>>20) + end,
			"inputSchema": map[string]any{"type": "object", "properties": map[string]any{"text": arg("string", fmt.Sprintf(queryText, record.MaxToolQuery)), "path_prefix": arg("string", prefixText)}, "required": []string{"text"}}},
		{"name": ToolList, "description": fmt.Sprintf(listText, maxListEntries, maxListEntries, MaxSearchBytes>>20) + end,
			"inputSchema": map[string]any{"type": "object", "properties": map[string]any{"path_prefix": arg("string", prefixText)}}},
	}
}

// endCall asks once for the model call to be cancelled, with cause.
func (s *Server) endCall(cause error) {
	if !s.log.Cancelled {
		s.log.Cancelled = true
		if s.cancel != nil {
			s.cancel(cause)
		}
	}
}

// call serves one tool call under the budget. Calls are served one at a
// time, in arrival order, also when OpenCode sends them in parallel: the
// whole decision is made under s.work, and the log is changed under s.mu.
// The counters (s.counted, s.over, s.used, s.stored) are changed only here
// and never derived from the log. A call is served only when it can be
// recorded; Budget.Validate keeps the calls a budget lets through (its
// tool calls, its grace and the call that ends it) within
// record.MaxToolCalls, and a call past that is refused unrecorded and ends
// the model call. A call that arrives once the server is closed is refused
// unrecorded and changes nothing.
func (s *Server) call(name string, raw json.RawMessage) toolResult {
	if s.sess != nil {
		return s.sessionCall(name, raw)
	}
	s.work.Lock()
	defer s.work.Unlock()
	s.mu.Lock()
	closed := s.closed
	if !closed && len(s.log.Calls) >= record.MaxToolCalls {
		s.endCall(ErrBudgetExceeded)
		s.mu.Unlock()
		return toolResult{Content: []textContent{{"text", BudgetMessage}}, IsError: true}
	}
	s.mu.Unlock()
	if closed {
		return toolResult{Content: []textContent{{"text", "refused: the model call has ended"}}, IsError: true}
	}
	// refuse logs c refused with code; detail, when set, follows the code
	// in the result (a refusal that is not the spent budget says why).
	refuse := func(c Call, code, detail string) toolResult {
		c.Refusal, c.Bytes, c.EvidenceID, c.Hits, c.HitPaths, c.HitLines, c.Truncated, c.ScanLimited = code, 0, "", 0, nil, nil, false, false
		s.mu.Lock()
		s.log.Calls = append(s.log.Calls, c)
		s.mu.Unlock()
		s.stored += entryBytes(c)
		switch {
		case detail != "":
			return toolResult{Content: []textContent{{"text", "refused: " + code + " (" + detail + ")"}}, IsError: true}
		case code == RefuseBudget:
			return toolResult{Content: []textContent{{"text", BudgetMessage}}, IsError: true}
		}
		return toolResult{Content: []textContent{{"text", "refused: " + code}}, IsError: true}
	}
	tool := strings.TrimPrefix(name, executor.ToolServer+"_")
	c := Call{Tool: tool}
	switch tool {
	case ToolRead, ToolSearch, ToolList:
	default:
		c.Tool = record.ToolUnknown
	}
	// The record's room is part of the budget: a call is served only while
	// the largest entry a read or a search's start can add still fits, so
	// the exploration of one call stays within
	// record.MaxCallExplorationBytes (recordRoom).
	if s.counted >= s.budget.ToolCalls || s.budget.Bytes-s.used < MinReadBytes || s.recordRoom() < maxEntryBytes {
		s.over++
		s.mu.Lock()
		s.log.Exhausted = true
		if s.over > s.budget.Grace {
			s.endCall(ErrBudgetExceeded)
		}
		s.mu.Unlock()
		c.Tool = tool
		if c.Tool != ToolRead && c.Tool != ToolSearch && c.Tool != ToolList {
			c.Tool = record.ToolUnknown
		}
		return refuse(c, RefuseBudget, "")
	}
	s.counted++
	if c.Tool == record.ToolUnknown {
		return refuse(c, RefuseInvalid, "")
	}
	var args struct {
		Path       string `json:"path"`
		PathPrefix string `json:"path_prefix"`
		Start      int    `json:"start_line"`
		End        int    `json:"end_line"`
		Text       string `json:"text"`
	}
	if len(raw) > 0 && string(raw) != "null" && json.Unmarshal(raw, &args) != nil {
		return refuse(c, RefuseInvalid, "")
	}
	remain := s.budget.Bytes - s.used
	var text, code, served string
	var err error
	switch tool {
	case ToolRead:
		text, served, code, err = s.read(&c, args.Path, args.Start, args.End, remain)
	case ToolSearch:
		text, code, err = s.search(&c, args.Text, args.PathPrefix, filter{}, remain, s.recordRoom())
	case ToolList:
		text, code, err = s.list(&c, args.PathPrefix, filter{}, remain)
	}
	if err != nil {
		// The platform fails a task whose source it cannot read; so does a
		// tool read: the model call ends and the task fails.
		s.mu.Lock()
		s.log.SourceFailed = true
		s.endCall(ErrSourceFailed)
		s.mu.Unlock()
		code, text = RefuseUnreadable, ""
	}
	if code != "" {
		// A refused call's text is the refusal's detail.
		return refuse(c, code, text)
	}
	if c.Bytes > remain {
		// The tools never return more than the remaining budget; a result
		// that would is not served.
		return refuse(c, RefuseBudget, "")
	}
	s.used += c.Bytes
	s.stored += entryBytes(c)
	s.mu.Lock()
	s.log.Calls = append(s.log.Calls, c)
	if c.Tool == ToolRead {
		s.log.Served = append(s.log.Served, Served{Path: c.Path, Start: c.StartLine, End: c.EndLine, EvidenceID: c.EvidenceID, Text: served})
		s.stored += excerptBytes(c.Path, c.EvidenceID, c.StartLine, c.EndLine)
	}
	s.mu.Unlock()
	return toolResult{Content: []textContent{{"text", text}}}
}

// Record room. Every entry the log keeps is counted at its JSON size; a
// read's entry also stands for the explored excerpt it adds to the record.
// maxEntryBytes bounds what one call adds before its own checks: a read
// (two paths of at most maxPathBytes bytes as JSON, its excerpt) or a
// search's query and prefix; a search's hits are added only while they fit
// (search), each counted at its path's JSON length.
// reserveBytes keeps room for the refusals that may follow the budget
// message (the grace and the call that ends the model call).
const (
	maxPathBytes  = 4096
	maxEntryBytes = 3*maxPathBytes + 1024
	reserveBytes  = (MaxGrace + 2) * 160
)

// recordRoom is the record bytes this call may still add.
func (s *Server) recordRoom() int { return record.MaxCallExplorationBytes - reserveBytes - s.stored }

// entryBytes is a call's JSON size in the record, with its separator.
func entryBytes(c Call) int {
	b, _ := json.Marshal(c)
	return len(b) + 1
}

// excerptBytes is the JSON size of the explored excerpt a read adds.
func excerptBytes(path, id string, start, end int) int {
	b, _ := json.Marshal(record.Excerpt{ID: id, Path: path, SHA256: strings.Repeat("0", 64), Start: start, End: end, Kind: "document", Origin: record.OriginExplored})
	return len(b) + 1
}

// argument is the record of a path or prefix argument: "" and the
// refusal code when the record cannot hold it (the call keeps its length
// instead, record.ToolCall.ArgumentBytes). A path that looks like a
// credential is refused as withheld, any other unrecordable path as an
// invalid argument; so is a path longer than maxPathBytes as JSON (a
// character JSON escapes counts six bytes), which the record room does not
// hold.
func argument(c *Call, p string) (string, string) {
	switch {
	case record.RecordablePath(p) && record.JSONLen(p) <= maxPathBytes+2:
		return p, ""
	case domain.ValidateEvidencePath(p) == nil:
		c.ArgumentBytes = min(len(p), record.MaxArgumentBytes)
		return "", RefuseWithheld
	default:
		c.ArgumentBytes = min(len(p), record.MaxArgumentBytes)
		return "", RefuseInvalid
	}
}

// read serves lines start..end of path: the tool result, the served
// lines' text, or a refusal code with its detail as the result.
func (s *Server) read(c *Call, path string, start, end, remain int) (string, string, string, error) {
	path, code := argument(c, path)
	if code != "" {
		return "", "", code, nil
	}
	c.Path = path
	if start < 1 || end < start {
		return "", "", RefuseInvalid, nil
	}
	c.StartLine, c.EndLine = start, end
	asked := end
	lines, code, err := s.src.Lines(path)
	if err != nil || code != "" {
		return "", "", code, err
	}
	if start > len(lines) {
		return "", "", RefuseInvalid, nil
	}
	end = min(end, len(lines), start+s.budget.ReadLines-1)
	// A first line that no read can serve, or that is longer than what is
	// left of the budget, is refused with its length: the budget is not
	// spent, and a read of shorter lines is still served.
	switch first := len(lines[start-1]); {
	case first+1 > s.budget.ReadBytes:
		return fmt.Sprintf("line %d is %d bytes; one read serves at most %d bytes", start, first, s.budget.ReadBytes), "", RefuseLineTooLong, nil
	case first+1 > remain:
		return fmt.Sprintf("line %d is %d bytes; %d bytes of %s budget are left", start, first, remain, s.whose()), "", RefuseLineOverBudget, nil
	}
	limit := min(s.budget.ReadBytes, remain)
	var body strings.Builder
	used, last := 0, start-1
	for n := start; n <= end; n++ {
		cost := len(lines[n-1]) + 1
		if used+cost > limit {
			break
		}
		fmt.Fprintf(&body, "%d| %s\n", n, lines[n-1])
		used += cost
		last = n
	}
	id := s.src.EvidenceID(path, start, last)
	c.StartLine, c.EndLine, c.EvidenceID, c.Bytes = start, last, id, used
	// A read cut by the read cap, the remaining budget or the file's end
	// serves its first lines; the record says it was cut.
	c.Truncated = last < asked
	return fmt.Sprintf("path: %s\nevidence_id: %s\nlines: %d-%d of %d\n%s", path, id, start, last, len(lines), body.String()),
		strings.Join(lines[start-1:last], "\n"), "", nil
}

// filter is what only the session profile's search and listing take: a
// regular expression a line must match instead of the exact text, and a
// file name pattern.
type filter struct {
	re, glob *regexp.Regexp
	// deadline, when set, bounds the search's wall-clock time: it is
	// checked before every file and every line, as the end of the request
	// is (a pattern's match of one line can take milliseconds); past it the search returns what it found with a cut
	// note. The per-call profile sets none (its search is bounded by its
	// file and byte limits and exact text).
	deadline time.Time
}

func (f filter) file(p string) bool { return f.glob == nil || f.glob.MatchString(p) }

func (s *Server) search(c *Call, query, prefix string, flt filter, remain, room int) (string, string, error) {
	if flt.re == nil && !record.RecordableQuery(query) {
		c.ArgumentBytes = min(len(query), record.MaxArgumentBytes)
		return "", RefuseInvalid, nil
	}
	if prefix = strings.TrimSuffix(prefix, "/"); prefix != "" {
		var code string
		if prefix, code = argument(c, prefix); code != "" {
			return "", code, nil
		}
	}
	c.Query, c.Path = query, prefix
	// room is what the record may still take: the entry so far, then each
	// file's path and line numbers as the hits are added.
	room -= entryBytes(*c) + 64
	var out strings.Builder
	used, scanned, ended, late := 0, 0, false, false
	var scannedBytes int64
	match := func(line string) bool { return strings.Contains(line, query) }
	if flt.re != nil {
		// A pattern is matched against a line's first MaxPatternLineBytes
		// bytes: one match costs the program's size times the text, and
		// a single match cannot be stopped.
		match = func(line string) bool { return flt.re.MatchString(line[:min(len(line), MaxPatternLineBytes)]) }
	}
	expired := func() bool { return !flt.deadline.IsZero() && !time.Now().Before(flt.deadline) }
	for _, f := range s.files0() {
		if !under(f.Path, c.Path) || !flt.file(f.Path) {
			continue
		}
		if s.ctx.Err() != nil {
			// The call has ended: what was found is not shown anyway.
			c.Truncated, ended = true, true
			break
		}
		if expired() {
			c.Truncated, late = true, true
			break
		}
		if scanned >= s.scan.searchFiles || scannedBytes+f.Size > s.scan.bytes {
			c.ScanLimited = true
			break
		}
		scanned++
		scannedBytes += f.Size
		// Every gate runs before a file is matched: a withheld or refused
		// file shows no line and no sign of a match. The lines are not kept
		// past this file.
		lines, code, err := s.src.Lines(f.Path)
		if err != nil {
			return "", "", err
		}
		if code != "" {
			continue
		}
		var hits []int
		var shown strings.Builder
		for i, line := range lines {
			if !flt.deadline.IsZero() {
				if s.ctx.Err() != nil {
					c.Truncated, ended = true, true
					break
				}
				if expired() {
					c.Truncated, late = true, true
					break
				}
			}
			if !match(line) {
				continue
			}
			// A file's first hit also shows and records its path; every hit
			// its number.
			hit := fmt.Sprintf("  line %d: %s\n", i+1, cut(line, maxHitBytes))
			stored := 12
			if len(hits) == 0 {
				hit = "path: " + f.Path + "\n" + hit
				stored += record.JSONLen(f.Path) + 6
			}
			if c.Hits == maxSearchHits || used+len(hit) > remain-noteBytes || stored > room {
				c.Truncated = true
				break
			}
			shown.WriteString(hit)
			used += len(hit)
			room -= stored
			c.Hits++
			hits = append(hits, i+1)
		}
		if len(hits) > 0 {
			out.WriteString(shown.String())
			c.HitPaths = append(c.HitPaths, f.Path)
			c.HitLines = append(c.HitLines, hits)
		}
		if c.Truncated {
			break
		}
	}
	text := out.String()
	switch {
	case c.Hits == 0 && late:
		text = "no match in the lines searched before the time limit\n"
	case c.Hits == 0 && ended:
		text = "nothing is shown\n"
	case c.Hits == 0 && c.Truncated:
		text = "matching lines exist, but none is shown\n"
	case c.Hits == 0 && c.ScanLimited:
		text = "no match in the files searched\n"
	case c.Hits == 0:
		text = "no matching lines\n"
	}
	switch {
	case ended:
		text += "(search cut: the request has ended)\n"
	case late:
		text += fmt.Sprintf("(search cut: one search runs at most %d seconds; narrow it with %s)\n", int(s.searchTime/time.Second), s.narrow())
	case c.ScanLimited:
		text += fmt.Sprintf("(search cut: searched the first %d files; one search reads at most %d files or %d MiB; narrow it with %s)\n",
			scanned, s.scan.searchFiles, s.scan.bytes>>20, s.narrow())
	case c.Truncated && c.Hits == maxSearchHits && s.sess != nil:
		text += fmt.Sprintf("(search cut at %d matching lines: narrow it with path_prefix, glob, a longer text or a narrower pattern)\n", maxSearchHits)
	case c.Truncated && c.Hits == maxSearchHits:
		text += fmt.Sprintf("(search cut at %d matching lines: narrow it with path_prefix or a longer text)\n", maxSearchHits)
	case c.Truncated:
		text += "(search cut: the rest of " + s.whose() + " budget does not hold more matching lines)\n"
	}
	c.Bytes = len(text)
	return text, "", nil
}

// noteBytes is kept free of a search's or listing's lines for its closing
// note (no result, or why it was cut); every note is shorter. The byte
// budget is spent below MinReadBytes, so a served call always has it.
const noteBytes = 160

// list names the files under prefix a read may serve. A file is listed only
// once its content passed every gate (Source.Lines), so no withheld,
// generated or unreadable file is named; the files checked are bounded as a
// search's are (maxListEntries files, MaxSearchBytes bytes).
func (s *Server) list(c *Call, prefix string, flt filter, remain int) (string, string, error) {
	if prefix = strings.TrimSuffix(prefix, "/"); prefix != "" {
		var code string
		if prefix, code = argument(c, prefix); code != "" {
			return "", code, nil
		}
	}
	c.Path = prefix
	var out strings.Builder
	n, scanned, bound, ended := 0, 0, false, false
	var scannedBytes int64
	for _, f := range s.files0() {
		if !under(f.Path, c.Path) || !flt.file(f.Path) {
			continue
		}
		line := f.Path + "\n"
		switch {
		case s.ctx.Err() != nil:
			// The call has ended: what was found is not shown anyway.
			c.Truncated, ended = true, true
		case n == maxListEntries || out.Len()+len(line) > remain-noteBytes:
			c.Truncated = true
		case scanned >= s.scan.listFiles || scannedBytes+f.Size > s.scan.bytes:
			c.Truncated, bound = true, true
		}
		if c.Truncated {
			break
		}
		scanned++
		scannedBytes += f.Size
		_, code, err := s.src.Lines(f.Path)
		if err != nil {
			return "", "", err
		}
		if code != "" {
			continue
		}
		out.WriteString(line)
		n++
	}
	text := out.String()
	switch {
	case n == 0 && c.Truncated:
		text = "none is listed\n"
	case n == 0:
		text = "no files\n"
	}
	switch {
	case ended:
		text += "(list cut: the request has ended)\n"
	case bound:
		text += fmt.Sprintf("(list cut: one listing checks at most %d files or %d MiB; narrow it with %s)\n", s.scan.listFiles, s.scan.bytes>>20, s.narrow())
	case c.Truncated && n == maxListEntries:
		text += fmt.Sprintf("(list cut at %d paths: narrow it with %s)\n", maxListEntries, s.narrow())
	case c.Truncated:
		text += "(list cut: the rest of " + s.whose() + " budget does not hold more paths)\n"
	}
	c.Bytes = len(text)
	return text, "", nil
}

func (s *Server) files0() []File { return s.src.Files() }

// narrow names the arguments that narrow a search or listing.
func (s *Server) narrow() string {
	if s.sess != nil {
		return "path_prefix or glob"
	}
	return "path_prefix"
}

// whose names the budget a cut note refers to.
func (s *Server) whose() string {
	if s.sess != nil {
		return "this session's"
	}
	return "this request's"
}

func under(p, prefix string) bool {
	return prefix == "" || p == prefix || strings.HasPrefix(p, prefix+"/")
}

// cut shortens a line to at most n bytes at a rune boundary.
func cut(line string, n int) string {
	if len(line) <= n {
		return line
	}
	for n > 0 && !utf8.RuneStart(line[n]) {
		n--
	}
	return line[:n] + "…"
}

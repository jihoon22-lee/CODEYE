package explore

import (
	"encoding/json"
	"fmt"
	"regexp"
	"regexp/syntax"
	"slices"
	"strings"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
)

// Tool texts of the session profile (English, like every provider-facing
// rule of the request): what each tool does, its arguments and bounds, its
// output and what a refusal or a cut note means. How to use them is the
// instruction pack's.
const (
	sessionReadText = "Return lines start_line..end_line of one file of the review snapshot. Output: \"path: <path>\", \"evidence_id: <id>\", " +
		"\"lines: <first>-<last> of <total>\", then each line as \"<n>| <text>\" (the number is not part of the file). " +
		"One read returns at most %d lines or %d bytes and also stops at the end of the file or of this session's byte budget, so <last> can be " +
		"below end_line; the lines after it were not returned. A read whose start_line alone is longer than one read allows is refused with " +
		"line_too_long; one whose start_line alone is longer than the bytes left is refused with line_exceeds_remaining_budget and the bytes left. "
	sessionSearchText = "Find lines in the files of the review snapshot a read can return, in path order: lines that contain text exactly " +
		"(case-sensitive substring) or lines that match pattern (a Go RE2 regular expression: linear time, no backreferences, no lookaround); " +
		"give exactly one of text and pattern. path_prefix and glob limit the files searched. Output: for each file with matches a line " +
		"\"path: <path>\", then each match as \"  line <n>: <text>\" (a line longer than %d bytes is shortened and ends in \"…\"). " +
		"One search shows at most %d matching lines and reads at most %d files or %d MiB. A final line in parentheses starting with " +
		"\"search cut\" means the search stopped early and more matches may exist. A pattern is matched against the first %d bytes of " +
		"each line; one that does not compile, or compiles to more than %d instructions, is refused with invalid_pattern. One search runs at " +
		"most %d seconds. "
	sessionListText = "List the files of the review snapshot a read can return, one path per line in path order, without sizes; path_prefix " +
		"and glob limit the files listed. Files a read would refuse are not listed. One listing shows at most %d paths and checks at most %d " +
		"files or %d MiB. A final line in parentheses starting with \"list cut\" means the listing stopped early and more files may exist. "
	submitText = "Store one finding of this review. title: a short name of the problem (at most %d bytes, one line). claim: what goes wrong " +
		"and under which condition. reason: why the code shows it. category and severity: one of the listed values. locations: 1 to %d line " +
		"ranges of files a read can return, each within its file. The server checks every location the way a read checks its file, stores " +
		"the finding at once and answers \"accepted: F<n>\"; the same title with the same locations again answers the earlier ID and stores " +
		"nothing new. At most %d findings are stored per session. A refused submission returns \"refused: <code>\", with the argument it " +
		"concerns in parentheses, and stores nothing. This tool does not count against the tool budget."
	sessionRefusalText = "A refused call returns \"refused: <code>\", sometimes with a detail in parentheses, and nothing of the file; " +
		"the code (such as not_in_snapshot, secret_withheld, generated_file, outside_scope, outside_change, not_project_source, file_too_large, " +
		"line_too_long, line_exceeds_remaining_budget, unreadable, invalid_arguments, invalid_pattern) says why the file or argument cannot be " +
		"served, not what the file contains. "
	readOnlyBudgetText = "Every read, search and list call, served or refused, counts against this session's tool budget; once it is spent " +
		"they return a fixed message."
	sessionBudgetText = readOnlyBudgetText + " " + executor.ToolServer + "_" + ToolSubmit + " is still served."
	globText          = "Optional file name pattern: * matches within one path segment, ** across segments, ? one character, {a,b} either " +
		"alternative; a pattern without \"/\" matches the file name in any directory, one with \"/\" the whole path from the snapshot root."
	sessionQueryText = "Exact text to find: one line of at most %d bytes. Give text or pattern, not both."
	patternText      = "Go RE2 regular expression matched against each line, at most %d bytes. Give text or pattern, not both."
)

func (s *Server) sessionTools() []map[string]any {
	b := s.budget
	arg := func(typ, text string) map[string]any { return map[string]any{"type": typ, "description": text} }
	line := func(text string) map[string]any {
		return map[string]any{"type": "integer", "minimum": 1, "description": text}
	}
	end := sessionRefusalText + sessionBudgetText
	if !s.sess.p.OfferSubmit {
		end = sessionRefusalText + readOnlyBudgetText
	}
	location := map[string]any{"type": "object", "properties": map[string]any{"path": arg("string", pathText), "start_line": line("First cited line, 1-based."),
		"end_line": line("Last cited line, inclusive; not below start_line and at most the file's line count.")},
		"required": []string{"path", "start_line", "end_line"}}
	text := func(desc string, max int) map[string]any {
		return map[string]any{"type": "string", "minLength": 1, "maxLength": max, "description": desc}
	}
	tools := []map[string]any{
		{"name": ToolRead, "description": fmt.Sprintf(sessionReadText, b.ReadLines, b.ReadBytes) + end,
			"inputSchema": map[string]any{"type": "object", "properties": map[string]any{"path": arg("string", pathText), "start_line": line(startText), "end_line": line(endText)},
				"required": []string{"path", "start_line", "end_line"}}},
		{"name": ToolSearch, "description": fmt.Sprintf(sessionSearchText, maxHitBytes, maxSearchHits, s.scan.searchFiles, s.scan.bytes>>20,
			MaxPatternLineBytes, MaxPatternInsts, int(s.searchTime/time.Second)) + end,
			"inputSchema": map[string]any{"type": "object", "properties": map[string]any{"text": arg("string", fmt.Sprintf(sessionQueryText, record.MaxToolQuery)),
				"pattern": arg("string", fmt.Sprintf(patternText, record.MaxToolQuery)), "path_prefix": arg("string", prefixText), "glob": arg("string", globText)}}},
		{"name": ToolList, "description": fmt.Sprintf(sessionListText, maxListEntries, s.scan.listFiles, s.scan.bytes>>20) + end,
			"inputSchema": map[string]any{"type": "object", "properties": map[string]any{"path_prefix": arg("string", prefixText), "glob": arg("string", globText)}}},
		{"name": ToolSubmit, "description": fmt.Sprintf(submitText, MaxFindingTitle, MaxFindingLocations, MaxFindings),
			"inputSchema": map[string]any{"type": "object", "properties": map[string]any{
				"title":    text("Short name of the problem.", MaxFindingTitle),
				"claim":    text("What goes wrong, under which condition.", maxProse),
				"reason":   text("Why the code shows it.", maxProse),
				"category": map[string]any{"type": "string", "enum": record.Categories},
				"severity": map[string]any{"type": "string", "enum": FindingSeverities},
				"locations": map[string]any{"type": "array", "minItems": 1, "maxItems": MaxFindingLocations, "items": location,
					"description": "The line ranges that show the problem."},
			}, "required": []string{"title", "claim", "reason", "category", "severity", "locations"}}},
	}
	if !s.sess.p.OfferSubmit {
		tools = tools[:3]
	}
	return tools
}

// maxProse is the bound of model prose a record keeps (record.SafeText).
const maxProse = 2400

// sessionArgs are the arguments of every session tool.
type sessionArgs struct {
	Path       string `json:"path"`
	PathPrefix string `json:"path_prefix"`
	Start      int    `json:"start_line"`
	End        int    `json:"end_line"`
	Text       string `json:"text"`
	Pattern    string `json:"pattern"`
	Glob       string `json:"glob"`
	Title      string `json:"title"`
	Claim      string `json:"claim"`
	Reason     string `json:"reason"`
	Category   string `json:"category"`
	Severity   string `json:"severity"`
	Locations  []struct {
		Path  string `json:"path"`
		Start int    `json:"start_line"`
		End   int    `json:"end_line"`
	} `json:"locations"`
}

// sessionCall serves one tool call of a session message. Calls are served
// one at a time across the session's servers; every call, served or
// refused, is chained into the session's digest and counted, and its entry
// goes to the session's log while the log has room. Once the wrap-up has
// started, the result's one text ends with a blank line and the profile's
// note (one text, as every tool result has, so no client drops a part).
func (s *Server) sessionCall(name string, raw json.RawMessage) toolResult {
	s.work.Lock()
	defer s.work.Unlock()
	x := s.sess
	x.work.Lock()
	defer x.work.Unlock()
	s.mu.Lock()
	closed := s.closed
	s.mu.Unlock()
	x.mu.Lock()
	closed = closed || x.closed
	x.mu.Unlock()
	if closed {
		// A call after the message's server or the session was closed is
		// refused unrecorded, as the per-call profile refuses it.
		return toolResult{Content: []textContent{{Type: "text", Text: "refused: the model call has ended"}}, IsError: true}
	}
	tool := strings.TrimPrefix(name, executor.ToolServer+"_")
	e := SessionCall{Call: Call{Tool: tool}, Message: s.message}
	switch {
	case tool == ToolRead, tool == ToolSearch, tool == ToolList, tool == ToolSubmit && x.p.OfferSubmit:
	default:
		e.Tool = record.ToolUnknown
	}
	var args sessionArgs
	bad := len(raw) > 0 && string(raw) != "null" && json.Unmarshal(raw, &args) != nil
	var res toolResult
	if e.Tool == ToolSubmit {
		res = s.submit(&e, args, bad)
	} else {
		res = s.sessionExplore(&e, args, bad)
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.wrapping() {
		e.WrapUp = true
		if x.wrapCall == 0 {
			x.wrapCall = x.counts.Calls + 1
		}
		res.Content[0].Text += "\n\n" + x.p.WrapUpNote
	}
	x.note(e)
	return res
}

// refusal clears what a refused call served and answers its code.
func refusal(e *SessionCall, code, detail string) toolResult {
	c := &e.Call
	c.Refusal, c.Bytes, c.EvidenceID, c.Hits, c.HitPaths, c.HitLines, c.Truncated, c.ScanLimited = code, 0, "", 0, nil, nil, false, false
	switch {
	case detail != "":
		return toolResult{Content: []textContent{{Type: "text", Text: "refused: " + code + " (" + detail + ")"}}, IsError: true}
	case code == RefuseBudget:
		return toolResult{Content: []textContent{{Type: "text", Text: SessionBudgetMessage}}, IsError: true}
	}
	return toolResult{Content: []textContent{{Type: "text", Text: "refused: " + code}}, IsError: true}
}

// budgetRefusal answers a call past the session's tool budget with the
// fixed message of the session's tools.
func (s *Server) budgetRefusal(e *SessionCall) toolResult {
	res := refusal(e, RefuseBudget, "")
	if !s.sess.p.OfferSubmit {
		res.Content[0].Text = ReadOnlyBudgetMessage
	}
	return res
}

// sourceFailed ends the message's request on a source that could not be
// read, as the per-call profile does.
func (s *Server) sourceFailed() {
	s.sess.mu.Lock()
	s.sess.sourceFailed = true
	s.sess.mu.Unlock()
	s.mu.Lock()
	s.log.SourceFailed = true
	s.endSessionCall(ErrSourceFailed)
	s.mu.Unlock()
}

// endSessionCall is endCall that also marks the session. Called with s.mu
// held.
func (s *Server) endSessionCall(cause error) {
	if !s.log.Cancelled {
		s.sess.mu.Lock()
		s.sess.cancelled = true
		s.sess.mu.Unlock()
	}
	s.endCall(cause)
}

// sessionExplore serves a read, search or listing under the session's
// budget. The grace after the budget message is per message: a follow-up
// message may still make its own grace calls before it is cancelled.
func (s *Server) sessionExplore(e *SessionCall, a sessionArgs, bad bool) toolResult {
	x := s.sess
	x.mu.Lock()
	counted, used := x.counted, x.used
	x.mu.Unlock()
	if counted >= s.budget.ToolCalls || s.budget.Bytes-used < MinReadBytes {
		s.over++
		x.mu.Lock()
		x.exhausted = true
		x.mu.Unlock()
		s.mu.Lock()
		s.log.Exhausted = true
		if s.over > s.budget.Grace {
			s.endSessionCall(ErrBudgetExceeded)
		}
		s.mu.Unlock()
		return s.budgetRefusal(e)
	}
	x.mu.Lock()
	x.counted++
	x.counts.Budgeted++
	x.mu.Unlock()
	c := &e.Call
	if c.Tool == record.ToolUnknown || bad {
		return refusal(e, RefuseInvalid, "")
	}
	remain := s.budget.Bytes - used
	var text, code, served string
	var err error
	switch c.Tool {
	case ToolRead:
		text, served, code, err = s.read(c, a.Path, a.Start, a.End, remain)
	case ToolSearch, ToolList:
		var flt filter
		if flt, code, text = s.sessionFilter(e, a, c.Tool == ToolSearch); code != "" {
			return refusal(e, code, text)
		}
		if c.Tool == ToolSearch {
			flt.deadline = time.Now().Add(s.searchTime)
			text, code, err = s.search(c, a.Text, a.PathPrefix, flt, remain, 1<<62)
		} else {
			text, code, err = s.list(c, a.PathPrefix, flt, remain)
		}
	}
	if err != nil {
		s.sourceFailed()
		code, text = RefuseUnreadable, ""
	}
	if code != "" {
		return refusal(e, code, text)
	}
	if c.Bytes > remain {
		return s.budgetRefusal(e)
	}
	x.mu.Lock()
	x.used += c.Bytes
	x.counts.Bytes += c.Bytes
	switch c.Tool {
	case ToolRead:
		if x.ranges < maxSessionRanges || len(x.served[c.Path]) > 0 {
			x.addServed(c.Path, c.StartLine, c.EndLine)
		}
	case ToolSearch:
		x.addHits(c.HitPaths, c.HitLines)
	}
	x.mu.Unlock()
	if c.Tool == ToolRead {
		s.mu.Lock()
		s.log.Served = append(s.log.Served, Served{Path: c.Path, Start: c.StartLine, End: c.EndLine, EvidenceID: c.EvidenceID, Text: served})
		s.mu.Unlock()
	}
	return toolResult{Content: []textContent{{Type: "text", Text: text}}}
}

// sessionFilter checks a search's or listing's session arguments: exactly
// one of text and pattern for a search, a pattern Go's regexp compiles, a
// glob, each recordable as a query is. It returns the refusal code and its
// detail, or the filter.
func (s *Server) sessionFilter(e *SessionCall, a sessionArgs, search bool) (filter, string, string) {
	var flt filter
	if a.Glob != "" {
		if !record.RecordableQuery(a.Glob) {
			e.ArgumentBytes = min(len(a.Glob), record.MaxArgumentBytes)
			return flt, RefuseInvalid, "glob"
		}
		g, err := globRegexp(a.Glob)
		if err != nil {
			return flt, RefuseInvalid, "glob: " + err.Error()
		}
		e.Glob, flt.glob = a.Glob, g
	}
	if !search {
		return flt, "", ""
	}
	switch {
	case a.Pattern != "" && a.Text != "":
		return flt, RefuseInvalid, "give text or pattern, not both"
	case a.Pattern == "":
		return flt, "", ""
	case !record.RecordableQuery(a.Pattern):
		e.ArgumentBytes = min(len(a.Pattern), record.MaxArgumentBytes)
		return flt, RefuseInvalid, "pattern"
	}
	re, err := regexp.Compile(a.Pattern)
	if err != nil {
		return flt, RefuseInvalidPattern, cut(err.Error(), 200)
	}
	if n := patternSize(a.Pattern); n > MaxPatternInsts {
		return flt, RefuseInvalidPattern, fmt.Sprintf("the pattern compiles to %d instructions; at most %d", n, MaxPatternInsts)
	}
	e.Pattern, flt.re = a.Pattern, re
	return flt, "", ""
}

// patternSize is the number of instructions Go's regexp compiles a
// pattern (that already compiled) to: a match's cost grows with it.
func patternSize(pattern string) int {
	re, err := syntax.Parse(pattern, syntax.Perl)
	if err != nil {
		return 0
	}
	prog, err := syntax.Compile(re.Simplify())
	if err != nil {
		return 0
	}
	return len(prog.Inst)
}

// Glob is the file name pattern of a search or listing as the regular
// expression a path matches.
func Glob(pattern string) (*regexp.Regexp, error) { return globRegexp(pattern) }

// globRegexp turns a file name pattern into an anchored regular
// expression: * within one path segment, ** across segments (**/ also
// matches no directory), ? one character other than /, {a,b} one of the
// alternatives (not nested); every other character stands for itself. A
// pattern without / matches the last path segment.
func globRegexp(glob string) (*regexp.Regexp, error) {
	var b strings.Builder
	b.WriteString("^")
	if !strings.Contains(glob, "/") {
		b.WriteString("(?:.*/)?")
	}
	brace := false
	for i := 0; i < len(glob); i++ {
		switch ch := glob[i]; {
		case strings.HasPrefix(glob[i:], "**/"):
			b.WriteString("(?:.*/)?")
			i += 2
		case strings.HasPrefix(glob[i:], "**"):
			b.WriteString(".*")
			i++
		case ch == '*':
			b.WriteString("[^/]*")
		case ch == '?':
			b.WriteString("[^/]")
		case ch == '{' && !brace:
			brace = true
			b.WriteString("(?:")
		case ch == '{':
			return nil, fmt.Errorf("nested {")
		case ch == '}' && brace:
			brace = false
			b.WriteString(")")
		case ch == ',' && brace:
			b.WriteString("|")
		default:
			b.WriteString(regexp.QuoteMeta(glob[i : i+1]))
		}
	}
	if brace {
		return nil, fmt.Errorf("unclosed {")
	}
	b.WriteString("$")
	return regexp.Compile(b.String())
}

// submit validates and stores one finding. Its text is bounded and
// screened as model prose a record keeps (record.SafeText); every location
// passes the gates a read applies and lies within its file. The duplicate
// check comes before the limit, so a repeated submission keeps its answer.
func (s *Server) submit(e *SessionCall, a sessionArgs, bad bool) toolResult {
	x := s.sess
	if bad {
		return refusal(e, RefuseInvalid, "")
	}
	for _, f := range []struct {
		name, v string
		max     int
	}{{"title", a.Title, MaxFindingTitle}, {"claim", a.Claim, maxProse}, {"reason", a.Reason, maxProse}} {
		switch {
		case record.Sensitive([]byte(f.v)):
			return refusal(e, RefuseWithheld, f.name)
		case !record.SafeText(f.v) || len(f.v) > f.max:
			return refusal(e, RefuseInvalid, f.name)
		}
	}
	switch {
	case strings.ContainsAny(a.Title, "\r\n"):
		return refusal(e, RefuseInvalid, "title")
	case !slices.Contains(record.Categories, a.Category):
		return refusal(e, RefuseInvalid, "category")
	case !slices.Contains(FindingSeverities, a.Severity):
		return refusal(e, RefuseInvalid, "severity")
	case len(a.Locations) == 0 || len(a.Locations) > MaxFindingLocations:
		return refusal(e, RefuseInvalid, "locations")
	}
	var locs []Location
	for i, l := range a.Locations {
		name := fmt.Sprintf("locations[%d]", i)
		var probe Call
		path, code := argument(&probe, l.Path)
		if code != "" {
			return refusal(e, code, name)
		}
		lines, code, err := s.src.Lines(path)
		switch {
		case err != nil:
			s.sourceFailed()
			return refusal(e, RefuseUnreadable, name)
		case code != "":
			return refusal(e, code, name)
		case l.Start < 1 || l.End < l.Start || l.End > len(lines):
			return refusal(e, RefuseInvalid, fmt.Sprintf("%s: lines %d-%d; the file has %d lines", name, l.Start, l.End, len(lines)))
		}
		locs = append(locs, Location{Path: path, StartLine: l.Start, EndLine: l.End})
	}
	title := strings.Join(strings.Fields(a.Title), " ")
	key := findingKey(title, locs)
	x.mu.Lock()
	defer x.mu.Unlock()
	if id := x.keys[key]; id != "" {
		e.Finding = id
		return toolResult{Content: []textContent{{Type: "text", Text: "accepted: " + id + " (already stored)"}}}
	}
	if len(x.findings) >= MaxFindings {
		return refusal(e, RefuseFindingLimit, fmt.Sprintf("%d findings are stored", MaxFindings))
	}
	f := Finding{ID: fmt.Sprintf("F%d", len(x.findings)+1), Title: title, Claim: strings.TrimSpace(a.Claim), Reason: strings.TrimSpace(a.Reason),
		Category: a.Category, Severity: a.Severity, Locations: locs, Message: s.message, Call: x.counts.Calls + 1}
	if err := x.storeFinding(f); err != nil {
		return refusal(e, RefuseStoreFailed, "")
	}
	x.findings = append(x.findings, f)
	x.keys[key] = f.ID
	x.counts.Findings++
	e.Finding = f.ID
	return toolResult{Content: []textContent{{Type: "text", Text: "accepted: " + f.ID}}}
}

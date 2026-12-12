package opencode

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
	"unicode"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
)

// Codes naming what the client recovered from a reply that did not parse
// as written. They go to the call record's output_errors and, with the
// degraded-output limitation, to the report; the text that was dropped or
// replaced is never kept.
const (
	// RecoveredTrailingText: the answer was one complete JSON object (bare
	// or in the one fence that opens the reply) and the model wrote text
	// after it; the text was dropped.
	RecoveredTrailingText = "output_trailing_text_dropped"
	// RecoveredClosers: the answer's final run of closing brackets was
	// replaced by the run its open containers need.
	RecoveredClosers = "output_closers_repaired"
	// RecoveredInnerCloser: one closing bracket inside the answer did not
	// match the container it closed; of inserting the needed closer before
	// it, replacing it with that closer and deleting it, exactly one edit
	// made the answer read.
	RecoveredInnerCloser = "output_inner_closer_repaired"
	// RecoveredRepeatedAnswer: the answer was followed by text and by one
	// or more copies of the same answer (equal as canonical JSON); the
	// copies and the text were dropped.
	RecoveredRepeatedAnswer = "output_repeated_answer_dropped"
	// RecoveredNullMembers: members of the result whose value was null were
	// removed. A null member reads as an absent one for every known field,
	// so this only changes an answer that also named a field the contract
	// does not have, with no value. A member the request's contract asks to
	// be null when empty (Request.KeepNull) is neither removed nor counted.
	RecoveredNullMembers = "output_null_members_dropped"
)

// Causes of a reply whose text could not be read as an answer
// (Reply.Unreadable). They name a shape of the text, never its content.
const (
	// UnreadableNoObject: the reply holds no opening brace (empty, or text
	// only).
	UnreadableNoObject = "output_no_object"
	// UnreadableTextBefore: text precedes the first object (other than one
	// opening fence line).
	UnreadableTextBefore = "output_text_before_answer"
	// UnreadableCut: the reply ends inside the object (open containers or
	// an open string) and no recovery applied.
	UnreadableCut = "output_answer_cut"
	// UnreadableSyntax: the object holds a bracket that does not match, or
	// its brackets balance but it is not valid JSON (a misplaced colon,
	// comma or value), beyond what the recoveries read.
	UnreadableSyntax = "output_syntax_invalid"
	// UnreadableSecondAnswer: a complete object is followed by text that
	// holds another object or a code block not equal to it.
	UnreadableSecondAnswer = "output_second_answer"
	// UnreadableTextAfter: a complete object is followed by text the
	// trailing-text recovery does not drop (no blank line between them).
	UnreadableTextAfter = "output_text_after_answer"
)

// Bounds of the closing-bracket recovery. The final run is compared with
// the closers the open containers need by the fewest single-closer
// deletions and insertions that turn one into the other (an alignment, so a
// closer already in the right place costs nothing). The measured defects
// were closers too many, one missing, or one of the wrong kind: at most two
// are deleted and at most two inserted. A run that needs three edits (one
// deleted and two inserted, as when the last closer is the wrong kind and
// one more is missing) is still a slip at the end; a run needing more is a
// damaged structure and a guess about it is not a reading of the answer.
// The result is always exactly the needed closers in stack order; the
// measure only bounds how wrong the run may be.
const (
	maxClosersDropped = 2
	maxClosersAdded   = 2
	maxClosersEdited  = 3
)

// recoverAnswer reads a reply that the strict reading (unfence, then
// canonical JSON) rejected. It returns the JSON text to read in its place
// and the codes naming what it changed, or ok=false when the reply is not
// one answer with only text after it or a damaged final closing run
// (recoverTail), one answer with one mismatched closer inside it
// (recoverInnerCloser) or one answer given more than once
// (recoverRepeated). They are tried in that order; the first that reads
// is taken.
//
// recoverTail:
// The reply must open with the answer: a bare object, or one fence line
// (three backticks, optional json tag) whose first closing fence line ends
// the block. Text before the answer, a second block, a second object in the
// text after it, another fence tag and an unterminated fence stay rejected.
// Whatever is recovered is still read by the same canonical JSON and the
// same checks as a reply that parsed as written.
func recoverAnswer(text []byte) (body []byte, codes []string, ok bool) {
	if body, codes, ok = recoverTail(text); ok {
		return body, codes, true
	}
	if body, codes, ok = recoverInnerCloser(text); ok {
		return body, codes, true
	}
	return recoverRepeated(text)
}

// recoverTail is the reading of text after the answer and of its final
// closing run (A124).
func recoverTail(text []byte) (body []byte, codes []string, ok bool) {
	s := strings.TrimSpace(string(text))
	if s == "" {
		return nil, nil, false
	}
	if !strings.HasPrefix(s, "```") {
		if s[0] != '{' {
			return nil, nil, false
		}
		body, codes, ok = scanAnswer(s, true)
		return body, codes, ok && len(codes) > 0
	}
	lines := strings.Split(s, "\n")
	if tag := strings.TrimPrefix(strings.TrimSpace(lines[0]), "```"); tag != "" && !strings.EqualFold(tag, "json") {
		return nil, nil, false
	}
	closeAt := -1
	for i := 1; i < len(lines) && closeAt < 0; i++ {
		switch line := strings.TrimSpace(lines[i]); {
		case line == "```":
			closeAt = i
		case strings.HasPrefix(line, "```"):
			return nil, nil, false
		}
	}
	if closeAt < 2 {
		return nil, nil, false
	}
	var found []string
	dropped := ""
	if rest := strings.Join(lines[closeAt+1:], "\n"); strings.TrimSpace(rest) != "" {
		if !droppableText(rest) {
			return nil, nil, false
		}
		found = append(found, RecoveredTrailingText)
		dropped = rest
	}
	inner := strings.TrimSpace(strings.Join(lines[1:closeAt], "\n"))
	if inner == "" || inner[0] != '{' {
		return nil, nil, false
	}
	body, codes, ok = scanAnswer(inner, false)
	found = append(found, codes...)
	if slices.Contains(codes, RecoveredClosers) && strings.ContainsAny(dropped, "{}[]") {
		return nil, nil, false
	}
	return body, found, ok && len(found) > 0
}

// scanAnswer reads s, which starts at an opening brace, as one JSON object
// whose containers are tracked by bracket alone (strings and their escapes
// are skipped). The object ends where its brackets balance; a run of
// closing brackets after that point, or the first closing bracket that does
// not match, starts the final run. The run is replaced by the closers the
// open containers need. With no run to replace, an object that is complete
// as written comes back with no codes (and with the text after it dropped
// when allowText and the text is not part of an answer).
func scanAnswer(s string, allowText bool) (body []byte, codes []string, ok bool) {
	var stack []byte
	inString, escaped := false, false
	runStart := -1
scan:
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case inString:
			switch {
			case escaped:
				escaped = false
			case c == '\\':
				escaped = true
			case c == '"':
				inString = false
			}
		case c == '"':
			inString = true
		case c == '{':
			stack = append(stack, '}')
		case c == '[':
			stack = append(stack, ']')
		case c == '}' || c == ']':
			n := len(stack)
			if n > 0 && stack[n-1] == c {
				stack = stack[:n-1]
				if len(stack) == 0 {
					runStart = i + 1
					break scan
				}
				continue
			}
			runStart = i
			break scan
		}
	}
	if inString {
		return nil, nil, false
	}
	head, tail := s, ""
	if runStart >= 0 {
		head, tail = s[:runStart], s[runStart:]
	}
	// The final run: closing brackets with whitespace between them.
	var run []byte
	runEnd := 0
run:
	for i := 0; i < len(tail); i++ {
		switch tail[i] {
		case '}', ']':
			run = append(run, tail[i])
			runEnd = i + 1
		case ' ', '\t', '\r', '\n':
		default:
			break run
		}
	}
	after := tail[runEnd:]
	if strings.TrimSpace(after) != "" {
		if !allowText {
			return nil, nil, false
		}
		if rest, stray := strayTail(after); stray {
			// A closing fence the model added without opening one, or a
			// stray quote: a few characters no answer can hide in, taken
			// only when no line of the reply opens a fence. Text after them
			// is checked like any text after the answer.
			if hasFenceLine(s[:runStart+runEnd]) || (strings.TrimSpace(rest) != "" && (!textAfterAnswer(rest) || !droppableText(rest))) {
				return nil, nil, false
			}
		} else if !textAfterAnswer(after) || !droppableText(after) {
			return nil, nil, false
		}
		codes = append(codes, RecoveredTrailingText)
	}
	needed := len(stack)
	head = strings.TrimRight(head, " \t\r\n")
	if len(run) == 0 && needed == 0 {
		return []byte(head), codes, true
	}
	switch head[len(head)-1] {
	case ',', ':', '{', '[':
		// Not at the end of a value: closing here would invent one.
		return nil, nil, false
	}
	if runStart < 0 && head[len(head)-1] != '}' && head[len(head)-1] != ']' {
		// Open containers and no closing bracket at the end: the model had
		// not started closing, which is how a cut-off answer looks.
		return nil, nil, false
	}
	need := make([]byte, 0, needed)
	for i := needed - 1; i >= 0; i-- {
		need = append(need, stack[i])
	}
	if dropped, added, ok := closerEdits(run, need); !ok || dropped > maxClosersDropped || added > maxClosersAdded || dropped+added > maxClosersEdited {
		return nil, nil, false
	}
	out := append([]byte(head), need...)
	if strings.ContainsAny(after, "{}[]") {
		// Closers were replaced, so a bracket in the text after them could be
		// part of the answer: nothing is dropped.
		return nil, nil, false
	}
	return out, append(codes, RecoveredClosers), true
}

// closerEdits returns how many closers of run are deleted and how many of
// need are inserted by the fewest single-closer edits that turn run into
// need, and false when that takes more than maxClosersEdited edits. The
// count of edits is the insertion/deletion distance, and it fixes both
// numbers (deleted minus inserted is the difference in length), so only the
// distance is searched, in the band of diagonals the bound allows. Linear
// in the lengths.
func closerEdits(run, need []byte) (dropped, added int, ok bool) {
	const w = maxClosersEdited
	const inf = 1 << 30
	r, n := len(run), len(need)
	if r-n > w || n-r > w {
		return 0, 0, false
	}
	// row[k] is the distance for the prefixes (i, j) with j-i = k-w.
	var row, next [2*w + 1]int
	for k := range row {
		row[k] = inf
		if j := k - w; j >= 0 && j <= n {
			row[k] = j
		}
	}
	for i := 1; i <= r; i++ {
		for k := range next {
			next[k] = inf
			j := i + k - w
			if j < 0 || j > n {
				continue
			}
			best := inf
			if k+1 < len(row) && row[k+1] < inf {
				best = row[k+1] + 1 // delete run[i-1]
			}
			if k > 0 && next[k-1] < inf && next[k-1]+1 < best {
				best = next[k-1] + 1 // insert need[j-1]
			}
			if j > 0 && row[k] < best && run[i-1] == need[j-1] {
				best = row[k]
			}
			next[k] = best
		}
		row = next
	}
	d := row[n-r+w]
	if d > w {
		return 0, 0, false
	}
	return (d + r - n) / 2, (d - r + n) / 2, true
}

// strayTail reports whether the text after the answer's final closer starts
// with characters a model adds out of habit: one to three backticks (a
// closing fence for a block that was never opened) with no blank line before
// them, or a single quote directly after the closer and nothing else. rest
// is what follows the backticks.
func strayTail(after string) (rest string, ok bool) {
	t := strings.TrimLeftFunc(after, unicode.IsSpace)
	gap := after[:len(after)-len(t)]
	if strings.Count(gap, "\n") >= 2 {
		return "", false
	}
	if t == "'" && gap == "" {
		return "", true
	}
	n := 0
	for n < len(t) && t[n] == '`' {
		n++
	}
	if n < 1 || n > 3 {
		return "", false
	}
	return t[n:], true
}

// hasFenceLine reports whether a line of s starts a fence.
func hasFenceLine(s string) bool {
	for line := range strings.Lines(s) {
		if strings.HasPrefix(strings.TrimSpace(line), "```") {
			return true
		}
	}
	return false
}

// textAfterAnswer reports whether the text after a bare answer's final run
// reads as text set apart from the object: a blank line separates them, and
// it does not start with a character that continues JSON (a comma, a quote,
// a bracket).
func textAfterAnswer(after string) bool {
	rest := strings.TrimLeftFunc(after, unicode.IsSpace)
	if strings.Count(after[:len(after)-len(rest)], "\n") < 2 {
		return false
	}
	return !strings.ContainsRune(`{}[]",:`, rune(rest[0]))
}

// droppableText reports whether text after an answer may be dropped: it
// holds no fence line, no line that opens a JSON object, no workspace proof
// key and nowhere an opening brace that can start an object (followed, after
// optional whitespace, by a quote or a closing brace). One pass over the
// text; when in doubt it rejects.
func droppableText(text string) bool {
	if strings.Contains(text, `"workspace_proof"`) {
		return false
	}
	for line := range strings.Lines(text) {
		if line = strings.TrimSpace(line); strings.HasPrefix(line, "```") || strings.HasPrefix(line, "{") {
			return false
		}
	}
	for i := 0; i < len(text); i++ {
		if text[i] != '{' {
			continue
		}
		j := i + 1
		for j < len(text) && (text[j] == ' ' || text[j] == '\t' || text[j] == '\r' || text[j] == '\n') {
			j++
		}
		if j < len(text) && (text[j] == '"' || text[j] == '}') {
			return false
		}
		i = j - 1
	}
	return true
}

func validJSON(b []byte) bool {
	_, err := domain.CanonicalJSON(b)
	return err == nil
}

// mismatch returns the offset in s (which starts at an opening brace) of
// the first closing bracket that does not match the innermost open
// container, and the closer that container needs; -1 when the object ends
// (its brackets balance), the text ends first or s does not start an
// object. Strings and their escapes are skipped. open reports that the text
// ended with containers or a string still open.
func mismatch(s string) (at int, need byte, end int, open bool) {
	var stack []byte
	inString, escaped := false, false
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case inString:
			switch {
			case escaped:
				escaped = false
			case c == '\\':
				escaped = true
			case c == '"':
				inString = false
			}
		case c == '"':
			inString = true
		case c == '{':
			stack = append(stack, '}')
		case c == '[':
			stack = append(stack, ']')
		case c == '}' || c == ']':
			n := len(stack)
			if n == 0 {
				return -1, 0, i, false
			}
			if stack[n-1] != c {
				return i, stack[n-1], -1, false
			}
			stack = stack[:n-1]
			if len(stack) == 0 {
				return -1, 0, i + 1, false
			}
		}
	}
	return -1, 0, -1, len(stack) > 0 || inString
}

// recoverInnerCloser reads a reply whose object holds one closing bracket
// of the wrong kind inside its body: the bracket is followed (after
// whitespace) by a comma, so the answer goes on after it. The three single
// edits at that bracket are tried (insert the closer the open container
// needs before it, replace it with that closer, delete it); each result is
// read by the strict reading alone (one fence around it is still taken
// off), with no other recovery. Only when exactly one edit reads is the
// answer taken: an answer two edits could repair has no single reading.
// Only the first mismatched bracket is edited, once.
func recoverInnerCloser(text []byte) ([]byte, []string, bool) {
	s := strings.TrimSpace(string(text))
	start := strings.IndexByte(s, '{')
	if start < 0 {
		return nil, nil, false
	}
	rel, need, _, _ := mismatch(s[start:])
	if rel < 0 {
		return nil, nil, false
	}
	at := start + rel
	next := strings.TrimLeftFunc(s[at+1:], unicode.IsSpace)
	if next == "" || next[0] != ',' {
		return nil, nil, false
	}
	closer := string(need)
	var body []byte
	reads := 0
	for _, v := range []string{s[:at] + closer + s[at:], s[:at] + closer + s[at+1:], s[:at] + s[at+1:]} {
		if b := unfence([]byte(v)); validJSON(b) {
			reads++
			body = b
		}
	}
	if reads != 1 {
		return nil, nil, false
	}
	return body, []string{RecoveredInnerCloser}, true
}

// recoverRepeated reads a reply that holds the same answer more than once:
// a first answer (a bare object at the start of the reply, or the one fence
// that opens it), then text, code blocks and bare objects. Every code block
// (tagged json or untagged) and every line that opens an object must be a
// complete copy equal to the first answer as canonical JSON; the text left
// when they are removed must be droppable (droppableText). A bare first
// answer must end its line. Any copy that differs, another fence tag, an
// unterminated block or a damaged copy keeps the reply rejected.
func recoverRepeated(text []byte) ([]byte, []string, bool) {
	s := strings.TrimSpace(string(text))
	first, rest, ok := firstAnswer(s)
	if !ok {
		return nil, nil, false
	}
	var kept strings.Builder
	copies := 0
	for rest != "" {
		line, after, _ := strings.Cut(rest, "\n")
		trimmed := strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(trimmed, "```"):
			copy, remaining, ok := fencedCopy(rest)
			if !ok || !bytes.Equal(copy, first) {
				return nil, nil, false
			}
			copies++
			rest = remaining
		case strings.HasPrefix(trimmed, "{"):
			lead := len(line) - len(strings.TrimLeftFunc(line, unicode.IsSpace))
			copy, n, ok := bareObject(rest[lead:])
			if !ok || !bytes.Equal(copy, first) {
				return nil, nil, false
			}
			tail, nl, found := strings.Cut(rest[lead+n:], "\n")
			if strings.TrimSpace(tail) != "" {
				return nil, nil, false
			}
			copies++
			rest = ""
			if found {
				rest = nl
			}
		default:
			kept.WriteString(line)
			kept.WriteString("\n")
			rest = after
		}
	}
	if copies == 0 || !droppableText(kept.String()) {
		return nil, nil, false
	}
	return first, []string{RecoveredRepeatedAnswer}, true
}

// firstAnswer reads the answer that opens s: a bare object that ends its
// line, or the content of the fence block that opens s. It returns the
// answer as canonical JSON and the text after it (after the line break that
// ends it).
func firstAnswer(s string) (canonical []byte, rest string, ok bool) {
	if strings.HasPrefix(s, "{") {
		obj, n, ok := bareObject(s)
		if !ok {
			return nil, "", false
		}
		tail, after, found := strings.Cut(s[n:], "\n")
		if strings.TrimSpace(tail) != "" || !found {
			return nil, "", false
		}
		return obj, after, true
	}
	if strings.HasPrefix(s, "```") {
		return fencedCopy(s)
	}
	return nil, "", false
}

// bareObject decodes the one object at the start of s; n is its length.
func bareObject(s string) (canonical []byte, n int, ok bool) {
	dec := json.NewDecoder(strings.NewReader(s))
	var raw json.RawMessage
	if dec.Decode(&raw) != nil {
		return nil, 0, false
	}
	n = int(dec.InputOffset())
	c, err := domain.CanonicalJSON([]byte(s[:n]))
	if err != nil {
		return nil, 0, false
	}
	return c, n, true
}

// fencedCopy reads the code block that opens s (its first line is a fence
// line tagged json or untagged; the block ends at the next fence line,
// which must be bare): the content as canonical JSON and the text after
// the closing line.
func fencedCopy(s string) (canonical []byte, rest string, ok bool) {
	open, body, found := strings.Cut(strings.TrimLeftFunc(s, unicode.IsSpace), "\n")
	if tag := strings.TrimPrefix(strings.TrimSpace(open), "```"); !found || (tag != "" && !strings.EqualFold(tag, "json")) {
		return nil, "", false
	}
	var inner strings.Builder
	for body != "" {
		line, after, _ := strings.Cut(body, "\n")
		body = after
		if t := strings.TrimSpace(line); strings.HasPrefix(t, "```") {
			if t != "```" {
				return nil, "", false
			}
			c, err := domain.CanonicalJSON([]byte(inner.String()))
			if err != nil {
				return nil, "", false
			}
			return c, body, true
		}
		inner.WriteString(line)
		inner.WriteString("\n")
	}
	return nil, "", false
}

// unreadableCause names the shape of an answer text that neither the strict
// reading nor recoverAnswer reads; "" when it does read (the call failed
// for something else: the stream, the envelope, the result's shape).
func unreadableCause(text []byte) string {
	if validJSON(unfence(text)) {
		return ""
	}
	if body, _, ok := recoverAnswer(text); ok && validJSON(body) {
		return ""
	}
	s := strings.TrimSpace(string(text))
	start := strings.IndexByte(s, '{')
	if start < 0 {
		return UnreadableNoObject
	}
	head := s[:start]
	fenced := false
	if strings.HasPrefix(head, "```") {
		open, after, _ := strings.Cut(head, "\n")
		if tag := strings.TrimPrefix(strings.TrimSpace(open), "```"); tag == "" || strings.EqualFold(tag, "json") {
			head, fenced = after, true
		}
	}
	if strings.TrimSpace(head) != "" {
		return UnreadableTextBefore
	}
	at, _, end, open := mismatch(s[start:])
	switch {
	case at >= 0:
		return UnreadableSyntax
	case open:
		return UnreadableCut
	case end < 0:
		return UnreadableSyntax
	}
	if !validJSON([]byte(s[start : start+end])) {
		return UnreadableSyntax
	}
	after := strings.TrimSpace(s[start+end:])
	if fenced && strings.HasPrefix(after, "```") {
		after = strings.TrimSpace(strings.TrimLeft(after, "`"))
	}
	switch {
	case after == "":
		return ""
	case !droppableText(after):
		return UnreadableSecondAnswer
	}
	return UnreadableTextAfter
}

// dropNullMembers removes, at any depth, the object members of result
// whose value is null and returns the result as canonical JSON; a member of
// the top level named in keep stays. ok is false when nothing was removed.
func dropNullMembers(result []byte, keep []string) ([]byte, bool) {
	if !bytes.Contains(result, []byte("null")) {
		return nil, false
	}
	dec := json.NewDecoder(bytes.NewReader(result))
	dec.UseNumber()
	var v any
	if dec.Decode(&v) != nil {
		return nil, false
	}
	dropped := false
	if top, isObject := v.(map[string]any); isObject {
		for k, m := range top {
			switch {
			case m == nil && slices.Contains(keep, k):
			case m == nil:
				delete(top, k)
				dropped = true
			default:
				dropped = stripNulls(m) || dropped
			}
		}
	} else {
		dropped = stripNulls(v)
	}
	if !dropped {
		return nil, false
	}
	b, err := json.Marshal(v)
	if err != nil {
		return nil, false
	}
	c, err := domain.CanonicalJSON(b)
	if err != nil {
		return nil, false
	}
	return c, true
}

func stripNulls(v any) bool {
	dropped := false
	switch x := v.(type) {
	case map[string]any:
		for k, m := range x {
			if m == nil {
				delete(x, k)
				dropped = true
				continue
			}
			dropped = stripNulls(m) || dropped
		}
	case []any:
		for _, e := range x {
			dropped = stripNulls(e) || dropped
		}
	}
	return dropped
}

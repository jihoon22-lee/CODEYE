package opencode

import (
	"slices"
	"strings"
	"unicode"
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
// one answer with only text after it or a damaged final closing run.
//
// The reply must open with the answer: a bare object, or one fence line
// (three backticks, optional json tag) whose first closing fence line ends
// the block. Text before the answer, a second block, a second object in the
// text after it, another fence tag and an unterminated fence stay rejected.
// Whatever is recovered is still read by the same canonical JSON and the
// same checks as a reply that parsed as written.
func recoverAnswer(text []byte) (body []byte, codes []string, ok bool) {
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

// Package secretlines hides the lines of a text that hold a secret and leaves
// every other line where it is. It does so only where it knows the value; any
// doubt keeps the whole text back
// (docs/REVIEW.md#모델-입력의-비밀값-선별).
package secretlines

import (
	"regexp"
	"slices"
	"strings"

	"github.com/jihoon22-lee/CODEYE/internal/credshape"
)

// Report is a secret found in a text: the lines First to Last, counted from
// 1, hold it and what names it, the bytes [Start, End) are its value.
type Report struct{ First, Last, Start, End int }

// minValue is the shortest value looked for: a shorter one is also a part of
// ordinary words.
const minValue = 8

// Split are the lines of a text as every reader of the snapshot counts them.
func Split(text string) []string { return strings.Split(strings.TrimSuffix(text, "\n"), "\n") }

// Hide returns the lines of text a secret keeps from a model, by number, and
// whether the others may be shown. Hidden are the lines of a report and the
// ones with the shape of a credential; in a text with one of these every line
// that gives a password, a token or a key anything; and in every text the
// lines that hold one of the values, or one known finds (nil for none).
//
// The others may not be shown where a value is not known for sure: a report
// that does not fit the text, a value or a part of it too short to look for, a
// line it may go on in. Nor may they when more than half of the text is
// hidden: then the file is the secret.
func Hide(text string, reported []Report, known *strings.Replacer) (map[int]bool, bool) {
	lines, hidden := Split(text), map[int]bool{}
	var starts []int // of the lines, once a place in the text is asked for
	span := func(start, end int) (first, last int) {
		if starts == nil {
			starts = lineStarts(lines)
		}
		return lineAt(starts, start), lineAt(starts, end-1)
	}
	hide := func(first, last int) {
		for n := first; n <= min(last, len(lines)); n++ {
			hidden[n] = true
		}
	}
	var values []string
	take := func(value string) bool {
		v, sure := Values(value)
		values = append(values, v...)
		return sure
	}
	for _, r := range reported {
		if r.First < 1 || r.Last > len(lines) || r.Start < 0 || r.End > len(text) || r.Start >= r.End {
			return nil, false
		}
		if first, last := span(r.Start, r.End); first < r.First || last > r.Last || !take(text[r.Start:r.End]) {
			return nil, false
		}
		hide(r.First, r.Last)
	}
	for _, f := range credshape.Find([]byte(text)) {
		hide(span(f.Start, f.End))
		v := f.Value
		// The shape of a header's value takes what follows it too: a mark, the
		// words after it in a language without spaces between them.
		if m := header.FindStringSubmatch(v); m != nil {
			if v = m[1]; alnum.MatchString(m[2]) {
				return nil, false
			}
		}
		if !take(v) {
			return nil, false
		}
	}
	for i, l := range lines {
		if !hidden[i+1] && (hidden[i] || hidden[i+2]) && run(l) != "" {
			return nil, false
		}
	}
	if len(hidden) > 0 {
		for _, m := range name.FindAllStringIndex(text, -1) {
			rest, _, _ := strings.Cut(text[m[1]:], "\n")
			v, ends := given(rest)
			if !ends {
				return nil, false
			}
			hide(span(m[0], m[1]))
			parts, _ := Values(v)
			for _, v := range parts {
				// An ordinary word stays in the other lines.
				if !Word(v) {
					values = append(values, v)
				}
			}
		}
	}
	found, written, gone := Replacer(values), 0, 0
	for i, l := range lines {
		if found.Replace(l) != l || known != nil && known.Replace(l) != l {
			hidden[i+1] = true
		}
		if strings.TrimSpace(l) != "" {
			written++
			if hidden[i+1] {
				gone++
			}
		}
	}
	return hidden, 2*gone <= written
}

// lineStarts are the offsets in a text at which its lines (Split) begin.
func lineStarts(lines []string) []int {
	starts, at := make([]int, len(lines)), 0
	for i, l := range lines {
		starts[i], at = at, at+len(l)+1
	}
	return starts
}

// lineAt is the number of the line that has the byte at offset i, counted from
// 1. The end of a line belongs to it.
func lineAt(starts []int, i int) int {
	n, begins := slices.BinarySearch(starts, i)
	if begins {
		n++
	}
	return n
}

// Values are what a value is looked for by: the lines of a private key, or a
// value and its parts, a user's name and a password. It is not sure when one of
// them is too short to look for, or the value has lines that are not a key's.
func Values(value string) (values []string, sure bool) {
	const around = " \t\r\n\"'`.,;"
	value = strings.Trim(value, around)
	if lines := escapes.Replace(value); strings.Contains(lines, "\n") {
		sure = strings.HasPrefix(value, "-----BEGIN")
		for line := range strings.Lines(lines) {
			if r := run(line); r != "" {
				values = append(values, r)
			} else if len(strings.Trim(line, around)) >= minValue && !strings.Contains(line, "-----") {
				sure = false
			}
		}
		return values, sure && len(values) > 0
	}
	sure = true
	for _, v := range append(strings.FieldsFunc(value, func(r rune) bool { return r == ':' || r == '@' }), value) {
		if v = strings.Trim(v, around); len(v) >= minValue {
			values = append(values, v)
		} else {
			sure = false
		}
	}
	return values, sure
}

// Word reports a value that may be an ordinary word or a name.
func Word(value string) bool { return letters.MatchString(value) }

// Replacer puts credshape.Masked in place of each of values.
func Replacer(values []string) *strings.Replacer {
	var pairs []string
	// A value that contains another goes first.
	for _, v := range slices.SortedStableFunc(slices.Values(values), func(a, b string) int { return len(b) - len(a) }) {
		pairs = append(pairs, strings.TrimSpace(v), credshape.Masked)
	}
	return strings.NewReplacer(pairs...)
}

var (
	escapes  = strings.NewReplacer(`\r`, "\n", `\n`, "\n")
	header   = regexp.MustCompile(`(?s)^([\w+/=.~\-]+)([^\w+/=.~\-\s].*)$`)
	alnum    = regexp.MustCompile(`[A-Za-z0-9]`)
	unbroken = regexp.MustCompile("^[\\s\"'`#*/+]*([A-Za-z0-9+/_=.\\-]{8,})[\\s\"'`,;+\\\\)]*$")
	// name gives what follows it a name that says it is a secret.
	name    = regexp.MustCompile(`(?i)(?:pass(?:word|wd|phrase)|pwd|secret|token|api[_-]?key|credential)[\w\-]*[^\w\s:=]{0,3}\s*[:=]+>?`)
	letters = regexp.MustCompile(`^\pL+$`)
	// value is the first thing given to a name.
	value = regexp.MustCompile("^[\\s\\\\]*(?:\"([^\"]*)\"|'([^']*)'|`([^`]*)`|([^\\s\"'`][^\\s\"'`,;]*))")
	// below is what is given in the next lines: a block, a string of several
	// lines, nothing but a note, an expression that goes on.
	below = regexp.MustCompile(`^[\s\\]*(?:[|>#]|//|/\*|"""|''')|[\\+]\s*$`)
)

// run is what a line has when that is one unbroken run of characters and what
// joins it to the next line, "" when it has more or no letter or digit: a part
// of a value written on several lines.
func run(line string) string {
	m := unbroken.FindStringSubmatch(line)
	if m == nil || !alnum.MatchString(m[1]) {
		return ""
	}
	return m[1]
}

// given is the value of a name that rest, what its line has after it, begins
// with. It does not end when it is, or may go on, in the next lines.
func given(rest string) (v string, ends bool) {
	m, depth := value.FindStringSubmatch(rest), 0
	for _, r := range rest {
		switch r {
		case '(', '[', '{':
			depth++
		case ')', ']', '}':
			depth = max(depth-1, 0)
		}
	}
	if m == nil || depth > 0 || below.MatchString(rest) {
		return "", false
	}
	return strings.Trim(m[1]+m[2]+m[3]+m[4], `\`), true
}

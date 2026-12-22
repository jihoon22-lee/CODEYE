// Package secretlines hides the lines of a text that hold a secret and leaves
// every other line where it is. It does so only where it knows the value; any
// doubt keeps the whole text back
// (docs/REVIEW.md#모델-입력의-비밀값-선별).
package secretlines

import (
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/jihoon22-lee/CODEYE/internal/credshape"
)

// Report is a secret found in a text: the lines First to Last, counted from
// 1, hold it and what names it, the bytes [Start, End) are its value.
type Report struct{ First, Last, Start, End int }

// Split are the lines of a text as every reader of the snapshot counts them.
func Split(text string) []string { return strings.Split(strings.TrimSuffix(text, "\n"), "\n") }

// Hide returns the lines of text a secret keeps from a model, by number, and
// whether the others may be shown. Hidden are the lines of a report, the ones
// with the shape of a credential, and every line that holds the value of one
// of these, a piece of it, or a value known finds (nil for none).
//
// The others may not be shown where they could still hold a secret: a report
// that does not fit the text, a line a hidden value may go on in, in a text
// with a report any other password or token that is given something, and what
// still looks like a credential. Nor may they when more than half of the text
// is hidden: then the file is the secret.
func Hide(text string, reported []Report, known *strings.Replacer) (map[int]bool, bool) {
	shaped := credshape.Find([]byte(text))
	if len(reported) == 0 && len(shaped) == 0 && (known == nil || known.Replace(text) == text) {
		return nil, true
	}
	lines, hidden := Split(text), map[int]bool{}
	hide := func(first, last int) {
		for n := first; n <= last; n++ {
			hidden[n] = true
		}
	}
	var values []string
	for _, r := range reported {
		if r.First < 1 || r.Last > len(lines) || r.Start < 0 || r.End > len(text) || r.Start >= r.End {
			return nil, false
		}
		first, last := lineSpan(text, r.Start, r.End)
		v := pieces(text[r.Start:r.End])
		if first < r.First || last > r.Last || len(v) == 0 {
			return nil, false
		}
		hide(r.First, r.Last)
		values = append(values, v...)
	}
	for _, f := range shaped {
		hide(lineSpan(text, f.Start, f.End))
		v := escapes.Replace(f.Value)
		values = append(values, v)
		// The shape of a header's value takes what follows it too: a quote,
		// the words after it in a language without spaces between them.
		if bare := token.FindString(v); bare != "" && bare != v && !strings.Contains(v, "\n") {
			if len(bare) < minBare {
				return nil, false
			}
			values = append(values, bare)
		}
	}
	for i, l := range lines {
		if !hidden[i+1] && (hidden[i] || hidden[i+2]) && goesOn(l) {
			return nil, false
		}
	}
	found := Replacer(values)
	written, rest := 0, make([]string, len(lines))
	for i, l := range lines {
		if strings.TrimSpace(l) != "" {
			written++
		}
		without := found.Replace(l)
		if len(reported) > 0 && len(given(without)) > 0 {
			return nil, false
		}
		if without != l || known != nil && known.Replace(l) != l {
			hidden[i+1] = true
		}
		if rest[i] = l; hidden[i+1] {
			rest[i] = credshape.Masked
		}
	}
	if 2*len(hidden) > written || credshape.Credential([]byte(strings.Join(rest, "\n"))) {
		return nil, false
	}
	return hidden, true
}

// lineSpan are the first and the last line of the bytes [start, end) of text.
func lineSpan(text string, start, end int) (first, last int) {
	first = 1 + strings.Count(text[:start], "\n")
	return first, first + strings.Count(strings.TrimSuffix(text[start:end], "\n"), "\n")
}

// pieces are what a line of the value's own file may hold of it: a line of a
// value with several (a private key), or the value and what stands in it
// between spaces, quotes and the like, a user's name and a password.
func pieces(value string) []string {
	value = strings.TrimSpace(escapes.Replace(value))
	if value == "" {
		return nil
	}
	if strings.Contains(value, "\n") {
		return []string{value}
	}
	return append(strings.FieldsFunc(value, func(r rune) bool { return strings.ContainsRune(" \t\"'`\\:;,@&?|<>(){}[]", r) }), value)
}

// Replacer puts credshape.Masked in place of each of values, of one with
// several lines in place of each line.
func Replacer(values []string) *strings.Replacer {
	var known []string
	for _, v := range values {
		for line := range strings.Lines(v) {
			if line = strings.TrimSpace(line); line != "" && !slices.Contains(known, line) {
				known = append(known, line)
			}
		}
	}
	// A value that contains another goes first.
	slices.SortStableFunc(known, func(a, b string) int { return len(b) - len(a) })
	pairs := make([]string, 0, 2*len(known))
	for _, v := range known {
		pairs = append(pairs, v, credshape.Masked)
	}
	return strings.NewReplacer(pairs...)
}

const (
	// minBare is the shortest value a credential's shape is trusted for.
	minBare = 8
	// minElsewhere is the shortest value looked for in other files, and
	// minCommon the shortest of letters alone and the shortest line of a value
	// with several: a shorter one is a part of what every file says.
	minElsewhere, minCommon = 4, 8
)

// Elsewhere are the texts a value found in one file is looked for by in the
// others: its lines, and the password alone of "user:password" and of a URL.
func Elsewhere(value string) []string {
	var out []string
	add := func(v string, common bool) {
		if v = strings.TrimSpace(v); len(v) >= minCommon || len(v) >= minElsewhere && !common && !letters(v) {
			out = append(out, v)
		}
	}
	value = strings.TrimSpace(escapes.Replace(value))
	for line := range strings.Lines(value) {
		add(line, strings.Contains(value, "\n"))
	}
	if m := password.FindStringSubmatch(value); m != nil {
		add(m[1], false)
	}
	return out
}

// Beside are what the lines of a report, with credshape.Masked in place of the
// value found, give another password or token, for the same. A word alone, and
// a name or a call a program gets its value from, stand in any file.
func Beside(lines []string) []string {
	var out []string
	for _, l := range lines {
		for _, v := range given(l) {
			bare := strings.Trim(v, "\\\"'`")
			code := bare == v && (strings.ContainsAny(v, "([{") || !strings.ContainsFunc(v, unicode.IsDigit))
			if len(bare) >= minElsewhere && !letters(bare) && !code {
				out = append(out, bare)
			}
		}
	}
	return out
}

func letters(v string) bool {
	return !strings.ContainsFunc(v, func(r rune) bool { return !unicode.IsLetter(r) })
}

var (
	escapes  = strings.NewReplacer(`\r`, "", `\n`, "\n")
	token    = regexp.MustCompile(`^[A-Za-z0-9+/=_.~\-]+`)
	password = regexp.MustCompile(`^(?:[^\s:/@]*|[a-zA-Z][\w+.\-]*://[^\s/:@]*):([^\s/@]+)(?:@|$)`)
	run      = regexp.MustCompile("^[\\s\"'`#*/+]*([A-Za-z0-9+/_=.\\-]{8,})[\\s\"'`,;+\\\\)]*$")
	// name gives what follows it a name that says it is a secret.
	name = regexp.MustCompile(`(?i)(?:pass(?:word|wd|phrase)|pwd|secret|token|api[_-]?key|credential)[\w\-]*\\?["'` + "`" + `]?\s*(?:=>|:=|={1,3}|:)\s*`)
	// none is what follows a name that gives no secret: the end of a list, an
	// empty text, one that is masked.
	none  = regexp.MustCompile(`^(?:[,;)}\]]|(?:""|'')\s*(?:$|[,;)}\]{])|\\?["'` + "`" + `]?\[REDACTED\])`)
	value = regexp.MustCompile("^\\\\?(?:\"[^\"]*|'[^']*|`[^`]*|[^\\s\"'`,;]*)")
)

// goesOn reports a line a value that began in the line before may go on in, or
// begin in: one unbroken run of characters and what joins it to the next.
func goesOn(line string) bool {
	m := run.FindStringSubmatch(line)
	return m != nil && strings.ContainsFunc(m[1], func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) })
}

// given are what line gives a password or a token, with the quote it begins
// with, "" where it stands in the next line. A program that gets the value elsewhere gives it something too:
// nothing here tells a call from a password with a bracket in it.
func given(line string) []string {
	var out []string
	for _, m := range name.FindAllStringIndex(line, -1) {
		if rest := line[m[1]:]; !none.MatchString(rest) {
			out = append(out, value.FindString(rest))
		}
	}
	return out
}

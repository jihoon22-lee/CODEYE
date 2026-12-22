// Package secretlines takes the secrets out of a text and leaves its lines
// where they are: the lines that hold a secret are hidden whole, and its
// value is replaced wherever else it stands. It does so only where it knows
// the value; any doubt keeps the whole text back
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

// minValue is the shortest value replaced: a shorter one is also a part of
// ordinary words.
const minValue = 8

// Split are the lines of a text as every reader of the snapshot counts them.
func Split(text string) []string { return strings.Split(strings.TrimSuffix(text, "\n"), "\n") }

// Hide returns what is shown in place of the lines of text that hold a
// secret, by line number, and whether the rest may be shown at all. A line
// of a report and a line with the shape of a credential are credshape.Masked
// as a whole. In every other line the values of those, and the ones known
// knows (nil for none), are replaced where they stand.
//
// The rest may not be shown where it could still hold one: a report that
// does not fit the text, a value too short to look for, a line beside a
// hidden one that a value could go on in, in a text with a report another
// line that gives a password or a token a value, and what still looks like a
// credential. Nor may it when more than half of the text is hidden: then the
// file is the secret.
func Hide(text string, reported []Report, known *strings.Replacer) (map[int]string, bool) {
	shaped := credshape.Find([]byte(text))
	if len(reported) == 0 && len(shaped) == 0 && (known == nil || known.Replace(text) == text) {
		return nil, true
	}
	lines := Split(text)
	hidden := map[int]bool{}
	var values, short []string
	hide := func(first, last int) {
		for n := first; n <= last; n++ {
			hidden[n] = true
		}
	}
	for _, r := range reported {
		if r.First < 1 || r.Last > len(lines) || r.Start < 0 || r.End > len(text) || r.Start >= r.End {
			return nil, false
		}
		first, last := lineSpan(text, r.Start, r.End)
		if first < r.First || last > r.Last {
			return nil, false
		}
		whole, rest := parts(text[r.Start:r.End])
		if len(whole) == 0 {
			return nil, false
		}
		hide(r.First, r.Last)
		values, short = append(values, whole...), append(short, rest...)
	}
	for _, f := range shaped {
		hide(lineSpan(text, f.Start, f.End))
		v := escapes.Replace(f.Value)
		values = append(values, v)
		// The shape of a header's value takes what follows it too: a quote,
		// the words after it in a language without spaces between them.
		if bare := token.FindString(v); bare != "" && bare != v && !strings.Contains(v, "\n") {
			if len(bare) < minValue {
				return nil, false
			}
			values = append(values, bare)
		}
	}
	found := Replacer(values)
	written, shown := 0, map[int]string{}
	for i, l := range lines {
		if strings.TrimSpace(l) != "" {
			written++
		}
		s := credshape.Masked
		if !hidden[i+1] {
			s = found.Replace(l)
			if known != nil {
				s = known.Replace(s)
			}
			if (hidden[i] || hidden[i+2]) && goesOn(l) || slices.ContainsFunc(short, func(v string) bool { return strings.Contains(s, v) }) {
				return nil, false
			}
		}
		if len(reported) > 0 && named(found.Replace(l)) {
			return nil, false
		}
		if s != l {
			shown[i+1], lines[i] = s, s
		}
	}
	if 2*len(hidden) > written || credshape.Credential([]byte(strings.Join(lines, "\n"))) {
		return nil, false
	}
	return shown, true
}

// lineSpan are the first and the last line of the bytes [start, end) of text.
func lineSpan(text string, start, end int) (first, last int) {
	first = 1 + strings.Count(text[:start], "\n")
	return first, first + strings.Count(strings.TrimSuffix(text[start:end], "\n"), "\n")
}

// Parts are what is replaced of a value wherever it stands.
func Parts(value string) []string {
	whole, _ := parts(value)
	return whole
}

// parts are what is looked for of a value: the lines of one with several (a
// private key, whose last line may be too short to say anything), or the value
// and its parts, a user's name and a password. The parts that are too short to
// be replaced are apart. A value too short itself gives nothing.
func parts(value string) (whole, short []string) {
	value = strings.TrimSpace(escapes.Replace(value))
	if lines := strings.Split(value, "\n"); len(lines) > 1 {
		return slices.DeleteFunc(lines, func(l string) bool { return len(strings.TrimSpace(l)) < minValue }), nil
	}
	if len(value) < minValue {
		return nil, nil
	}
	whole = []string{value}
	for _, p := range strings.FieldsFunc(value, func(r rune) bool { return strings.ContainsRune(" \t\"'`\\:;,@&?|<>(){}[]", r) }) {
		if len(p) >= minValue {
			whole = append(whole, p)
		} else {
			short = append(short, p)
		}
	}
	return whole, short
}

// Replacer puts credshape.Masked in place of each of values, of one with
// several lines in place of each line.
func Replacer(values []string) *strings.Replacer {
	var known []string
	for _, v := range values {
		for line := range strings.Lines(v) {
			if line = strings.TrimSpace(line); len(line) >= minValue && !slices.Contains(known, line) {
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

var (
	escapes = strings.NewReplacer(`\r`, "", `\n`, "\n")
	token   = regexp.MustCompile(`^[A-Za-z0-9+/=_.~\-]+`)
	run     = regexp.MustCompile("^[\\s\"'`#*/+]*([A-Za-z0-9+/_=.\\-]{8,})[\\s\"'`,;+\\\\)]*$")
	// name gives a value a name that says it is a secret.
	name = regexp.MustCompile(`(?i)(?:pass(?:word|wd|phrase)|pwd|secret|token|api[_-]?key|credential)[\w\-]*["'` + "`" + `]?\s*(?:=>|:=|[=:])\s*`)
	// code is what stands there in a program that gets the value elsewhere, and
	// what holds none: a call or a member, a word of the language, a mask, the
	// start of a block.
	code = regexp.MustCompile(`^(?:[A-Za-z_$][\w$]*[.(]|(?i:nil|null|none|true|false|undefined)\b|["'` + "`" + `]?\[REDACTED\]|""|''|[,;)}\]]|[{(\[]?\s*$)`)
)

// goesOn reports a line a value that began in the line before may go on in, or
// begin in: one unbroken run of characters and what joins it to the next.
func goesOn(line string) bool {
	m := run.FindStringSubmatch(line)
	return m != nil && strings.ContainsFunc(m[1], func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) })
}

// named reports a line that gives a password or a token a value that is not
// masked, or may.
func named(line string) bool {
	return slices.ContainsFunc(name.FindAllStringIndex(line, -1), func(m []int) bool { return !code.MatchString(line[m[1]:]) })
}

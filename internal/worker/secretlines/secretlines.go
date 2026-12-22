// Package secretlines takes the secrets out of a text and leaves its lines
// where they are: the lines a report or a credential's shape points at are
// hidden whole, and what stood there is replaced wherever else it occurs
// (docs/REVIEW.md#모델-입력의-비밀값-선별).
package secretlines

import (
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/jihoon22-lee/CODEYE/internal/credshape"
)

// Range are the lines of a text a report points at, counted from 1.
type Range struct{ Start, End int }

const (
	// minValue is the shortest text taken for a secret: a shorter one would
	// also hide ordinary words.
	minValue = 8
	// maxRange is the longest report whose lines are hidden one by one. A
	// private key of 16,384 bits has about 200.
	maxRange = 400
	// minRest is the shortest run of characters taken for the rest of a
	// value that goes on in the next line.
	minRest = 16
)

// Split are the lines of a text as every reader of the snapshot counts them.
func Split(text string) []string { return strings.Split(strings.TrimSuffix(text, "\n"), "\n") }

// Hide returns what is shown in place of the lines of text that hold a
// secret, by line number, and whether the rest may be shown at all. A line
// of reported, a line with the shape of a credential, a line such a value
// goes on in and, in a text with a report, a line that names a password or a
// token and has a value are credshape.Masked as a whole. In every other line the values
// found on those lines, and the ones known knows (nil for none), are
// replaced where they stand.
//
// The rest may not be shown when a report does not fit the text (its lines
// are not there, or hold nothing that can be a secret), when what remains
// still looks like a credential, and when more than half of the text is
// hidden: then the file is the secret.
func Hide(text string, reported []Range, known *strings.Replacer) (map[int]string, bool) {
	shaped := credshape.Find([]byte(text))
	if len(reported) == 0 && len(shaped) == 0 && (known == nil || known.Replace(text) == text) {
		return nil, true
	}
	lines := Split(text)
	hidden := map[int]bool{}
	var values []string
	for _, r := range reported {
		if r.Start < 1 || r.End < r.Start || r.End > len(lines) || r.End-r.Start >= maxRange || strings.TrimSpace(lines[r.Start-1]) == "" {
			return nil, false
		}
		before := len(values)
		for n := r.Start; n <= r.End; n++ {
			hidden[n] = true
			values = append(values, Values(lines[n-1], r.End > r.Start)...)
		}
		if len(values) == before {
			return nil, false
		}
	}
	for n, l := range lines {
		// Where one secret was reported there may be one the analysis does not
		// take for one: a password beside a key.
		if m := named.FindStringSubmatch(l); len(reported) > 0 && m != nil && !word.MatchString(m[1]) {
			hidden[n+1] = true
			values = append(values, m[1])
		}
	}
	for _, f := range shaped {
		from := 1 + strings.Count(text[:f.Start], "\n")
		for n := from; n <= min(from+strings.Count(text[f.Start:f.End], "\n"), len(lines)); n++ {
			hidden[n] = true
		}
		values = append(values, f.Value)
	}
	for n := range lines {
		for _, step := range []int{-1, 1} {
			for i := n + 1 + step; hidden[n+1] && i >= 1 && i <= len(lines) && !hidden[i]; i += step {
				rest := continued(lines[i-1])
				if rest == "" {
					break
				}
				hidden[i] = true
				values = append(values, rest)
			}
		}
	}
	written := 0
	for _, l := range lines {
		if strings.TrimSpace(l) != "" {
			written++
		}
	}
	if 2*len(hidden) > written {
		return nil, false
	}
	for _, v := range slices.Clone(values) {
		values = append(values, parts(v)...)
	}
	found := Replacer(values)
	shown := map[int]string{}
	for i, l := range lines {
		s := credshape.Masked
		if !hidden[i+1] {
			s = found.Replace(l)
			if known != nil {
				s = known.Replace(s)
			}
		}
		if s != l {
			shown[i+1], lines[i] = s, s
		}
	}
	if credshape.Credential([]byte(strings.Join(lines, "\n"))) {
		return nil, false
	}
	return shown, true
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
	quoted = regexp.MustCompile("\"((?:[^\"\\\\]|\\\\.)*)\"|'((?:[^'\\\\]|\\\\.)*)'|`([^`]*)`")
	// assigned is the unquoted value of NAME=value, name: value and the like.
	assigned = regexp.MustCompile(`(?:^|[\s,;{(])[\w.\-]+\s*(?:=>|:=|[=:])\s*([^\s"'` + "`" + `,;()]+)`)
	// named is a value whose name says that it is a secret.
	named    = regexp.MustCompile(`(?i)(?:pass(?:word|wd|phrase)|secret|token|api[_-]?key|credential)[\w\-]*["']?\s*(?:=>|:=|[=:])\s*["'` + "`" + `]?([^\s"'` + "`" + `,;()]{8,})`)
	userinfo = regexp.MustCompile(`://[^\s/:@]*:([^\s/@]+)@`)
	bearer   = regexp.MustCompile(`(?i)\b(?:bearer|basic|token)\s+([^\s"']+)`)
	// word is a plain word or a name: DATABASE_PASSWORD, content-type,
	// strings.Repeat.
	word = regexp.MustCompile(`^(?:[A-Z][A-Z_\-. ]*|[a-z][a-z_\-. /:]*|(?:[._\-]?[A-Z]?[a-z]{2,})+)$`)
	// run is a line that holds one unbroken run of the characters of an
	// encoded value and what joins it to the line before.
	run     = regexp.MustCompile("^[\\s\"'`#*]*([A-Za-z0-9+/_=.\\-]+)[\\s\"'`,;+\\\\)]*$")
	encoded = regexp.MustCompile(`[A-Za-z0-9+/_=.~\-]+`)
)

// continued is the part of a value the line holds when it can be the rest of
// one that began in the line before, or its beginning: nothing but one run
// of characters with a digit among them.
func continued(line string) string {
	if m := run.FindStringSubmatch(line); m != nil && len(m[1]) >= minRest && strings.ContainsAny(m[1], "0123456789") {
		return m[1]
	}
	return ""
}

// parts are the runs of characters in v that can be a secret by themselves,
// without what stands around them: a header's name, the punctuation after it.
func parts(v string) []string {
	return slices.DeleteFunc(encoded.FindAllString(v, -1), func(s string) bool {
		return len(s) < minValue || !strings.ContainsAny(s, "0123456789") || !strings.ContainsFunc(s, unicode.IsLetter)
	})
}

// Values are the possible secrets of a line a report points at: a report
// names lines, not columns, so they are what can be one there: quoted
// strings, the right side of an assignment, a URL's password. Text that is a
// plain word or a name is taken only from a line that has nothing else. The
// lines of a value of several lines (a private key) are values themselves.
func Values(line string, several bool) []string {
	var found []string
	add := func(v string) {
		if v = strings.TrimSpace(v); len(v) >= minValue && !slices.Contains(found, v) {
			found = append(found, v)
		}
	}
	rest := quoted.ReplaceAllString(line, `""`)
	for _, m := range quoted.FindAllStringSubmatch(line, -1) {
		add(m[1] + m[2] + m[3])
	}
	for _, m := range assigned.FindAllStringSubmatch(rest, -1) {
		add(m[1])
	}
	for _, re := range []*regexp.Regexp{userinfo, bearer} {
		for _, m := range re.FindAllStringSubmatch(line, -1) {
			add(m[1])
		}
	}
	if several || len(found) == 0 {
		add(line)
	}
	if strong := slices.DeleteFunc(slices.Clone(found), word.MatchString); len(strong) > 0 {
		return strong
	}
	return found
}

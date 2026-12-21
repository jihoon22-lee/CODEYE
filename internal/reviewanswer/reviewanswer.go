// Package reviewanswer reads the plain-text answers of the review-path
// calls (docs/REVIEW.md#검토-경로-답-읽기): the questions of a recheck
// question call, the conclusion line and the cited code locations of a
// recheck answer, and the numbered items of a direct review session's final
// text. It is pure: no model, no worker, no file system. The rules are the
// ones the review-path texts were measured with; where Go's regexp could not
// express a rule as written, the code below says how it gets the same
// result.
package reviewanswer

import (
	"math"
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

// The measured patterns used Python's str regular expressions, whose \s and
// \d are Unicode classes. Go's \s and \d are ASCII, so the patterns below use
// these classes instead: space is every character Python's str.isspace
// accepts, digit is every decimal digit (Unicode Nd).
const (
	space = `\t\n\v\f\r\x{1c}-\x{1f}\x{85}\p{Z}`
	digit = `\p{Nd}`
)

// isSpace is Python's str.isspace for one character.
func isSpace(r rune) bool {
	switch {
	case r == '\t' || r == '\n' || r == '\v' || r == '\f' || r == '\r' || r == 0x85:
		return true
	case r >= 0x1c && r <= 0x1f:
		return true
	}
	return unicode.In(r, unicode.Z)
}

// strip is Python's str.strip().
func strip(s string) string { return strings.TrimFunc(s, isSpace) }

// number is Python's int() of a run of decimal digits of any script. A
// value an int cannot hold is -1, which no line or question number takes:
// Python's int() has no bound, and a wrapped value could look like a valid
// number.
func number(s string) int {
	n := 0
	for _, r := range s {
		d := digitValue(r)
		if n > (math.MaxInt-d)/10 {
			return -1
		}
		n = n*10 + d
	}
	return n
}

// digitValue is the value of one decimal digit (Unicode Nd). Decimal digits
// come in runs of ten from zero to nine, so the value is the distance from
// the start of the character's run modulo ten.
func digitValue(r rune) int {
	if r >= '0' && r <= '9' {
		return int(r - '0')
	}
	start := r
	for unicode.IsDigit(start - 1) {
		start--
	}
	return int(r-start) % 10
}

// runes returns s cut to its first n characters (Python's s[:n]).
func runes(s string, n int) string {
	i := 0
	for at := range s {
		if i == n {
			return s[:at]
		}
		i++
	}
	return s
}

// --- questions -----------------------------------------------------------

var (
	questionLine  = regexp.MustCompile(`(?m)^[` + space + `>#*\-_` + "`" + `]*질문[` + space + `]*(` + digit + `+)[` + space + `*_` + "`" + `]*[:：]`)
	startFileLine = regexp.MustCompile(`^[` + space + `>#*\-_` + "`" + `]*시작[` + space + `]*파일[` + space + `*_` + "`" + `]*[:：]`)
)

// Question is one "질문 N:" line of a question call's answer and the
// "시작 파일:" line that follows it, if any, before the next question.
type Question struct {
	Number    int
	Text      string
	StartFile string
}

// QuestionCount is the number of question lines in text: the lines that
// start, after optional spaces and markdown decoration (> # * - _ `), with
// "질문", a number and a colon (":" or "："). Zero means the answer has no
// question line, which is what the format follow-up is sent for.
func QuestionCount(text string) int {
	return len(questionLine.FindAllStringIndex(text, -1))
}

// Questions returns the question lines of text in order (as many as
// QuestionCount) with the start file each names: the first "시작 파일:" line
// after the question and before the next one. Text and StartFile are the
// rest of their line after the colon without surrounding spaces and bold or
// code markers. The answers call is sent the whole answer verbatim, so these
// are for the record only.
func Questions(text string) []Question {
	ms := questionLine.FindAllStringSubmatchIndex(text, -1)
	out := make([]Question, len(ms))
	for i, m := range ms {
		rest := text[m[1]:]
		if i+1 < len(ms) {
			rest = text[m[1]:ms[i+1][0]]
		}
		line, after, _ := strings.Cut(rest, "\n")
		out[i] = Question{Number: number(text[m[2]:m[3]]), Text: clean(line)}
		for _, l := range strings.Split(after, "\n") {
			if f := startFileLine.FindStringIndex(l); f != nil {
				out[i].StartFile = strings.Trim(clean(l[f[1]:]), "`")
				break
			}
		}
	}
	return out
}

func clean(s string) string {
	return strip(strings.Trim(strip(s), "*_"))
}

// --- conclusion ----------------------------------------------------------

// Outcomes of a recheck answer's conclusion line.
const (
	Refuted      = "refuted"
	Stands       = "stands"
	Undetermined = "undetermined"
)

var conclusionLine = regexp.MustCompile(`(?im)^[` + space + `>#*\-_` + "`" + `]*결론[` + space + `*_` + "`" + `]*[:：][` + space + `*_` + "`" + `]*(refuted|stands|undetermined)[` + space + `*_` + "`" + `.]*$`)

// Outcome returns the conclusion of a recheck answer: the word of the last
// line that reads "결론: refuted|stands|undetermined" (any letter case), with
// optional spaces and markdown decoration around the label, the colon and the
// word and a trailing full stop. ok is false when no line matches; the parse
// follow-up is sent for that. The word is returned in lower case.
func Outcome(text string) (outcome string, ok bool) {
	ms := conclusionLine.FindAllStringSubmatch(text, -1)
	if len(ms) == 0 {
		return "", false
	}
	return strings.ToLower(ms[len(ms)-1][1]), true
}

// --- citations -----------------------------------------------------------

// pathChar are the characters of a cited path.
const pathChar = `A-Za-z0-9_.\-`

// citation is the measured citation grammar: a path with an extension, a
// colon, an optional "L" and a line, optionally a separator (- – — ~) and an
// end line. The measured pattern also required that the character before the
// path is not a path character or "/" (a lookbehind); Go's regexp has no
// lookbehind, so Citations tries the pattern only where that holds.
var citation = regexp.MustCompile(`^((?:/[` + pathChar + `]+)+/?|[` + pathChar + `]+(?:/[` + pathChar + `]+)*)\.([A-Za-z0-9]+)[` + space + `]*:[` + space + `]*L?(` + digit + `+)(?:[` + space + `]*[-–—~][` + space + `]*L?(` + digit + `+))?`)

func isPathByte(c byte) bool {
	return c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '_' || c == '.' || c == '/' || c == '-'
}

// Citation is one cited code location as written: Raw is the matched text,
// Path the path with one leading "./" removed, Start the first line, and for
// a range HasEnd and End its last line.
type Citation struct {
	Raw        string
	Path       string
	Start, End int
	HasEnd     bool
}

// Citations returns the citations of text in order, each (path, start, end)
// once.
func Citations(text string) []Citation {
	var out []Citation
	seen := map[[3]string]bool{}
	for at := 0; at < len(text); {
		if !isPathByte(text[at]) || at > 0 && isPathByte(text[at-1]) {
			at++
			continue
		}
		m := citation.FindStringSubmatchIndex(text[at:])
		if m == nil {
			at++
			continue
		}
		raw := text[at : at+m[1]]
		path := text[at+m[2]:at+m[3]] + "." + text[at+m[4]:at+m[5]]
		path = strings.TrimPrefix(path, "./")
		c := Citation{Raw: raw, Path: path, Start: number(text[at+m[6] : at+m[7]])}
		key := [3]string{c.Path, strconv.Itoa(c.Start), ""}
		if m[8] >= 0 {
			c.End, c.HasEnd = number(text[at+m[8]:at+m[9]]), true
			key[2] = strconv.Itoa(c.End)
		}
		at += m[1]
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, c)
	}
	return out
}

// Suffix outcomes of ResolveSuffix.
const (
	SuffixNone      = "none"
	SuffixOne       = "one"
	SuffixAmbiguous = "ambiguous"
)

// ResolveSuffix matches a cited path that is not a file as written against
// candidates (the snapshot paths, or the paths served to the session): with
// its leading "/" removed, the path matches a candidate that equals it or
// ends with "/" and it. It returns the one matching candidate and SuffixOne,
// or SuffixNone or SuffixAmbiguous with the number of matches.
func ResolveSuffix(path string, candidates []string) (match, result string, matches int) {
	q := strings.TrimLeft(path, "/")
	if q == "" {
		return "", SuffixNone, 0
	}
	for _, c := range candidates {
		if c != "" && (c == q || strings.HasSuffix(c, "/"+q)) {
			if matches == 0 {
				match = c
			}
			matches++
		}
	}
	switch matches {
	case 0:
		return "", SuffixNone, 0
	case 1:
		return match, SuffixOne, 1
	}
	return "", SuffixAmbiguous, matches
}

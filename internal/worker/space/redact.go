package space

import (
	"bytes"
	"regexp"
	"slices"
	"strings"

	"github.com/jihoon22-lee/CODEYE/internal/credshape"
)

const (
	// minSecret is the shortest value a redactor replaces: a shorter one
	// would also hide ordinary words of an output.
	minSecret = 8
	// maxEdgeLine is the longest piece of a line a cut drops whole. Of a
	// longer one only the text that touches the cut goes.
	maxEdgeLine = 4 << 10
)

// redactor hides the values the secrets analysis found and every
// credential-like value in what the space hands out: the model's outputs,
// the records and the kept output files. The files of the working copy keep
// theirs, so a test that needs one still passes.
type redactor struct{ values []string }

func newRedactor(values []string) *redactor {
	r := &redactor{}
	add := func(v string) {
		if v = strings.TrimSpace(v); len(v) >= minSecret && !slices.Contains(r.values, v) {
			r.values = append(r.values, v)
		}
	}
	for _, v := range values {
		add(v)
		// An output is read line by line: a value of several lines has to be
		// known by each of them.
		if strings.Contains(v, "\n") {
			for line := range strings.Lines(v) {
				add(line)
			}
		}
	}
	// A value that contains another goes first.
	slices.SortFunc(r.values, func(a, b string) int { return len(b) - len(a) })
	return r
}

func (r *redactor) bytes(b []byte) []byte {
	for _, v := range r.values {
		if bytes.Contains(b, []byte(v)) {
			b = bytes.ReplaceAll(b, []byte(v), []byte(credshape.Masked))
		}
	}
	return credshape.Mask(b)
}

func (r *redactor) text(s string) string { return string(r.bytes([]byte(s))) }

var (
	keyBegin = regexp.MustCompile(`(?i)-----BEGIN [A-Z ]*PRIVATE KEY-----`)
	keyEnd   = regexp.MustCompile(`(?i)-----END [A-Z ]*PRIVATE KEY-----`)
)

// piece masks b, a part of a longer output. inKey says that a private key
// began before b; the second result says whether one is open at b's end. An
// END line without its BEGIN closes a key that began in text not shown.
func (r *redactor) piece(b []byte, inKey bool) ([]byte, bool) {
	begins, ends := keyBegin.FindAllIndex(b, -1), keyEnd.FindAllIndex(b, -1)
	switch {
	case len(ends) > 0 && (len(begins) == 0 || ends[0][0] < begins[0][0]):
		b = append([]byte(credshape.Masked), b[ends[0][1]:]...)
	case inKey && len(ends) == 0 && len(begins) == 0:
		return nil, true
	}
	open := len(begins) > 0 && (len(ends) == 0 || ends[len(ends)-1][0] < begins[len(begins)-1][0])
	return r.bytes(b), open
}

// cutEnd drops from b, whose end is a cut, what may be the first part of a
// value: the line the cut goes through, or of a long line the text that
// touches the cut.
func (r *redactor) cutEnd(b []byte) []byte {
	if i := bytes.LastIndexByte(b, '\n'); i >= 0 && len(b)-i-1 <= maxEdgeLine {
		return b[:i+1]
	}
	return r.dropRun(b)
}

// dropRun drops the run of value characters b ends in, and a known value
// the end of b, or what is left of it, stops in.
func (r *redactor) dropRun(b []byte) []byte {
	known := len(b) - r.begun(b)
	b = b[:min(known, len(b)-endRun(b))]
	return b[:len(b)-r.begun(b)]
}

// cutStart is cutEnd for a cut at b's start. The name of a value may lie
// before the cut, so the words after it go as well.
func (r *redactor) cutStart(b []byte) []byte {
	if i := bytes.IndexByte(b, '\n'); i >= 0 && i <= maxEdgeLine {
		return b[i+1:]
	}
	known := r.ended(b)
	line, _, _ := bytes.Cut(b, []byte("\n"))
	n := len(escapeRest.Find(line))
	for range 3 {
		n += len(line[n:]) - len(bytes.TrimLeftFunc(line[n:], func(c rune) bool { return !inRun(c) }))
		n += len(line[n:]) - len(bytes.TrimLeftFunc(line[n:], inRun))
	}
	b = b[max(n, known):]
	return b[r.ended(b):]
}

// ended is the length of the longest start of b that ends a known value
// without being all of it.
func (r *redactor) ended(b []byte) int {
	most := 0
	for _, v := range r.values {
		for k := min(len(v)-1, len(b)); k > most; k-- {
			if bytes.HasPrefix(b, []byte(v[len(v)-k:])) {
				most = k
			}
		}
	}
	return most
}

// begun is the length of the longest end of b that starts a known value
// without completing it.
func (r *redactor) begun(b []byte) int {
	most := 0
	for _, v := range r.values {
		for k := min(len(v)-1, len(b)); k > most; k-- {
			if bytes.HasSuffix(b, []byte(v[:k])) {
				most = k
			}
		}
	}
	return most
}

// endRun is the length of the unbroken run of value characters b ends in.
func endRun(b []byte) int { return len(b) - len(bytes.TrimRightFunc(b, inRun)) }

// inRun reports a character a credential may hold. Blanks, quotes and the
// punctuation of a JSON text end a run.
func inRun(c rune) bool { return c > ' ' && !strings.ContainsRune("\"'`,;:{}()[]<>|", c) }

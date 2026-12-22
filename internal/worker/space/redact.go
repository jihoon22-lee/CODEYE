package space

import (
	"bytes"
	"slices"
	"strings"

	"github.com/jihoon22-lee/CODEYE/internal/credshape"
)

// minSecret is the shortest value a redactor replaces: a shorter one would
// also hide ordinary words of an output.
const minSecret = 8

// redactor hides the values the secrets analysis found and every
// credential-like value in what the space hands out: the model's outputs,
// the records and the kept output files. The files of the working copy keep
// theirs, so a test that needs one still passes.
type redactor struct{ values []string }

func newRedactor(values []string) *redactor {
	r := &redactor{}
	for _, v := range values {
		v = strings.TrimSpace(v)
		if len(v) >= minSecret && !slices.Contains(r.values, v) {
			r.values = append(r.values, v)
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

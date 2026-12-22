package stages

import (
	"slices"
	"strings"

	"github.com/jihoon22-lee/CODEYE/internal/credshape"
)

// minSecret is the shortest found value that is masked: a shorter one would
// also hide ordinary words.
const minSecret = 8

// newMask hides the values the secrets analysis found, and everything that
// looks like a credential, in a text a stage keeps.
func newMask(values []string) func(string) string {
	var known []string
	for _, v := range values {
		for line := range strings.Lines(v) {
			if line = strings.TrimSpace(line); len(line) >= minSecret && !slices.Contains(known, line) {
				known = append(known, line)
			}
		}
	}
	// A value that contains another goes first.
	slices.SortFunc(known, func(a, b string) int { return len(b) - len(a) })
	return func(s string) string {
		for _, v := range known {
			s = strings.ReplaceAll(s, v, credshape.Masked)
		}
		return string(credshape.Mask([]byte(s)))
	}
}

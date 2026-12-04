package reposettings

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// Exclusion patterns (docs/DECISIONS.md A114, 3): a pattern is a
// '/'-separated path anchored at the repository root. Within a component
// '*' matches any run of characters and '?' one character; a whole
// component "**" matches zero or more components. A trailing '/' makes the
// pattern match directories only. A pattern matches a path when it matches
// the path itself or one of its ancestor directories. There are no
// character classes, braces, negations, escapes or regular expressions.
//
// Matching is linear in the path (docs/DECISIONS.md A114, 3). A component
// with wildcards is at most maxWildcardRunes characters and is matched
// with a bit-parallel automaton in one pass over the path component; a
// literal component by equality. Before its first "**" a pattern's parts
// are tried at one position each; a "**" and every part after it are tried
// at every position of a path. Each pattern costs one unit per "**", per
// wildcard component and per component after a "**", and the accepted
// patterns of a file together cost at most MaxPatternCost, so matching one
// path does work proportional to its length times a fixed bound whatever
// the file says (TestPatternMatchingIsBounded counts it). Applied caches
// the result per path, so a path is matched once per run on the worker and
// once per report build.

// Reasons an exclude entry is refused.
const (
	ReasonInvalidPattern = "invalid_pattern"
	ReasonAbsolutePath   = "absolute_path"
	ReasonParentPath     = "parent_path"
	// ReasonPatternBudget: the pattern would take the accepted patterns
	// over MaxPatternCost.
	ReasonPatternBudget = "pattern_budget_exceeded"
)

// Pattern bounds.
const (
	maxPatternBytes      = 256
	maxPatternComponents = 16
	maxDoubleStars       = 4
	// maxWildcardRunes bounds a component with '*' or '?' (the automaton's
	// states fit one machine word with its start state).
	maxWildcardRunes = 63
	// maxComponentStars bounds the '*' of one component.
	maxComponentStars = 8
	// MaxPatternCost bounds the cost units of all accepted exclude
	// patterns of a file ("**/*_test.go" costs 3, "gen/**" 1, "docs/" 0).
	MaxPatternCost = 64
)

// pattern is one compiled exclusion.
type pattern struct {
	text    string
	parts   []part
	dirOnly bool
	// cost is the pattern's cost units (MaxPatternCost).
	cost int
}

// part is one compiled component: "**", a literal, or a wildcard
// automaton (bit i+1 of a state is "the first i+1 runes of the component
// matched"; bit 0 is the start).
type part struct {
	doubleStar bool
	literal    string
	wild       bool
	last       uint64      // the accepting bit
	stars      uint64      // bits of '*' positions
	any        uint64      // bits of '?' positions
	ascii      [128]uint64 // bits of positions holding an ASCII rune
	other      map[rune]uint64
	starCount  int
}

// compilePattern validates p and compiles it; a non-empty reason refuses it.
func compilePattern(p string) (pattern, string) {
	switch {
	case p == "" || len(p) > maxPatternBytes || !utf8.ValidString(p):
		return pattern{}, ReasonInvalidPattern
	case strings.HasPrefix(p, "/") || strings.Contains(p, "\\") || (len(p) > 1 && p[1] == ':'):
		return pattern{}, ReasonAbsolutePath
	}
	for _, r := range p {
		if unicode.IsControl(r) || bidiControl(r) || strings.ContainsRune("[]{}!\"'", r) {
			return pattern{}, ReasonInvalidPattern
		}
	}
	body, dirOnly := strings.CutSuffix(p, "/")
	texts := strings.Split(body, "/")
	if len(texts) > maxPatternComponents {
		return pattern{}, ReasonInvalidPattern
	}
	out := pattern{text: p, dirOnly: dirOnly}
	stars := 0
	for _, text := range texts {
		switch {
		case text == "..":
			return pattern{}, ReasonParentPath
		case text == "" || text == ".":
			return pattern{}, ReasonInvalidPattern
		case text == "**":
			stars++
			out.cost++
			out.parts = append(out.parts, part{doubleStar: true})
			continue
		case strings.Contains(text, "**"):
			// "**" is a whole component or nothing.
			return pattern{}, ReasonInvalidPattern
		}
		c, ok := compilePart(text)
		if !ok {
			return pattern{}, ReasonInvalidPattern
		}
		if stars > 0 {
			out.cost++
		}
		if c.wild {
			out.cost++
		}
		out.parts = append(out.parts, c)
	}
	if stars > maxDoubleStars {
		return pattern{}, ReasonInvalidPattern
	}
	return out, ""
}

// compilePart compiles one component other than "**".
func compilePart(text string) (part, bool) {
	if !strings.ContainsAny(text, "*?") {
		return part{literal: text}, true
	}
	runes := []rune(text)
	if len(runes) > maxWildcardRunes || strings.Count(text, "*") > maxComponentStars {
		return part{}, false
	}
	c := part{wild: true, last: 1 << len(runes)}
	for i, r := range runes {
		bit := uint64(1) << (i + 1)
		switch {
		case r == '*':
			c.stars |= bit
			c.starCount++
		case r == '?':
			c.any |= bit
		case r < 128:
			c.ascii[r] |= bit
		default:
			if c.other == nil {
				c.other = map[rune]uint64{}
			}
			c.other[r] |= bit
		}
	}
	return c, true
}

// bidiControl reports the Unicode bidirectional formatting characters that
// can make displayed text read differently from its bytes.
func bidiControl(r rune) bool {
	return (r >= 0x202A && r <= 0x202E) || (r >= 0x2066 && r <= 0x2069) || r == 0x200E || r == 0x200F || r == 0x061C
}

// matches reports whether p matches path (a manifest path) or one of its
// ancestor directories.
func (p pattern) matches(path string) bool {
	var steps int64
	return p.matchesParts(strings.Split(path, "/"), &steps)
}

// matchesParts matches the components of a path. steps counts the work:
// one per component tried and one per rune a wildcard part reads.
func (p pattern) matchesParts(comps []string, steps *int64) bool {
	n := len(comps)
	// reach[j]: the pattern parts consumed so far match comps[:j].
	reach := make([]bool, n+1)
	next := make([]bool, n+1)
	reach[0] = true
	for _, c := range p.parts {
		clear(next)
		if c.doubleStar {
			seen := false
			for j := 0; j <= n; j++ {
				seen = seen || reach[j]
				next[j] = seen
			}
			*steps += int64(n + 1)
		} else {
			hit := false
			for j := 0; j < n; j++ {
				if reach[j] {
					*steps++
					if c.match(comps[j], steps) {
						next[j+1], hit = true, true
					}
				}
			}
			if !hit {
				return false
			}
		}
		reach, next = next, reach
	}
	// The path itself (unless the pattern names directories only) or one
	// of its ancestor directories.
	for j := 1; j < n; j++ {
		if reach[j] {
			return true
		}
	}
	return n > 0 && reach[n] && !p.dirOnly
}

// match matches one path component in one pass over its runes.
func (c part) match(s string, steps *int64) bool {
	if !c.wild {
		if len(c.literal) != len(s) {
			return false
		}
		*steps += int64(len(s))
		return c.literal == s
	}
	state := c.closure(1)
	for _, r := range s {
		*steps++
		var mask uint64
		if r < 128 {
			mask = c.ascii[r]
		} else {
			mask = c.other[r]
		}
		// Advance over a rune the position holds (a literal, '?' or a '*'
		// entered with it), or stay in a '*'.
		state = c.closure((state<<1)&(mask|c.any|c.stars) | state&c.stars)
		if state == 0 {
			return false
		}
	}
	return state&c.last != 0
}

// closure adds the '*' positions an empty run reaches from state.
func (c part) closure(state uint64) uint64 {
	for range c.starCount {
		grown := state | (state<<1)&c.stars
		if grown == state {
			break
		}
		state = grown
	}
	return state
}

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
// character classes, braces, negations, escapes or regular expressions,
// and matching is table-driven: no input backtracks exponentially.

// Reasons an exclude entry is refused.
const (
	ReasonInvalidPattern = "invalid_pattern"
	ReasonAbsolutePath   = "absolute_path"
	ReasonParentPath     = "parent_path"
)

// Pattern bounds.
const (
	maxPatternBytes      = 256
	maxPatternComponents = 16
	maxDoubleStars       = 4
)

// pattern is one compiled exclusion.
type pattern struct {
	text    string
	parts   []string
	dirOnly bool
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
	parts := strings.Split(body, "/")
	if len(parts) > maxPatternComponents {
		return pattern{}, ReasonInvalidPattern
	}
	stars := 0
	for _, part := range parts {
		switch {
		case part == "..":
			return pattern{}, ReasonParentPath
		case part == "" || part == ".":
			return pattern{}, ReasonInvalidPattern
		case part == "**":
			stars++
		case strings.Contains(part, "**"):
			// "**" is a whole component or nothing.
			return pattern{}, ReasonInvalidPattern
		}
	}
	if stars > maxDoubleStars {
		return pattern{}, ReasonInvalidPattern
	}
	return pattern{text: p, parts: parts, dirOnly: dirOnly}, ""
}

// bidiControl reports the Unicode bidirectional formatting characters that
// can make displayed text read differently from its bytes.
func bidiControl(r rune) bool {
	return (r >= 0x202A && r <= 0x202E) || (r >= 0x2066 && r <= 0x2069) || r == 0x200E || r == 0x200F || r == 0x061C
}

// matches reports whether p matches path (a manifest path) or one of its
// ancestor directories.
func (p pattern) matches(path string) bool {
	return p.matchesParts(strings.Split(path, "/"))
}

func (p pattern) matchesParts(comps []string) bool {
	n := len(comps)
	// reach[j]: the pattern parts consumed so far match comps[:j].
	reach := make([]bool, n+1)
	next := make([]bool, n+1)
	reach[0] = true
	for _, part := range p.parts {
		clear(next)
		if part == "**" {
			seen := false
			for j := 0; j <= n; j++ {
				seen = seen || reach[j]
				next[j] = seen
			}
		} else {
			for j := 0; j < n; j++ {
				if reach[j] && componentMatch(part, comps[j]) {
					next[j+1] = true
				}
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

// componentMatch matches one component against a part with '*' and '?'.
// It is the iterative wildcard match: one remembered star position, so it
// runs in O(len(part)*len(s)) at worst.
func componentMatch(part, s string) bool {
	if !strings.ContainsAny(part, "*?") {
		return part == s
	}
	pr, sr := []rune(part), []rune(s)
	pi, si, star, mark := 0, 0, -1, 0
	for si < len(sr) {
		switch {
		case pi < len(pr) && (pr[pi] == '?' || pr[pi] == sr[si]):
			pi++
			si++
		case pi < len(pr) && pr[pi] == '*':
			star, mark = pi, si
			pi++
		case star >= 0:
			pi = star + 1
			mark++
			si = mark
		default:
			return false
		}
	}
	for pi < len(pr) && pr[pi] == '*' {
		pi++
	}
	return pi == len(pr)
}

package gitleaks

import (
	"math"
	"strings"

	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
)

// valueSpan is where the value of f, a report of the ordinary scan, stands in
// the snapshot's file: the match gitleaks placed by line and column without
// what the record says stands around the value in it. The text found there
// must have the entropy gitleaks gives the value, so a match in decoded text,
// whose place is that of the encoded one, and a column counted otherwise
// (LimColumnsNotRecorded) have no span. The value is read in this process and
// never recorded.
func (p *publicValues) valueSpan(file string, f finding) (analysis.SecretSpan, bool) {
	if p == nil || f.Before == nil || f.After == nil || *f.Before < 0 || *f.After < 0 || f.StartColumn < 1 || f.EndColumn < 1 {
		return analysis.SecretSpan{}, false
	}
	lines := p.text(file)
	if f.EndLine > len(lines) {
		return analysis.SecretSpan{}, false
	}
	// at is the offset of a 1-based byte column as gitleaks 8.30.1 counts it:
	// one too high on every line after the first.
	at := func(line, column int) int {
		off := column - 1
		if line > 1 {
			off--
		}
		for _, l := range lines[:line-1] {
			off += len(l) + 1
		}
		return off
	}
	text := strings.Join(lines, "\n")
	s := analysis.SecretSpan{Start: at(f.StartLine, f.StartColumn) + *f.Before, End: at(f.EndLine, f.EndColumn) + 1 - *f.After}
	if s.Start < 0 || s.End > len(text) || s.Start >= s.End || math.Abs(entropy(text[s.Start:s.End])-f.Entropy) > 0.0002 {
		return analysis.SecretSpan{}, false
	}
	return s, true
}

// entropy is the Shannon entropy of a value as gitleaks counts it: characters
// over bytes.
func entropy(s string) float64 {
	counts := map[rune]int{}
	for _, c := range s {
		counts[c]++
	}
	e := 0.0
	for _, n := range counts {
		f := float64(n) / float64(len(s))
		e -= f * math.Log2(f)
	}
	return e
}

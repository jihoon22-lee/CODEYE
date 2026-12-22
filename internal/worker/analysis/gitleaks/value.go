package gitleaks

import (
	"math"
	"strings"

	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis"
)

// valueSpan is where the value of f, a report of the ordinary scan, stands in
// the snapshot's file: the match gitleaks placed by line and column without
// what the record says stands around the value in it. The lines of the match
// must have as many bytes before and after that place as the record counts,
// which no place beside it has, and the text there the entropy gitleaks gives
// the value. A match in decoded text, whose place is that of the encoded one,
// a column counted otherwise (LimColumnsNotRecorded) and a file gitleaks may
// cut into pieces, each with its own first line, have no span. The value is
// read in this process and never recorded.
func (p *publicValues) valueSpan(file string, f finding) (analysis.SecretSpan, bool) {
	if p == nil || f.Around == nil || f.StartLine < 1 || f.EndLine < f.StartLine {
		return analysis.SecretSpan{}, false
	}
	lines := p.text(file)
	if f.EndLine > len(lines) {
		return analysis.SecretSpan{}, false
	}
	// begin is the offset of a line, at that of a 1-based byte column as
	// gitleaks 8.30 counts it: one too high on every line after the first.
	begin := func(line int) (off int) {
		for _, l := range lines[:line-1] {
			off += len(l) + 1
		}
		return off
	}
	at := func(line, column int) int { return begin(line) + column - 1 - min(line-1, 1) }
	text := strings.Join(lines, "\n")
	if len(text) > pieceText {
		return analysis.SecretSpan{}, false
	}
	s := analysis.SecretSpan{Start: at(f.StartLine, f.StartColumn) + f.Around.Before, End: at(f.EndLine, f.EndColumn) + 1 - f.Around.After}
	if s.Start < 0 || s.End > len(text) || s.Start >= s.End || math.Abs(entropy(text[s.Start:s.End])-f.Entropy) > 0.0002 {
		return analysis.SecretSpan{}, false
	}
	// gitleaks counts the lines of a match from the line feed before them, and
	// from the start of the file where the last one has no line feed.
	before, after := s.Start-begin(f.StartLine)+min(f.StartLine-1, 1), begin(f.EndLine)+len(lines[f.EndLine-1])-s.End
	if f.Around.LineAfter != after || f.Around.LineBefore != before && f.Around.LineBefore != s.Start {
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

package record

import (
	"cmp"
	"slices"
)

// The line test of "the same defect" (docs/DECISIONS.md A108): two
// candidates' narrowed cited lines — the lines each pointed at with a range
// of its own, not the platform's excerpt windows — overlap in at least
// FoldOverlapNumerator / FoldOverlapDenominator of their union. The report
// folds verified findings of different review scopes with it (beside their
// category, validation and disposition), and the second defect exchange of a
// whole-run investigation drops a candidate with it (A118). A candidate that
// cited only whole windows of more than one line never matches: a shared
// window says nothing about which of its lines a defect is on.
const (
	FoldOverlapNumerator   = 2
	FoldOverlapDenominator = 5
)

// LineSpan is a range of lines, both ends included.
type LineSpan struct{ Start, End int }

// NarrowedLines are the code lines a candidate pointed at with a line range
// of its own (OriginCited excerpts among its citations), per path, as
// sorted disjoint spans. Whole windows the platform sent (context, header,
// declaration, explored) are left out, except a window of one line, which
// names that line as a range would (Narrow keeps a range equal to the window
// as the window).
func NarrowedLines(evidence []string, catalog map[string]Excerpt) map[string][]LineSpan {
	out := map[string][]LineSpan{}
	for _, id := range evidence {
		e, ok := catalog[id]
		if !ok || e.Kind != "code" || (e.Origin != OriginCited && e.End != e.Start) || e.Start < 1 || e.End < e.Start {
			continue
		}
		out[e.Path] = append(out[e.Path], LineSpan{e.Start, e.End})
	}
	for p, spans := range out {
		slices.SortFunc(spans, func(a, b LineSpan) int { return cmp.Or(cmp.Compare(a.Start, b.Start), cmp.Compare(a.End, b.End)) })
		merged := []LineSpan{spans[0]}
		for _, s := range spans[1:] {
			last := &merged[len(merged)-1]
			if s.Start <= last.End+1 {
				last.End = max(last.End, s.End)
				continue
			}
			merged = append(merged, s)
		}
		out[p] = merged
	}
	return out
}

// SpanLines counts the lines of m.
func SpanLines(m map[string][]LineSpan) int {
	n := 0
	for _, spans := range m {
		for _, s := range spans {
			n += s.End - s.Start + 1
		}
	}
	return n
}

// SharedLines counts the lines both sets hold.
func SharedLines(a, b map[string][]LineSpan) int {
	n := 0
	for p, x := range a {
		y := b[p]
		i, j := 0, 0
		for i < len(x) && j < len(y) {
			lo, hi := max(x[i].Start, y[j].Start), min(x[i].End, y[j].End)
			if lo <= hi {
				n += hi - lo + 1
			}
			if x[i].End < y[j].End {
				i++
			} else {
				j++
			}
		}
	}
	return n
}

// NarrowedOverlap reports the line test: the two sets share a line and
// their shared lines are at least FoldOverlapNumerator /
// FoldOverlapDenominator of their union.
func NarrowedOverlap(a, b map[string][]LineSpan) bool {
	shared := SharedLines(a, b)
	union := SpanLines(a) + SpanLines(b) - shared
	return shared > 0 && FoldOverlapDenominator*shared >= FoldOverlapNumerator*union
}

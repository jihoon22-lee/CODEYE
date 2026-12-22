package sourceview

import (
	"slices"

	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
	"github.com/jihoon22-lee/CODEYE/internal/worker/source"
)

// BaseScanOf counts the scan of the merge-base text of the files whose
// removed lines the review could send (source.BaseCandidates), by their
// verdict: a file the scan does not list is not recorded. The counts and the
// rules are what a report says of it; the matched text stays on the node.
func BaseScanOf(c *source.ChangeContext, b *source.BaseScan) *record.BaseScanRef {
	out := &record.BaseScanRef{}
	if b != nil {
		out.Analyzer = b.Analyzer
	}
	for _, p := range source.BaseCandidates(c) {
		out.Files++
		state, why := b.Verdict(p)
		switch state {
		case source.BaseClean:
			out.Clean++
		case source.BaseFlagged:
			out.Flagged++
			var rules []string
			for _, f := range b.Files {
				if f.Path == p {
					out.Findings += len(f.Findings)
					for _, x := range f.Findings {
						if record.ValidRuleID(x.Rule) {
							rules = sorted(rules, x.Rule)
						}
					}
				}
			}
			if len(rules) == 0 {
				rules = []string{record.UnknownRule}
			}
			if len(out.FlaggedFiles) < record.MaxBaseScanFlags {
				out.FlaggedFiles = append(out.FlaggedFiles, record.BaseScanFlag{Path: p, Rules: rules[:min(len(rules), 8)]})
			}
		default:
			out.NotScanned++
			out.NotScannedReasons = sorted(out.NotScannedReasons, why)
		}
	}
	return out
}

// sorted adds s to the sorted list l once.
func sorted(l []string, s string) []string {
	if i, there := slices.BinarySearch(l, s); !there {
		return slices.Insert(l, i, s)
	}
	return l
}

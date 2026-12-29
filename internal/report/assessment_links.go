package report

import "github.com/jihoon22-lee/CODEYE/internal/worker/stages/stagedoc"

// A reader may have established the same operation, trigger and effect
// for two claims but confirmed only one of them. A shared line alone
// never proposes a link. Ambiguous groups are left for separate review.
func (s *stagesRead) relateQuestions(x *Assessment, index map[string]int) {
	causes := s.adjudicatedCauses()
	if len(causes) < 2 {
		return
	}
	type match struct{ signature, location string }
	groups := map[match][]*foundProblem{}
	for _, p := range s.problems {
		id := p.e.str("id")
		c, ok := causes[id]
		if !ok || c.Signature == "" || p.outside || p.left != nil {
			continue
		}
		if _, ok := index[p.f.ID]; !ok {
			continue
		}
		key := match{c.Signature, c.Location}
		groups[key] = append(groups[key], p)
	}
	for _, pair := range groups {
		if len(pair) != 2 {
			continue
		}
		q, target := pair[0].f, pair[1].f
		if !unconfirmedProblem(q) {
			q, target = target, q
		}
		if relatedAssessment(q, target) {
			x.Cases[index[q.ID]].RelatedFindingID = target.ID
		}
	}
}

// Check the public part of the relationship even on a code-free export.
// Only the builder has the original per-claim cause signatures.
func relatedAssessment(q, target Finding) bool {
	if !unconfirmedProblem(q) || q.Problem.Earlier != nil || target.Problem == nil || target.Problem.Earlier != nil ||
		!standingOf(target).Confirmed() || q.ID == target.ID || q.Disposition != "open" || target.Disposition != "open" {
		return false
	}
	for _, a := range q.Locations {
		if a.StartLine == 0 || stagedoc.DocumentPath(a.Path) {
			continue
		}
		for _, b := range target.Locations {
			if b.StartLine > 0 && a.SnapshotID == b.SnapshotID && a.Path == b.Path && a.StartLine <= b.EndLine && b.StartLine <= a.EndLine {
				return true
			}
		}
	}
	return false
}

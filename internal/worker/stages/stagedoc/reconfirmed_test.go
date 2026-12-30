package stagedoc

import (
	"maps"
	"slices"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/guide"
)

func TestReconfirmedGroupNeverIncludesAnUnresolvedMember(t *testing.T) {
	vote := func(role string, ids ...string) Conversation {
		return Conversation{Role: role, Share: ids, Equivalence: &Equivalence{Groups: [][]string{ids}}, Finish: &Finish{Status: guide.StatusDone}}
	}
	decision := func(id, v string) guide.Entry {
		return guide.Entry{"problem_id": id, "verdict": v, "locations": []any{"handler.go:6"}}
	}
	for _, kind := range []string{"agreed", "two-unresolved", "missing", "wrong", "duplicate", "extra-before", "independent", "extra-after", "split", "no-initial", "discarded", "partial", "repeat-vote", "other-group", "prior-alias", "earlier-qa", "different-line", "earlier-line", "document-only", "reclassified", "no-new-trial", "overlap-only", "disjoint"} {
		t.Run(kind, func(t *testing.T) {
			code := ReviewedClaim{Standing: guide.Standing{Item: "error", Verdict: guide.VerdictByCode, Severity: "medium", Occurs: "usual"}, Lines: []guide.Place{{Path: "handler.go", Start: 5, End: 7}}}
			fresh := code
			fresh.FromQA = true
			fresh.Standing.Verdict = guide.VerdictReproduced
			fresh.Standing.Severity = "high"
			claims := map[string]ReviewedClaim{"one": code, "two": code, "qa": fresh}
			initial := []Conversation{vote(ByEffect, "one", "held", "two"), vote(ByRemedy, "two", "one", "held")}
			final := []Conversation{vote(ByEffect, "one", "two", "qa"), vote(ByRemedy, "qa", "two", "one")}
			earlier := []guide.Entry{decision("one", guide.VerdictByCode), decision("two", guide.VerdictByCode), decision("held", guide.VerdictByCode)}
			later := []guide.Entry{earlier[0], earlier[1], decision("qa", guide.VerdictReproduced), decision("held", guide.VerdictUnconfirmed)}
			switch kind {
			case "two-unresolved":
				initial = []Conversation{vote(ByEffect, "one", "held", "two", "other"), vote(ByRemedy, "two", "one", "held", "other")}
				earlier = append(earlier, decision("other", guide.VerdictByCode))
				later = append(later, decision("other", guide.VerdictUnconfirmed))
			case "missing":
				later = later[:3]
			case "wrong":
				later[3]["verdict"] = guide.VerdictWrong
			case "duplicate":
				later = append(later, later[3])
			case "extra-before":
				initial[1] = vote(ByRemedy, "two", "one", "held", "other")
			case "independent":
				initial[1] = vote(ByRemedy, "one", "held")
			case "extra-after":
				final[1] = vote(ByRemedy, "two", "qa", "one", "extra")
			case "split":
				final[1].Equivalence.Groups = [][]string{}
			case "no-initial":
				initial = nil
			case "discarded":
				initial[0].Discarded = true
			case "partial":
				final[1].Finish.Status = guide.StatusPartial
			case "repeat-vote":
				initial = append(initial, initial[1])
			case "other-group":
				initial = []Conversation{vote(ByEffect, "one", "held", "third"), vote(ByRemedy, "one", "held", "third")}
			case "earlier-qa":
				earlier = append(earlier, decision("qa", guide.VerdictByCode))
			case "different-line":
				fresh.Lines = []guide.Place{{Path: "handler.go", Start: 8, End: 10}}
				claims["qa"] = fresh
			case "earlier-line":
				earlier[2]["locations"] = []any{"handler.go:16"}
			case "document-only":
				earlier[2]["locations"] = []any{"README.md:6"}
			case "reclassified":
				code.Standing.Item = "doc_gap"
				claims["two"] = code
			case "no-new-trial":
				fresh.Standing.Verdict = guide.VerdictByCode
				claims["qa"] = fresh
				later[2]["verdict"] = guide.VerdictByCode
			case "overlap-only":
				earlier[2]["verdict"] = guide.VerdictUnconfirmed
			case "disjoint":
				later[3]["verdict"] = guide.VerdictByCode
			}
			first := CodeRepresentatives(initial, claims, nil)
			if kind == "prior-alias" {
				first["other"] = "one"
			}
			original := maps.Clone(first)
			for range 2 {
				out := TrialRepresentatives(first, initial, final, claims, earlier, later)
				if !maps.Equal(original, first) {
					t.Fatal("mutated earlier decisions")
				}
				if kind == "agreed" || kind == "two-unresolved" {
					if out["one"] != "qa" || out["two"] != "qa" || out["qa"] != "qa" || out["held"] != "held" || kind == "two-unresolved" && out["other"] != "other" {
						t.Errorf("unexpected group %v", out)
					}
				} else {
					for id, head := range out {
						if head != id && original[id] != head {
							t.Errorf("joined without agreement %v", out)
						}
					}
				}
				slices.Reverse(initial)
				slices.Reverse(final)
				slices.Reverse(earlier)
				slices.Reverse(later)
			}
		})
	}
}

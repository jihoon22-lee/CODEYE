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

// TC-1995: a direct second reading can match unchanged decisions without
// any new observation. All unresolved conditions keep their own identity.
func TestRemainingClaimsRequireFreshAgreementOnTheWholeSet(t *testing.T) {
	vote := func(role string, ids ...string) Conversation {
		return Conversation{Role: role, Share: ids, Equivalence: &Equivalence{Groups: [][]string{ids}}, Finish: &Finish{Status: guide.StatusDone}}
	}
	for _, change := range []string{"agreed", "document", "missing-early", "bad-early", "missing-late", "duplicate", "fixed", "rejected", "reworded", "changed-location", "past-location", "from-qa", "no-lines", "aliased", "has-alias", "mixed", "improvement", "new-pair", "missing-peer", "missing-vote", "incomplete", "discarded", "overlap", "repeated", "subset", "other-match", "no-agreement"} {
		t.Run(change, func(t *testing.T) {
			group := []string{"a", "b", "held", "c", "other"}
			code := ReviewedClaim{Standing: guide.Standing{Item: "error", Verdict: guide.VerdictByCode, Severity: "medium", Occurs: "usual"}, Lines: []guide.Place{{Path: "app.go", Start: 6, End: 7}}}
			one := code
			one.Standing.Severity = "high"
			claims := map[string]ReviewedClaim{"a": code, "b": one, "c": code}
			pre := []Conversation{vote(ByEffect, group...), vote(ByRemedy, "held", "a", "other", "b", "c")}
			post := []Conversation{vote(ByEffect, "a", "c", "b"), vote(ByRemedy, "b", "a", "c")}
			var before, after []guide.Entry
			for _, id := range group {
				v := guide.Entry{"problem_id": id, "verdict": guide.VerdictByCode, "locations": []any{"app.go:6"}, "reason": "reported cause"}
				before = append(before, maps.Clone(v))
				if _, ok := claims[id]; !ok {
					v["verdict"] = guide.VerdictUnconfirmed
				}
				after = append(after, v)
			}
			switch change {
			case "document":
				for id, c := range claims {
					c.Standing.Item = "doc_gap"
					claims[id] = c
				}
			case "missing-early":
				before = before[1:]
			case "bad-early":
				pre[1] = vote(ByRemedy, "a", "b", "held", "c")
			case "missing-late":
				after = after[:4]
			case "duplicate":
				after = append(after, after[1])
			case "fixed":
				after[4]["verdict"] = guide.VerdictFixed
			case "rejected":
				after[2]["verdict"] = guide.VerdictWrong
			case "reworded":
				after[0]["reason"] = "other condition"
			case "changed-location":
				after[1]["locations"] = []any{"app.go:6-7"}
			case "past-location":
				before[4]["locations"] = []any{"app.go:8"}
			case "from-qa":
				one.FromQA = true
				claims["b"] = one
			case "no-lines":
				one.Lines = nil
				claims["b"] = one
			case "mixed":
				one.Standing.Item = "doc_gap"
				claims["b"] = one
			case "improvement":
				for id, c := range claims {
					c.Standing.Item = guide.ItemImprovement
					claims[id] = c
				}
			case "new-pair":
				before[4]["verdict"] = guide.VerdictUnconfirmed
			case "missing-peer":
				delete(claims, "c")
			case "missing-vote":
				post = post[:1]
			case "incomplete":
				post[1].Finish.Status = guide.StatusPartial
			case "discarded":
				post[1].Discarded = true
			case "overlap":
				post[0] = vote(ByEffect, "a", "b", "c", "extra")
			case "repeated":
				post = append(post, post[1])
			case "subset":
				post = []Conversation{vote(ByEffect, "a", "b"), vote(ByRemedy, "b", "a")}
			case "other-match":
				post[1] = vote(ByRemedy, "a", "c")
			case "no-agreement":
				post = nil
			}
			first := CodeRepresentatives(pre, claims, nil)
			if change == "aliased" {
				first["a"] = "outside"
			}
			if change == "has-alias" {
				first["outside"] = "c"
			}
			if change == "agreed" || change == "document" {
				nominated := RemainingClaims(first, pre, claims, before, after)
				if len(nominated) != 1 || !slices.Equal(nominated[0], []string{"a", "b", "c"}) {
					t.Fatalf("nominated %v", nominated)
				}
			}
			want := maps.Clone(first)
			if change == "agreed" || change == "document" {
				want["a"], want["c"] = "b", "b"
			}
			saved := maps.Clone(first)
			for range 2 {
				got := TrialRepresentatives(first, pre, post, claims, before, after)
				if !maps.Equal(first, saved) || !maps.Equal(got, want) {
					t.Fatalf("got %v, want %v", got, want)
				}
				slices.Reverse(before)
				slices.Reverse(after)
				slices.Reverse(pre)
				slices.Reverse(post)
			}
		})
	}
}

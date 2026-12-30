package stagedoc

import (
	"maps"
	"slices"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/guide"
)

func TestMatchingSuggestionsRequireAnUnchangedCodePair(t *testing.T) {
	for _, variant := range []string{"same", "promise", "noHarm", "impact", "pending", "trial", "priority", "occurrence", "unrelated", "third", "differentLine", "moved", "noJointReading", "stale", "duplicateVote", "split", "largerGroup"} {
		t.Run(variant, func(t *testing.T) {
			claim := ReviewedClaim{
				Standing: guide.Standing{Item: "error", Verdict: guide.VerdictByCode, Severity: "medium", Occurs: "usual", Promise: true},
				Lines:    []guide.Place{{Path: "app.go", Start: 8, End: 9}}, BrokenPromise: "같은 단위로 표시한다", UserHarm: "두 값의 크기를 다르게 읽는다",
			}
			hint := claim
			hint.Standing.Item = guide.ItemImprovement
			first := Conversation{Role: "verdict", Share: []string{"note", "bug"}, Finish: &Finish{Status: guide.StatusDone}, Causes: []Cause{
				{ProblemID: "note", Location: "app.go:8", Signature: "common"}, {ProblemID: "bug", Location: "app.go:8", Signature: "common"},
			}}
			match := func(role string) Conversation {
				return Conversation{Role: role, Share: []string{"note", "bug"}, Finish: &Finish{Status: guide.StatusDone}, Equivalence: &Equivalence{Groups: [][]string{{"note", "bug"}}}}
			}
			sessions := []Conversation{first, match(ByEffect), match(ByRemedy)}
			stable := AcceptedCauses(sessions)
			switch variant {
			case "promise":
				hint.BrokenPromise = "다른 단위로 표시한다"
			case "noHarm":
				hint.UserHarm, claim.UserHarm = "", ""
			case "impact":
				hint.UserHarm = "값을 잃는다"
			case "pending":
				claim.Standing.Verdict = guide.VerdictUnconfirmed
			case "trial":
				hint.FromQA = true
			case "priority":
				hint.Standing.Severity = "high"
			case "occurrence":
				hint.Standing.Occurs = "rare"
			case "unrelated":
				claim.Standing.Item = "doc_gap"
			case "third":
				stable["extra"] = Cause{ProblemID: "extra", Location: "app.go:8", Signature: "common"}
			case "differentLine":
				hint.Lines = []guide.Place{{Path: "app.go", Start: 9, End: 10}}
			case "moved":
				hint.Lines = []guide.Place{{Path: "other.go", Start: 8, End: 9}}
			case "noJointReading":
				sessions[0].Share = sessions[0].Share[1:]
			case "stale":
				late := first
				late.Causes = []Cause{{ProblemID: "note", Location: "app.go:8", Signature: "changed"}}
				stable = AcceptedCauses(sessions, []Conversation{late})
			case "duplicateVote":
				sessions = append(sessions, match(ByEffect))
			case "split":
				sessions[1].Equivalence.Groups = [][]string{}
			case "largerGroup":
				sessions[2].Share = append(sessions[2].Share, "extra")
				sessions[2].Equivalence.Groups[0] = sessions[2].Share
			}
			claims := map[string]ReviewedClaim{"note": hint, "bug": claim}
			if hint.Overlaps(hint) || len(MatchingSuggestions(sessions, stable, claims)) > 1 {
				t.Fatal("suggestion was compared from line overlap alone")
			}
			if got := Representatives(sessions, claims); got["note"] != "note" || got["bug"] != "bug" {
				t.Fatal("ordinary review crosses categories")
			}
			for range 4 {
				got := CodeRepresentatives(sessions, claims, stable)
				want := "note"
				if variant == "same" {
					want = "bug"
				}
				if got["note"] != want || got["bug"] != "bug" {
					t.Fatalf("unexpected representatives: %v", got)
				}
				slices.Reverse(sessions)
			}
		})
	}
}

func TestTrialMatchesNeverBridgeEarlierDecisions(t *testing.T) {
	before := map[string]string{"p": "p", "secondary": "p", "other": "other"}
	for _, kind := range []string{"extend", "new", "old", "alias", "bridge", "disjoint", "partial", "dispute", "stale"} {
		t.Run(kind, func(t *testing.T) {
			c := ReviewedClaim{Standing: guide.Standing{Item: "error", Verdict: guide.VerdictByCode, Severity: "high", Occurs: "usual"}, Lines: []guide.Place{{Path: "app.go", Start: 5, End: 7}}}
			rows := map[string]ReviewedClaim{"p": c, "secondary": c, "other": c}
			fresh := c
			fresh.FromQA = true
			fresh.Standing.Severity = "critical"
			rows["new"], rows["next"] = fresh, fresh
			ids := []string{"p", "new"}
			switch kind {
			case "new":
				ids = []string{"new", "next"}
			case "old":
				ids = []string{"other", "p"}
			case "bridge":
				ids = []string{"p", "other", "new"}
			case "alias":
				ids = []string{"secondary", "new"}
			case "disjoint":
				c.Lines = []guide.Place{{Path: "app.go", Start: 5, End: 5}}
				rows["secondary"] = c
				fresh.Lines = []guide.Place{{Path: "app.go", Start: 7, End: 7}}
				rows["new"] = fresh
			case "stale":
				delete(rows, "new")
			}
			var records []Conversation
			for _, role := range []string{ByEffect, ByRemedy} {
				records = append(records, Conversation{Role: role, Share: ids, Finish: &Finish{Status: "done"}, Equivalence: &Equivalence{Groups: [][]string{ids}}})
			}
			if kind == "partial" {
				records[0].Discarded = true
			}
			if kind == "dispute" {
				records[0].Equivalence.Groups = [][]string{}
			}
			for range 2 {
				out := TrialRepresentatives(before, nil, records, rows, []guide.Entry{}, nil)
				if before["secondary"] != "p" || out["other"] != "other" || out["p"] != out["secondary"] {
					t.Fatalf("changed an earlier link: %v", out)
				}
				if (out["p"] == "new") != (kind == "extend") || (out["next"] == "new") != (kind == "new") || kind != "extend" && out["p"] != "p" {
					t.Fatalf("wrong group: %v", out)
				}
				slices.Reverse(records)
			}
		})
	}
}

func TestDeferredTrialCannotBridgeEarlierEvidence(t *testing.T) {
	for _, mode := range []string{"deferred", "cause", "compared", "cancelled", "changed", "excluded", "linked", "code", "two-prior", "no-qa"} {
		t.Run(mode, func(t *testing.T) {
			prior := map[string]string{"known": "known", "related": "known"}
			claim := ReviewedClaim{
				Standing: guide.Standing{Item: "error", Verdict: guide.VerdictReproduced, Severity: "high", Occurs: "usual"},
				Lines:    []guide.Place{{Path: "limit.go", Start: 2, End: 3}},
			}
			observed := claim
			observed.FromQA = true
			claims := map[string]ReviewedClaim{"known": claim, "related": claim, "open": claim, "qa": observed}
			verdicts := []guide.Entry{{"problem_id": "open", "verdict": guide.VerdictUnconfirmed}}
			ids := []string{"known", "open", "qa"}
			var earlier []Conversation
			switch mode {
			case "cause":
				earlier = []Conversation{{Role: "verdict", Causes: []Cause{{ProblemID: "open", Signature: "cause"}}}}
			case "compared", "cancelled":
				earlier = []Conversation{{Role: ByEffect, Share: []string{"known", "open"}, Discarded: mode == "cancelled"}}
			case "changed":
				verdicts = append(verdicts, guide.Entry{"problem_id": "open", "verdict": guide.VerdictByCode})
			case "excluded":
				verdicts[0]["verdict"] = guide.VerdictWrong
			case "linked":
				prior["open"] = "open"
			case "code":
				claim.Standing.Verdict = guide.VerdictByCode
				claims["open"] = claim
			case "two-prior":
				claims["other"] = claim
				ids = append(ids, "other")
			case "no-qa":
				ids = ids[:2]
			}
			var readings []Conversation
			for _, role := range []string{ByEffect, ByRemedy} {
				readings = append(readings, Conversation{Role: role, Share: ids, Finish: &Finish{Status: guide.StatusDone}, Equivalence: &Equivalence{Groups: [][]string{ids}}})
			}
			original := maps.Clone(prior)
			for range 2 {
				out := TrialRepresentatives(prior, earlier, readings, claims, verdicts, nil)
				if !maps.Equal(prior, original) || out["related"] != out["known"] {
					t.Fatalf("earlier group changed: %v", out)
				}
				if mode == "deferred" {
					if out["open"] != out["known"] || out["qa"] != out["known"] {
						t.Errorf("direct match did not include both reproductions: %v", out)
					}
				} else if out["known"] != "known" || out["open"] != prior["open"] || out["qa"] != "" && out["qa"] != "qa" {
					t.Errorf("earlier decisions joined via QA: %v", out)
				}
				slices.Reverse(readings)
			}
		})
	}
}

func TestEquivalenceIsALocalPartition(t *testing.T) {
	share := []string{"q", "r", "s", "t"}
	for _, groups := range [][][]string{nil, {{"q"}}, {{"q", "none"}}, {{"q", "q"}}, {{"q", "r"}, {"r", "s"}}, {{}}} {
		if (Equivalence{Groups: groups}).Valid(share) {
			t.Errorf("invalid assignment accepted %v", groups)
		}
	}
	for _, groups := range [][][]string{{}, {{"q", "r"}}, {{"q", "s"}, {"t", "r"}}} {
		if !(Equivalence{Groups: groups}).Valid(share) {
			t.Errorf("invalid refusal %v", groups)
		}
	}
}

func TestEquivalenceCannotBridgeDisjointAnswers(t *testing.T) {
	answers := func(role string, ids ...string) Conversation {
		return Conversation{Share: ids, Role: role, Finish: &Finish{Status: "done"}, Equivalence: &Equivalence{Groups: [][]string{ids}}}
	}
	c := ReviewedClaim{Standing: guide.Standing{Item: "error", Verdict: guide.VerdictByCode, Severity: "high", Occurs: "usual"}, Lines: []guide.Place{{Path: "main.go", Start: 7, End: 8}}}
	claims := map[string]ReviewedClaim{"a": c, "b": c, "c": c}
	rs := Representatives([]Conversation{answers(ByEffect, "a", "b"), answers(ByEffect, "a", "c"), answers(ByRemedy, "a", "b", "c")}, claims)
	for k, v := range rs {
		if k != v {
			t.Fatal("a repeated member connected two different answers")
		}
	}
}

func TestIndependentMatchesRequireSharedImplementationAndBothReviews(t *testing.T) {
	work := []string{"a", "b", "c"}
	observations := func(role string, groups ...[]string) Conversation {
		return Conversation{Role: role, Share: slices.Clone(work), Equivalence: &Equivalence{Groups: groups}, Finish: &Finish{Status: "done"}}
	}
	for _, kind := range []string{"all", "split", "missing", "stale", "partial", "indirect", "document", "unconfirmed", "ambiguous", "separate", "disjoint", "other-item", "invalid"} {
		t.Run(kind, func(t *testing.T) {
			rows := map[string]ReviewedClaim{}
			for i, id := range work {
				at := []string{"handler.go:21-26", "handler.go:26-35", "handler.go:25-31"}[i]
				rows[id] = ReviewedClaim{Standing: guide.Standing{Severity: []string{"medium", "high", "high"}[i], Item: "error", Occurs: "usual", Verdict: "confirmed_by_code"}, Lines: ImplementationLines([]string{"README.md:8", at}, []string{at, "handler.go:18-50"})}
			}
			reviews := []Conversation{observations(ByEffect, work), observations(ByRemedy, work)}
			q := rows["c"]
			want := map[string]string{"a": "a", "b": "b", "c": "c"}
			switch kind {
			case "all":
				want["a"], want["c"] = "b", "b"
			case "split":
				reviews[1] = observations(ByRemedy, []string{"b", "a"})
				want["a"] = "b"
			case "missing":
				reviews = reviews[:1]
			case "stale":
				reviews[1].Discarded = true
			case "partial":
				reviews[1].Finish.Status = "partial"
			case "indirect":
				q.Lines = ImplementationLines([]string{"handler.go:23-25", "handler.go:27-31"}, []string{"handler.go:1-42"})
			case "document":
				q.Lines = ImplementationLines([]string{"README.md:8"}, []string{"README.md:8"})
			case "disjoint":
				q.Lines = ImplementationLines([]string{"handler.go:26"}, []string{"handler.go:25"})
			case "unconfirmed":
				q.Standing.Verdict = "unconfirmed"
			case "other-item":
				q.Standing.Item = "doc_gap"
			case "ambiguous":
				reviews = append(reviews, observations(ByEffect, work))
			case "separate":
				reviews[1] = observations(ByRemedy)
			case "invalid":
				reviews[0].Equivalence.Groups = [][]string{{"a", "b", "other"}}
			}
			rows["c"] = q
			for range 3 {
				got := Representatives(reviews, rows)
				if !maps.Equal(got, want) {
					t.Fatalf("got %v want %v", got, want)
				}
				slices.Reverse(reviews)
			}
		})
	}
}

package stagedoc

import (
	"maps"
	"slices"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/guide"
)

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
				out := TrialRepresentatives(before, records, rows)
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

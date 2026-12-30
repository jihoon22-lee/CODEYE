package stagedoc

import (
	"maps"
	"slices"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/guide"
)

func TestTrialSuggestionRequiresDirectAgreementOnAllRecords(t *testing.T) {
	pair := func(x, y, signature string) Conversation {
		return Conversation{Role: "verdict", Share: []string{x, y}, Finish: &Finish{Status: guide.StatusDone}, Causes: []Cause{
			{ProblemID: x, Location: "app.go:8", Signature: signature},
			{ProblemID: y, Location: "app.go:8", Signature: signature},
		}}
	}
	vote := func(role string, ids ...string) Conversation {
		return Conversation{Role: role, Share: []string{"trial", "note", "issue", "other"}, Finish: &Finish{Status: guide.StatusDone},
			Equivalence: &Equivalence{Groups: [][]string{ids}}}
	}
	for _, change := range []string{
		"agree", "separate", "sameLineOnly", "partial", "earlyOther", "lateOther", "missingReceipt", "disagreement", "largerGroup",
		"duplicateVote", "discarded", "badShare", "incomplete", "twoPairs", "previousGroup", "previousVote", "changedSuggestion",
		"moved", "unrelated", "newSuggestion", "notQA", "codeOnly", "uncertain", "severity", "frequency", "promise", "harm", "omitted", "legacy",
	} {
		t.Run(change, func(t *testing.T) {
			issue := ReviewedClaim{Standing: guide.Standing{Item: "error", Verdict: guide.VerdictReproduced, Severity: "low", Occurs: "rare", Promise: true},
				Lines: []guide.Place{{Path: "app.go", Start: 7, End: 9}}, BrokenPromise: "미지정 상태를 구분한다", UserHarm: "미지정 상태의 의미를 알 수 없다"}
			trial, note := issue, issue
			trial.FromQA = true
			note.Standing.Item, note.Standing.Verdict = guide.ItemImprovement, guide.VerdictByCode
			note.UserHarm = "상태의 뜻이 불분명하다"
			first := map[string]string{"unrelated": "unrelated"}
			early := []Conversation{pair("note", "issue", "early")}
			late := []Conversation{pair("issue", "trial", "later"),
				vote(ByEffect, "trial", "note", "issue"), vote(ByRemedy, "issue", "trial", "note")}
			switch change {
			case "separate":
				late[1], late[2] = vote(ByEffect, "issue", "trial"), vote(ByRemedy, "trial", "issue")
			case "sameLineOnly":
				early[0].Causes[1].Signature = "different"
			case "partial":
				early[0].Finish.Status = guide.StatusPartial
			case "earlyOther":
				early = append(early, pair("issue", "other", "early"))
			case "lateOther":
				late = append(late, pair("trial", "other", "later"))
			case "missingReceipt":
				late = late[:2]
			case "disagreement":
				late[2] = vote(ByRemedy, "trial", "issue")
			case "largerGroup":
				late[1] = vote(ByEffect, "note", "trial", "issue", "other")
			case "duplicateVote":
				late = append(late, late[1])
			case "discarded":
				late[2].Discarded = true
			case "badShare":
				late[1].Share = []string{"trial", "issue"}
			case "incomplete":
				late[1].Finish.Status = guide.StatusPartial
			case "twoPairs":
				late[1], late[2] = vote(ByEffect, "note", "issue"), vote(ByRemedy, "issue", "trial")
			case "previousGroup":
				first["issue"], first["other"] = "other", "other"
			case "previousVote":
				first["note"] = "note"
			case "changedSuggestion":
				late = append(late, pair("note", "else", "separate"))
			case "moved":
				late[0].Causes[0].Location, late[0].Causes[1].Location = "app.go:9", "app.go:9"
			case "unrelated":
				note.Lines = []guide.Place{{Path: "app.go", Start: 9, End: 10}}
			case "newSuggestion":
				note.FromQA = true
			case "notQA":
				trial.FromQA = false
			case "codeOnly":
				issue.Standing.Verdict, trial.Standing.Verdict = guide.VerdictByCode, guide.VerdictByCode
			case "uncertain":
				issue.Standing.Verdict = guide.VerdictUnconfirmed
			case "severity":
				note.Standing.Severity = "high"
			case "frequency":
				trial.Standing.Occurs = "usual"
			case "promise":
				trial.BrokenPromise = "모든 값을 표시한다"
			case "harm":
				note.UserHarm = " "
			case "legacy":
				early = nil
			}
			claims := map[string]ReviewedClaim{"issue": issue, "trial": trial, "note": note}
			if change == "omitted" {
				delete(claims, "issue")
			}
			prior := maps.Clone(first)
			for range 2 {
				got := TrialRepresentatives(first, early, late, claims, []guide.Entry{}, nil)
				if change == "agree" {
					if got["issue"] == "" || got["note"] != got["issue"] || got["trial"] != got["issue"] || got["note"] == "note" {
						t.Fatalf("expected a single reproduced error: %v", got)
					}
				} else if got["note"] != first["note"] && got["note"] != "note" {
					t.Fatalf("changed a separate suggestion: %v", got)
				}
				if (change == "separate" || change == "disagreement" || change == "largerGroup") && (got["issue"] == "" || got["issue"] != got["trial"]) {
					t.Fatal("a separate suggestion split the confirmed error")
				}
				if !maps.Equal(first, prior) || got["unrelated"] != "unrelated" {
					t.Fatal("changed a previous decision")
				}
				slices.Reverse(late)
			}
		})
	}
}

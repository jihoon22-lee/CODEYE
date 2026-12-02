package review

import (
	"fmt"
	"strings"
	"testing"
)

// The standing rules of a request: a task that does not explore keeps the
// wording it had before exploration, byte for byte; an exploring task's
// requests admit what its reads returned. Both variants are pinned in full.
func TestStandingRulesOfExploringRequests(t *testing.T) {
	plain, exploring := &roleStage{}, &roleStage{exploreText: "x"}
	chars := plain.limit().chars
	citation := "Cite a code or test excerpt as \"<evidence id>:<start>-<end>\" (one line: \"<evidence id>:<line>\"), for example \"ev_5f0c2a9e1b7d4c3a8e6f2b10:120-134\": " +
		"the lines that show the point, inside that excerpt's start_line..end_line and at most 80 lines. " +
		"An excerpt of more than 80 lines (end_line - start_line + 1 > 80) is citable only with such a range: its ID alone is rejected. " +
		"Cite a document excerpt by its ID alone."
	prose := fmt.Sprintf("Keep every text field under %d characters of concise Korean prose (a mechanism under %d).", chars, 2*chars)
	for _, c := range []struct {
		name, got, want string
	}{
		{"request", plain.requestRules(), "\nUse only the provided input. No code execution, test runs, reproduction or external access: never claim any. " +
			"Source excerpts show each line as \"<line>| <text>\"; the numbers are not part of the source. Cite only evidence and observation IDs given in this input. " +
			citation + " Add no paths or other fields. " + prose},
		{"exploring request", exploring.requestRules(), "\nUse only the provided input and what the codeye_ tools returned in this call. " +
			"No code execution, test runs, reproduction or external access: never claim any. " +
			"Source excerpts and read results show each line as \"<line>| <text>\"; the numbers are not part of the source. " +
			"Cite only evidence and observation IDs given in this input or returned by codeye_read_source; search results carry no evidence ID. " +
			citation + " A read's evidence ID covers the lines of its \"lines:\" header: cite within them, with a range for a code or test file, " +
			"by the ID alone for any other file. Add no paths or other fields. " + prose},
		{"repair", plain.repairRules(), "\nFormat repair: your previous output was rejected with the platform error codes in input.repair.output_errors; " +
			"input.repair.items names each rejected item by list, 1-based index and field, with the cited evidence_id when the fault is a citation. " +
			"Return the complete result again in the same contract, citing only IDs from this input and an excerpt of more than 80 lines only as \"<evidence id>:<start>-<end>\"."},
		{"exploring repair", exploring.repairRules(), "\nFormat repair: your previous output was rejected with the platform error codes in input.repair.output_errors; " +
			"input.repair.items names each rejected item by list, 1-based index and field, with the cited evidence_id when the fault is a citation. " +
			"Return the complete result again in the same contract, citing only IDs from this input or returned by codeye_read_source " +
			"and an excerpt or read of more than 80 lines only as \"<evidence id>:<start>-<end>\"."},
		{"verify repair", plain.verifyRepairText(), "\nFormat repair: your previous output for the candidates in input.repair.candidates was rejected with the listed platform error codes; " +
			"issues names each fault by field and, for a citation, the excerpt it cited. Return a verifications entry only for those candidates. " +
			"Cite an ID of input.repair.accepted_evidence_ids alone or with a range; cite an excerpt of input.repair.range_required_evidence only as " +
			"\"<evidence id>:<start>-<end>\" inside its start_line..end_line and at most 80 lines, for example the candidate's own cited range."},
		{"exploring verify repair", exploring.verifyRepairText(), "\nFormat repair: your previous output for the candidates in input.repair.candidates was rejected with the listed platform error codes; " +
			"issues names each fault by field and, for a citation, the excerpt it cited. Return a verifications entry only for those candidates. " +
			"Cite an ID of input.repair.accepted_evidence_ids or an evidence ID returned by codeye_read_source alone or with a range; " +
			"cite an excerpt of input.repair.range_required_evidence, and a read of more than 80 lines, only as " +
			"\"<evidence id>:<start>-<end>\" inside its lines and at most 80 lines, for example the candidate's own cited range."},
	} {
		if c.got != c.want {
			t.Errorf("%s rules\n got %q\nwant %q", c.name, c.got, c.want)
		}
	}
	// The verify contract differs only in its citation scope.
	if plain.verifyContractText() != verifyContract || !strings.Contains(verifyContract, " Cite only scope.excerpts IDs; for a long excerpt") {
		t.Error("verify contract changed for a task that does not explore")
	}
	want := strings.Replace(verifyContract, " Cite only scope.excerpts IDs; ", " Cite only scope.excerpts IDs or evidence IDs returned by codeye_read_source; ", 1)
	if got := exploring.verifyContractText(); got != want || got == verifyContract {
		t.Errorf("exploring verify contract %q", got)
	}
}

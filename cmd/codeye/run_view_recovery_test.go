package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/httpapi"
	"github.com/jihoon22-lee/CODEYE/internal/nodeproto"
	"github.com/jihoon22-lee/CODEYE/internal/storage/postgres"
)

// TC-698 (text): codeye run status and codeye status say how an acknowledged
// confirmation was verified, and what a weaker verification did not cover.
func TestRecoveryStateTextSaysHowTheNodeVerified(t *testing.T) {
	s := func(v string) *string { return &v }
	cases := []struct {
		verification string
		want         []string
	}{
		{nodeproto.VerifiedIdentityAndGroup, []string{"identity_and_group", "process groups are empty"}},
		{nodeproto.VerifiedIdentityWindowsJob, []string{"identity_windows_job", "job object were not checked"}},
		{nodeproto.VerifiedOperatorAsserted, []string{"operator_asserted", "the node did not verify it"}},
		{nodeproto.VerifiedAlreadyConfirmed, []string{"already_confirmed", "already closed"}},
	}
	for _, c := range cases {
		got := recoveryStateText(nodeproto.RecoveryAcknowledged, nil, s(c.verification), 0)
		for _, w := range c.want {
			if !strings.Contains(got, w) {
				t.Fatalf("%s: %q lacks %q", c.verification, got, w)
			}
		}
	}
	got := recoveryStateText(nodeproto.RecoveryUnverifiable, s(nodeproto.RecoveryIdentityMissing), nil, 0)
	if !strings.Contains(got, "process_identity_missing") || !strings.Contains(got, "--operator-checked") {
		t.Fatalf("unverifiable: %q", got)
	}
}

// TC-1179: codeye run status says why a recovery_required run waits: the
// node stopped answering, or it finished but could not confirm that a
// program it started had ended, with each note's task and meaning; an
// unconfirmed cleanup without notes says the reason was not recorded. The
// JSON form carries the same recovery object.
func TestRunStatusSaysWhyRecoveryIsRequired(t *testing.T) {
	attempt := domain.NewID()
	v := postgres.RunView{Run: postgres.Run{ID: domain.NewID(), ProjectID: domain.NewID(), Status: domain.RunRecoveryRequired},
		Recovery: &postgres.RunRecovery{AttemptID: attempt, Cause: postgres.RecoveryCauseCleanupUnconfirmed,
			CleanupNotes: []nodeproto.CleanupNote{{TaskKey: "review.verify.t002", Code: "escaped_descendant_alive"}, {Code: nodeproto.CleanupNoteJournalTorn}}}}
	var out bytes.Buffer
	printRunStatus(&out, v, "demo")
	for _, want := range []string{"recovery attempt " + attempt + ": the node reported the attempt's end but could not confirm",
		"task review.verify.t002: escaped_descendant_alive (a descendant that left the process group was still alive after the wait",
		"attempt: journal_torn (the node's journal had a torn tail"} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("missing %q in\n%s", want, out.String())
		}
	}
	raw, _ := json.Marshal(httpapi.RunDocument(v))
	if !strings.Contains(string(raw), `"recovery":{"attempt_id":"`+attempt+`","cause":"cleanup_unconfirmed","cleanup_notes":[{"task_key":"review.verify.t002","code":"escaped_descendant_alive"},{"code":"journal_torn"}]}`) {
		t.Fatalf("json %s", raw)
	}
	v.Recovery.CleanupNotes = nil
	out.Reset()
	printRunStatus(&out, v, "demo")
	if !strings.Contains(out.String(), "reason not recorded") {
		t.Fatalf("no notes:\n%s", out.String())
	}
	if raw, _ = json.Marshal(httpapi.RunDocument(v)); !strings.Contains(string(raw), `"cleanup_notes":[]`) {
		t.Fatalf("json without notes %s", raw)
	}
	v.Recovery = &postgres.RunRecovery{AttemptID: attempt, Cause: postgres.RecoveryCauseLeaseExpired}
	out.Reset()
	printRunStatus(&out, v, "demo")
	if !strings.Contains(out.String(), "the node stopped answering and the attempt's lease expired") || strings.Contains(out.String(), "reason not recorded") {
		t.Fatalf("lease expired:\n%s", out.String())
	}
	v.Recovery, v.Status = nil, domain.RunFailed
	if raw, _ = json.Marshal(httpapi.RunDocument(v)); strings.Contains(string(raw), `"recovery"`) {
		t.Fatalf("a run that does not wait carries recovery: %s", raw)
	}
}

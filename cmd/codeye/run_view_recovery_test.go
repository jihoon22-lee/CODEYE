package main

import (
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/nodeproto"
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

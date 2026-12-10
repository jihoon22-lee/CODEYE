package record

import "testing"

// Provider detail belongs to a call that ended for its provider; a call not
// sent for an earlier failure claims no request (A136).
func TestValidCallProvider(t *testing.T) {
	for _, tc := range []struct {
		name string
		c    Call
		want bool
	}{
		{"none", Call{Outcome: OutcomeAccepted}, true},
		{"unavailable with status and type", Call{Outcome: "model_unavailable", ProviderStatus: 530, ProviderError: "provider.internal", RequestDigest: "x", Version: "2.4.5"}, true},
		{"rate limited with status only", Call{Outcome: "model_rate_limited", ProviderStatus: 429}, true},
		{"auth with 1.x name", Call{Outcome: "model_auth_failed", ProviderError: "ProviderAuthError"}, true},
		{"not found", Call{Outcome: "model_not_found", ProviderStatus: 404}, true},
		{"accepted call with status", Call{Outcome: OutcomeAccepted, ProviderStatus: 530}, false},
		{"timeout with status", Call{Outcome: "model_timeout", ProviderStatus: 530}, false},
		{"status out of range", Call{Outcome: "model_unavailable", ProviderStatus: 1033}, false},
		{"malformed type", Call{Outcome: "model_unavailable", ProviderError: "<html>"}, false},
		{"well-formed type not in the list", Call{Outcome: "model_unavailable", ProviderError: "provider.network"}, false},
		{"other type", Call{Outcome: "model_unavailable", ProviderStatus: 502, ProviderError: "other"}, true},
		{"not sent", Call{Outcome: "model_unavailable", ProviderStatus: 530, ProviderEarlier: true}, true},
		{"not sent with a request", Call{Outcome: "model_unavailable", ProviderStatus: 530, ProviderEarlier: true, RequestDigest: "x"}, false},
		{"not sent with usage", Call{Outcome: "model_unavailable", ProviderEarlier: true, Usage: &Usage{}}, false},
		{"not sent with a request size", Call{Outcome: "model_unavailable", ProviderEarlier: true, RequestBytes: 1024}, false},
		{"not sent on an accepted call", Call{Outcome: OutcomeAccepted, ProviderEarlier: true}, false},
	} {
		if got := ValidCallProvider(tc.c); got != tc.want {
			t.Errorf("%s: %v", tc.name, got)
		}
	}
}

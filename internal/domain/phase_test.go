package domain

import "testing"

func TestPhaseResult(t *testing.T) {
	for _, tc := range []struct {
		in   []string
		want string
	}{
		{nil, ""}, {[]string{"not_applicable", "not_applicable"}, "not_applicable"},
		{[]string{"done", "not_applicable"}, "done"}, {[]string{"not_done", "done"}, "partial"},
		{[]string{"partial", "not_applicable"}, "partial"}, {[]string{"not_done", "not_applicable"}, "not_done"},
		{[]string{"partial", ""}, ""}, {[]string{"unknown", "done"}, ""},
	} {
		if got := PhaseResult(tc.in); got != tc.want {
			t.Errorf("%q: %q", tc.in, got)
		}
	}
}

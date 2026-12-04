package report

import (
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
)

// TC-831: the secrets section's model input state reads a review record
// that withheld files the secrets analyzer did not show it read as
// withheld, like one that withheld detected files; an unscreened record
// still wins.
func TestFilesNotSecretScannedReadAsWithheld(t *testing.T) {
	state := func(lims ...string) string {
		rec := &record.Record{Limitations: lims, Calls: []record.Call{{}}}
		c := sectionContext{
			keys:   []string{"review.code"},
			states: map[string]*taskState{"review.code": {reviewResult: &ReviewResult{Accepted: true, Record: rec}}},
		}
		return c.screen()
	}
	for _, tc := range []struct {
		lims []string
		want string
	}{
		{[]string{"files_not_secret_scanned_withheld"}, ScreenWithheld},
		{[]string{"secret_files_withheld"}, ScreenWithheld},
		{[]string{"files_not_secret_scanned_withheld", "model_input_not_secret_screened"}, ScreenNotScreened},
	} {
		if got := state(tc.lims...); got != tc.want {
			t.Errorf("%v: %s, want %s", tc.lims, got, tc.want)
		}
	}
	if got := state(); got == ScreenWithheld {
		t.Errorf("no limitation: %s", got)
	}
}

package reportsvc

import (
	"reflect"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/report"
	"github.com/jihoon22-lee/CODEYE/internal/storage/postgres"
)

// TC-1927: the builder is told which finding a person judged and until when,
// so the judgement stays with the problem when it goes on.
func TestAJudgementNamesItsFinding(t *testing.T) {
	folder, until := "app/", time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	got := reviewFact(postgres.FindingReview{ID: "r", ProjectID: "p", Fingerprint: "fp2:1", Version: 3, Disposition: "accepted_risk", Reason: "이번 분기에는 고치지 않는다",
		PathPrefix: &folder, ExpiresAt: &until, ActorID: "a", RunID: "run", ReportRevision: 2, FindingID: "problem_return-loan-late-fee"})
	want := report.ReviewFact{Fingerprint: "fp2:1", Version: 3, Disposition: "accepted_risk", PathPrefix: &folder, ExpiresAt: &until, FindingID: "problem_return-loan-late-fee"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

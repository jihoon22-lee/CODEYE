package report

import (
	"sort"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/skipbasis"
)

// Every reason and limitation code the product emits (the same scan as
// TestEmittedCodesHaveLabels) is decided for skipping an unchanged
// scheduled run (A97): allowed as repeatable with the same inputs, or
// denied. A new code fails here until someone decides; an unknown code is
// denied in the meantime (skipbasis.Repeatable).
func TestSkipBasisClassifiesEveryCode(t *testing.T) {
	denied := map[string]bool{}
	for _, c := range skipbasis.DeniedByDefault {
		if denied[c] {
			t.Errorf("%s is listed twice", c)
		}
		denied[c] = true
	}
	for c := range skipbasis.Denied {
		denied[c] = true
	}
	for c := range skipbasis.Allowed {
		if denied[c] {
			t.Errorf("%s is both allowed and denied", c)
		}
	}
	var undecided []string
	seen := map[string]bool{}
	for _, c := range scanEmittedCodes(t, "../worker", "../domain", "../nodeproto", ".") {
		if c.unit || seen[c.value] {
			continue
		}
		seen[c.value] = true
		if _, ok := skipbasis.Allowed[c.value]; !ok && !denied[c.value] {
			undecided = append(undecided, c.value+" ("+c.where+")")
		}
	}
	sort.Strings(undecided)
	if len(undecided) > 0 {
		t.Errorf("%d emitted codes are neither allowed nor denied in internal/skipbasis:\n%s", len(undecided), strings.Join(undecided, "\n"))
	}
	for _, c := range skipbasis.DeniedByDefault {
		if !seen[c] {
			t.Errorf("denied code %s is no longer emitted; drop it", c)
		}
	}
	// The report fields skipbasis reads keep the builder's words.
	for _, want := range []string{LimAIReviewNotPerformed, LimAIReviewPartial, LimRequiredTaskIncomplete, LimStaticAnalysisGap, LimStaticAnalysisNotPlanned} {
		if !skipbasis.Repeatable(want) {
			t.Errorf("%s is gated by the item checks and must stay allowed", want)
		}
	}
	for _, deny := range []string{LimArtifactRejected, LimArtifactMissing, LimReviewLineage, LimReviewVerificationIncomplete,
		LimTestExecutionUnverified, LimTestsNotPerformed, LimCleanupUncertain, LimResultManifestMissing, LimResultManifestRejected} {
		if skipbasis.Repeatable(deny) {
			t.Errorf("%s must not keep a partial report a basis", deny)
		}
	}
	if TestFailed != "failed" || TestPartial != "partial" || StatusPartial != "partial" || StatusCompleted != "completed" {
		t.Error("skipbasis.Report reads these words literally")
	}
}

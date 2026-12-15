package report

import (
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/severity"
)

// storedSentences are the sentences the builder itself writes into a stored
// report: the fixed texts of tool-derived findings, the default-severity
// reasons and the snapshot descriptions.
func storedSentences() []string {
	out := []string{
		textSeverityReason, textSeverityUnmapped, textCondition, textImpact, textRecommendation, textVerification,
		textLimitManual, textLimitStaticOnly, textEvidenceTool, textEvidenceCode,
		textToolSeverityReason, textToolCondition, textToolVerification, textToolEvidence,
		textRejectImpact, textRejectAction, textRejectVerification,
		textFormatImpact, textFormatAction, textFormatVerification, textFormatScope,
		sourceDescription("git_commit"), sourceDescription("stable_copy_best_effort"),
	}
	return append(out, severity.Reasons()...)
}

// Latin words a stored sentence may carry: tool, field and value names a
// reader looks up as they are.
var storedIdentifiers = map[string]bool{
	"go": true, "vet": true, "v1": true, "argv": true, "low": true, "validation": true, "unreviewed": true,
	"JSON": true, "pointer": true, "blob": true, "gofmt": true, "l": true, "Error": true, "Promise": true,
	"Git": true, "stable_copy_best_effort": true, "paths": true, "API": true,
	// Rule family names.
	"SQL": true, "unwrap": true, "panic": true, "assert": true, "nil": true,
	// The product's name for the model review (docs/REPORT.md#용어).
	"AI": true,
}

var latinWord = regexp.MustCompile(`[A-Za-z][A-Za-z0-9_]*`)

// The sentences the builder writes are in 합니다체 like the rest of the report
// (docs/REPORT.md#문체) and carry no English words except names; the code-free
// export keeps them, and keeps the plain-style sentences of revisions that
// earlier builders stored.
func TestStoredSentencesArePolite(t *testing.T) {
	for _, s := range storedSentences() {
		if words := plainSentences(s); len(words) > 0 {
			t.Errorf("stored sentence ends in the plain style (%s): %q", strings.Join(words, ", "), s)
		}
		for _, w := range latinWord.FindAllString(strings.ReplaceAll(s, "go-vet-v1", ""), -1) {
			if !storedIdentifiers[w] {
				t.Errorf("stored sentence mixes in the English word %q: %q", w, s)
			}
		}
		if !strings.HasSuffix(s, ".") && !strings.HasSuffix(s, ").") {
			t.Errorf("stored sentence is not a full sentence: %q", s)
		}
		for _, claim := range ForbiddenClaims {
			if strings.Contains(s, claim) {
				t.Errorf("stored sentence makes the claim %q: %q", claim, s)
			}
		}
	}
	// The snapshot descriptions are inputs, which the code-free export keeps
	// as they are; the finding sentences pass its template check.
	descriptions := []string{sourceDescription("git_commit"), sourceDescription("stable_copy_best_effort")}
	for _, s := range storedSentences() {
		if !slices.Contains(descriptions, s) && safeText(s) != s {
			t.Errorf("the code-free export drops %q", s)
		}
	}
	legacy := append(slices.Clone(legacyTemplates), severity.LegacyReasons()...)
	// Every current sentence but the two snapshot descriptions and the
	// tool-grade severity reasons (newer than the plain style) has its
	// legacy form.
	if want := len(storedSentences()) - 2 - len(severity.GradeCappedReasons()); len(legacy) != want {
		t.Fatalf("%d legacy sentences for %d current ones", len(legacy), want)
	}
	for _, s := range legacy {
		if safeText(s) != s {
			t.Errorf("the code-free export of an earlier revision drops %q", s)
		}
		if slices.Contains(storedSentences(), s) {
			t.Errorf("legacy sentence %q is still current", s)
		}
	}
	// Builders 29 through 36 wrote the polite sentences before the plain
	// short wording (docs/DECISIONS.md A164): the changed finding templates
	// and every severity reason. Their revisions keep them in a code-free
	// export too.
	earlier := append(slices.Clone(earlierTemplates), severity.EarlierReasons()...)
	if want := len(severity.Reasons()); len(severity.EarlierReasons()) != want {
		t.Fatalf("%d earlier severity reasons for %d current ones", len(severity.EarlierReasons()), want)
	}
	for _, s := range earlier {
		if safeText(s) != s {
			t.Errorf("the code-free export of an earlier revision drops %q", s)
		}
		if slices.Contains(storedSentences(), s) {
			t.Errorf("earlier sentence %q is still current", s)
		}
		if words := plainSentences(s); len(words) > 0 {
			t.Errorf("earlier sentence %q is not in the polite style", s)
		}
	}
}

package report

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/guide"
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
	// Every string constant of the worker with this prefix is a reason or a
	// limitation, so the scan must see it (declare it under a reason or
	// limitation name, as opencode.ReasonSessionLost is).
	for _, c := range familyConstants(t, "../worker", "session_") {
		if !seen[c.value] {
			undecided = append(undecided, c.value+" ("+c.where+", not seen by the scan)")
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
	for c := range skipbasis.Denied {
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
	for _, deny := range []string{LimArtifactRejected, LimArtifactMissing, LimReviewRecordsNotRead, LimReviewVerificationIncomplete,
		LimTestExecutionUnverified, LimTestsNotPerformed, LimCleanupUncertain, LimResultManifestMissing, LimResultManifestRejected} {
		if skipbasis.Repeatable(deny) {
			t.Errorf("%s must not keep a partial report a basis", deny)
		}
	}
	if TestFailed != "failed" || TestPartial != "partial" || StatusPartial != "partial" || StatusCompleted != "completed" ||
		StageDone != "done" || StagePartial != "partial" || StageNotDone != "not_done" || StageNotApplicable != "not_applicable" || guide.WhyModel != "stage_reported" || guide.WhyOverLimit != "stage_over_limit" || guide.WhyNotRun != "stage_tests_not_run" {
		t.Error("skipbasis.Report reads these words literally")
	}
}

// familyConstants are the string constants under dirs (outside tests) whose
// value starts with one of prefixes.
func familyConstants(t *testing.T, dir string, prefixes ...string) []emittedCode {
	t.Helper()
	var out []emittedCode
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		set := token.NewFileSet()
		file, err := parser.ParseFile(set, path, nil, 0)
		if err != nil {
			return err
		}
		for _, decl := range file.Decls {
			g, ok := decl.(*ast.GenDecl)
			if !ok || g.Tok != token.CONST {
				continue
			}
			for _, spec := range g.Specs {
				for _, value := range spec.(*ast.ValueSpec).Values {
					lit, ok := value.(*ast.BasicLit)
					if !ok || lit.Kind != token.STRING {
						continue
					}
					v, err := strconv.Unquote(lit.Value)
					if err == nil && hasPrefixIn(v, prefixes) && codeShape.MatchString(v) {
						out = append(out, emittedCode{v, false, filepath.ToSlash(path) + ":" + strconv.Itoa(set.Position(lit.Pos()).Line)})
					}
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

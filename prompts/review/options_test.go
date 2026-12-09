package reviewpack

import (
	"slices"
	"strings"
	"testing"
)

// paragraphs are the blank-line separated paragraphs of an instruction file
// after its title.
func paragraphs(t *testing.T, name string) []string {
	t.Helper()
	b, err := files.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, p := range strings.Split(strings.TrimSpace(string(b)), "\n\n") {
		if !strings.HasPrefix(p, "# ") {
			out = append(out, p)
		}
	}
	return out
}

// TC-857: the split investigation's two instruction files keep every rule of
// investigate.md word for word, each in the half it applies to: the defect
// file keeps everything investigate.md says about finding defects (the
// shipped-code rule, tracing, candidates, paired variables, strengths, direct
// calls, the candidate output) and the contract file every comparison and
// probe rule with the comparison output; investigate.md
// itself is unchanged, so a request without the option is the one before it.
// The second defect exchange's file keeps every defect-finding rule as well,
// strengths aside (its output has none).
func TestSplitInvestigationKeepsEveryRule(t *testing.T) {
	whole := paragraphs(t, "investigate.md")
	defects := paragraphs(t, DefectsFile)
	contracts := paragraphs(t, ContractsFile)
	perspectives := paragraphs(t, PerspectivesFile)
	contains := func(list []string, p string) bool {
		return slices.ContainsFunc(list, func(x string) bool { return strings.Contains(x, p) })
	}
	defectRules := []string{"검토의 대상은 배포되는 코드다", "진입점에서 결과까지 추적한다", "코드 발췌는 대개 파일 전체나 선언 단위다", "짝으로 설정한 변수나 분기", "강점에는 구현이 지키는", "`scope.direct_calls`가 있으면", "`candidates`는 비어도"}
	contractRules := []string{"전체 조사에서 계약마다 각각 판정한다", "- 일치(`match`)", "`scope.direct_calls`가 있으면", "`navigation_candidates`에서", "`scope.workflow_routes`가 있으면", "전체 조사(`scope.whole_run`", "`contract_comparisons`는 계약마다"}
	for _, p := range whole {
		inDefects, inContracts := contains(defects, p), contains(contracts, p)
		if !inDefects && !inContracts {
			t.Errorf("a rule of investigate.md is in neither half: %.60s", p)
		}
		for _, r := range defectRules {
			if strings.HasPrefix(p, r) && !inDefects {
				t.Errorf("the defect file lost a defect rule: %.60s", p)
			}
			if strings.HasPrefix(p, r) && r != "강점에는 구현이 지키는" && !contains(perspectives, p) {
				t.Errorf("the perspectives file lost a defect rule: %.60s", p)
			}
		}
		for _, r := range contractRules {
			if strings.HasPrefix(p, r) && !inContracts {
				t.Errorf("the contract file lost a comparison rule: %.60s", p)
			}
		}
	}
	for _, r := range contractRules[:2] {
		if contains(defects, r) || contains(perspectives, r) {
			t.Errorf("a defect file asks for comparisons: %s", r)
		}
	}
	if contains(perspectives, "강점에는 구현이 지키는") {
		t.Error("the perspectives file asks for strengths its output cannot carry")
	}
	for _, f := range []string{DefectsFile, ContractsFile, PerspectivesFile} {
		sel, err := ForInvestigation(f, []string{"go"})
		if err != nil || !slices.Contains(sel.Files, f) || slices.Contains(sel.Files, "investigate.md") {
			t.Fatalf("%s: %+v %v", f, sel.Files, err)
		}
	}
}

// TC-857: the option instructions are selected only through the option
// functions, a replaced or attached file changes the digest and the files,
// and taking an attached file off gives the selection back byte for byte.
func TestOptionInstructionsAttachAndDetach(t *testing.T) {
	base, err := For("investigate", []string{"go"})
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range OptionFiles {
		if slices.Contains(base.Files, f) || strings.Contains(base.Text, strings.TrimSpace(string(must(files.ReadFile(f))))) {
			t.Fatalf("the default selection holds %s", f)
		}
	}
	split, err := ReplaceInvestigation(base, DefectsFile)
	if err != nil || split.Digest == base.Digest || !slices.Contains(split.Files, DefectsFile) || slices.Contains(split.Files, "investigate.md") || strings.Contains(split.Text, "`navigation_candidates`") {
		t.Fatalf("replace: %+v %v", split.Files, err)
	}
	back, err := ReplaceInvestigation(split, "investigate.md")
	if err != nil || back.Digest != base.Digest || back.Text != base.Text || !slices.Equal(back.Files, base.Files) {
		t.Fatal("replacing the role file back does not give the selection")
	}
	for _, f := range []string{MapFile, LeadsConditionsFile, ContractComparisonFile} {
		with, err := WithOption(base, f)
		if err != nil || with.Digest == base.Digest || !slices.Contains(with.Files, f) || !strings.HasPrefix(with.Text, base.Text) {
			t.Fatalf("%s: %v", f, err)
		}
		again, err := WithOption(with, f)
		if err != nil || again.Digest != with.Digest || again.Text != with.Text {
			t.Fatalf("%s attached twice", f)
		}
		without, err := WithoutOption(with, f)
		if err != nil || without.Digest != base.Digest || without.Text != base.Text || !slices.Equal(without.Files, base.Files) {
			t.Fatalf("%s: detaching does not give the selection back", f)
		}
	}
	if _, err := WithOption(base, DefectsFile); err == nil {
		t.Fatal("a role file attached as an option")
	}
	if _, err := ForInvestigation("investigate.md", nil); err == nil {
		t.Fatal("ForInvestigation accepted the default role file")
	}
}

func must(b []byte, err error) []byte {
	if err != nil {
		panic(err)
	}
	return b
}

// The perspectives instruction takes its perspectives from the roadmap's
// four and the domain table only, and says an empty answer is valid.
func TestPerspectivesInstruction(t *testing.T) {
	text := string(must(files.ReadFile(PerspectivesFile)))
	for _, want := range []string{"오류 처리", "자원 수명", "동시성", "경계", "already_reported", "빈 `candidates` 목록이 정상적인 답",
		"5분의 2", "`lines`", "`files`", "기준에 들지 않는다"} {
		if !strings.Contains(text, want) {
			t.Fatalf("perspectives instruction lacks %q", want)
		}
	}
}

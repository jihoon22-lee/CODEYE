package report

import (
	"regexp"
	"strings"
	"testing"
)

// The names a reader sees (docs/REPORT.md#용어): one name per thing across the web, the
// exports and the PR comment. The names that were replaced must not come back in the
// rendered example reports, and the current ones must be there (TC-1253: the AI
// judgements, the judgement, the conclusion and "먼저 확인할 항목" by their plain names).
var (
	retiredNames = []string{"코드 분석(모델 검토)", "모델 검토", "모델 조사", "구조·중복 지표", "환경 분석", "문서 분석", "분석기 실행", "소스 사본 준비",
		"근거 있음", "미검증", "반증됨", "품질 판정", "사람 판정", "조치 항목", "원시 도구 관찰",
		// TC-1396: the wording that explained or negated instead of naming.
		"부차 경로", "반증 검토", "결함 아님", "0건 통과 아님", "0건은 통과가 아님", "계획 미확정", "세부 단계 미기록", "주요 코드 조치", "모델에 보낸 파일"}
	currentNames = []string{"AI 코드 검토", "AI 코드 검토 범위", "구조·중복", "비밀정보", "분석 공백", "정적 분석", "문제 의심", "문제 아님", "먼저 확인할 항목", "참고"}
)

func TestExampleReportsUseTheCurrentNames(t *testing.T) {
	for _, path := range []string{"../../examples/report.json", "../../examples/report-slices.json"} {
		r := storedExample(t, path)
		html, err := RenderHTML(r, "sha", Korean)
		if err != nil {
			t.Fatal(err)
		}
		for format, out := range map[string]string{"markdown": string(RenderMarkdown(r, "sha", Korean)), "html": string(html)} {
			for _, old := range retiredNames {
				if strings.Contains(out, old) {
					t.Errorf("%s %s still says %q", path, format, old)
				}
			}
			for _, name := range currentNames {
				if !strings.Contains(out, name) {
					t.Errorf("%s %s does not say %q", path, format, name)
				}
			}
		}
	}
}

func TestSectionNamesFollowTheGlossary(t *testing.T) {
	want := map[string]string{
		"section.overview": "종합", "section.environment": "환경", "section.documents": "문서",
		"section.static_analysis": "정적 분석", "section.metrics": "구조·중복", "section.secrets": "비밀정보",
		"section.code_review": "AI 코드 검토", "section.gaps": "분석 공백",
		"reading.code_outcome": "AI 코드 검토", "reading.model_scope_label": "AI 코드 검토 범위",
	}
	for key, name := range want {
		if got := Korean.Label(key); got != name {
			t.Errorf("%s = %q, want %q", key, got, name)
		}
	}
}

// plainEnding flags a sentence that ends in the plain style (했다, 있다, 이다…) instead of
// 합니다체. Labels end in a noun or in 음/함/됨 and pass; "니다" is the polite ending.
var plainEnding = regexp.MustCompile(`[가-힣]*[가-힣]다(?:[.!?]|$|\s*[()])`)

func plainSentences(text string) []string {
	var out []string
	for _, m := range plainEnding.FindAllString(text, -1) {
		word := strings.TrimRight(m, ".!?() ")
		if !strings.HasSuffix(word, "니다") {
			out = append(out, word)
		}
	}
	return out
}

// Every sentence the renderers write themselves is in 합니다체 (docs/REPORT.md#문체). Text
// that came from the model or a tool is data and is not in these tables.
func TestReaderTextIsPolite(t *testing.T) {
	tables := map[string]map[string]string{"labels": Korean.Labels, "codes": Korean.Codes, "model_reasons": Korean.ModelReasons, "units": Korean.Units, "upstream": Korean.Upstream}
	for name, table := range tables {
		for key, text := range table {
			if words := plainSentences(text); len(words) > 0 {
				t.Errorf("%s.%s ends in the plain style (%s): %q", name, key, strings.Join(words, ", "), text)
			}
		}
	}
	for i, line := range Korean.GuideLines {
		if words := plainSentences(line); len(words) > 0 {
			t.Errorf("reading guide line %d ends in the plain style: %q", i, line)
		}
	}
	// The detector itself: plain endings are caught, polite endings and labels are not.
	for _, plain := range []string{"검사했다.", "결과가 없다", "범위이다.", "확인한다(참고)"} {
		if len(plainSentences(plain)) == 0 {
			t.Errorf("not flagged: %q", plain)
		}
	}
	for _, fine := range []string{"검사했습니다.", "결과가 없음", "기다리다 끝난 작업", "다른 경로", "예산보다 긴 줄", "다시 시도하세요."} {
		if words := plainSentences(fine); len(words) > 0 {
			t.Errorf("flagged %q: %v", fine, words)
		}
	}
}

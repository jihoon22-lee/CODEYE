package report

// Labels of the fix request of one finding (fix_request.go) and of its
// pull-request line comment (review_comment.go): noun labels and
// fixed sentences; the finding's own stored text follows them unchanged.
func init() {
	for k, v := range map[string]string{
		"fix.heading":                   "# 수정 요청: %s",
		"fix.intro":                     "CODEYE 분석 보고서의 발견 하나를 옮긴 글입니다. 보고서에 적힌 내용만 담았습니다.",
		"fix.source":                    "## 출처",
		"fix.project":                   "프로젝트",
		"fix.report":                    "보고서",
		"fix.report_value":              "실행 %s · 리비전 %d",
		"fix.finding":                   "발견 ID",
		"fix.link":                      "링크",
		"fix.snapshot":                  "고정 입력(스냅샷)",
		"fix.commit":                    "커밋",
		"fix.where":                     "## 위치",
		"fix.status":                    "## AI 판단",
		"fix.validation":                "AI 판단",
		"fix.origin":                    "출처 구분",
		"fix.origin.tool":               "도구 진단",
		"fix.origin.model":              "AI 후보",
		"fix.meaning.unreviewed":        "AI가 판단하지 않음",
		"fix.meaning.inconclusive":      "AI가 판단을 보류함",
		"fix.meaning.supported":         "AI가 근거 코드를 들어 문제로 봄",
		"fix.meaning.reproduced":        "실행해서 재현함",
		"fix.meaning.refuted":           "AI가 반대 근거를 찾음",
		"fix.severity":                  "심각도",
		"fix.disposition":               "판정",
		"fix.disposition_value":         "게시 때 %s",
		"fix.disposition_current":       "게시 때 %s · 현재 %s",
		"fix.problem":                   "## 문제",
		"fix.impact":                    "영향",
		"fix.conditions":                "## 발생 조건",
		"fix.condition.verified":        "발생 조건",
		"fix.condition.assumed":         "발생 조건(가정)",
		"fix.condition.other":           "발생 조건",
		"fix.evidence":                  "## 근거 코드",
		"fix.claim.observed":            "관찰",
		"fix.claim.inferred":            "추론",
		"fix.claim.other":               "주장",
		"fix.counter":                   "반대 근거",
		"fix.limits":                    "## 한계",
		"fix.recommendation":            "## 개선 방향",
		"fix.verification":              "## 고친 뒤 확인할 것",
		"fix.issue_title":               "[CODEYE] %s",
		"review_comment.recommendation": "개선 방향",
		"review_comment.link":           "CODEYE 보고서에서 이 발견 보기",
		"review_comment.secret_title":   "비밀값 탐지와 관련된 발견",
		"review_comment.secret":         "비밀값 탐지와 관련된 발견이라 이 댓글에는 제목과 서술을 싣지 않습니다. 보고서에서 확인하세요.",
		"review_comment.footer":         "CODEYE AI 코드 검토가 남긴 댓글입니다.",
		"fix.issue_cut":                 "(GitHub 이슈 본문 길이 제한으로 나머지를 생략했습니다. 전체 글은 CODEYE의 발견 링크에서 볼 수 있습니다.)",
	} {
		Korean.Labels[k] = v
	}
}

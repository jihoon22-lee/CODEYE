package report

// Labels of the analysis, the first part of a stages run's report
// (render_analysis.go).
func init() {
	for k, v := range map[string]string{
		// The titles of the guide's stages (prompts/guide/stages.json), for a
		// stage whose record is missing.
		"analysis.stage.environment":     "환경 파악",
		"analysis.stage.documents":       "문서 읽기",
		"analysis.stage.build":           "빌드·실행 준비",
		"analysis.stage.static_analysis": "정적 분석",
		"analysis.stage.structure":       "구조 분석",
		"analysis.stage.checklist":       "점검 목록 작성",
		"analysis.stage.test":            "테스트",
		"analysis.stage.code_review":     "코드 검토",
		"analysis.stage.conformance":     "구현 확인",
		"analysis.stage.app":             "앱 실행·QA",
		"analysis.stage.load":            "부하 테스트",
		"analysis.stage.recheck":         "문제 재확인",
		"analysis.stage.summary":         "종합",
	} {
		Korean.Labels[k] = v
	}
}

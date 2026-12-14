package report

// Labels of the saved HTML page only (render_export_layout.go): the result in
// numbers, the list of every finding and the folded reading guidance.
func init() {
	for k, v := range map[string]string{
		"keyfacts.label":              "결과 요약",
		"keyfacts.findings":           "발견",
		"keyfacts.severity_other":     "심각도 미상",
		"keyfacts.index":              "발견 %d건",
		"keyfacts.index_refuted":      " · 문제 아님 %d건",
		"keyfacts.index_default":      "기본 목록 %d건",
		"keyfacts.index_default_rows": "기본 목록 %d건 · 같은 진단을 묶어 %d줄",
		"keyfacts.index_places":       "같은 진단 %d곳",
		"keyfacts.index_reference":    "참고 %d건",
		"keyfacts.index_measures":     "구조·중복 측정값(기본 목록 %d건, 참고 %d건)은 구조·중복 절에 있습니다.",
		"keyfacts.index_judged":       "판정한 항목 %d건",
		"keyfacts.reference_reason":   "%s %d건",
		"keyfacts.producer_tool":      "도구",
		"keyfacts.producer_model":     "AI 코드 검토",
		"actions.coverage_count":      "%d건",
		"export.reading_guide":        "읽는 법 · 문단 %d개",
		"export.section_guide":        "이 절을 읽는 법 · 문단 %d개",
	} {
		Korean.Labels[k] = v
	}
}

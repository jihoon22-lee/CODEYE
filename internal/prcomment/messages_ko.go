package prcomment

// Korean strings of the pull-request comment. A key without text is shown
// as is.
var messages = map[string]string{
	"title":                   "CODEYE 분석 결과",
	"no_report":               "head %s의 분석에 아직 보고서가 없습니다.",
	"status":                  "상태: %s · 결론: %s",
	"head":                    "분석한 head: %s (base %s)",
	"head_moved":              "이 분석 뒤 pull request의 head가 %s(으)로 바뀌었습니다. 새 커밋은 이 결과에 없습니다.",
	"files":                   "변경 파일 %d개 중 %d개를 AI에 보냈습니다.",
	"files_no_model":          "AI 검토를 하지 않아 변경 파일 %d개는 정적 분석만 거쳤습니다.",
	"files_removed":           "삭제된 파일 %d개는 검토하지 않았습니다.",
	"basis_mixed":             "GitHub이 파일 %d개의 변경 줄을 주지 않아 그 파일은 파일 단위로 셌습니다.",
	"basis_files":             "GitHub이 변경 줄을 주지 않아 변경 파일 단위로 셌습니다.",
	"findings":                "변경 부분의 주요 발견",
	"diagnostics":             "변경 부분의 도구 진단",
	"rest":                    "그 밖에 변경 부분에 발견 %d건, 도구 진단 %d건이 있고, 변경 밖(기존 코드)에 발견 %d건, 도구 진단 %d건이 있습니다.",
	"none_in_changes":         "변경 부분에서는 발견도 도구 진단도 나오지 않았습니다.",
	"none_in_changes_partial": "분석한 범위의 변경 부분에서는 발견도 도구 진단도 나오지 않았습니다.",
	"elsewhere":               "변경 밖(기존 코드)에는 발견 %d건, 도구 진단 %d건이 있습니다.",
	"gaps":                    "분석 공백",
	"gaps_more":               "그 밖의 공백 %d종",
	"footer":                  "변경 파일을 먼저 검토했습니다.",
	"report_sentence":         "자세한 내용은 CODEYE 보고서에 있습니다.",
	"report_link":             "자세한 내용은 [CODEYE 보고서](%s)에 있습니다.",
	"omitted":                 "댓글에서 생략한 발견은 %d건입니다.",
	"cut":                     "(길이 제한으로 줄였습니다.)",
	"finding_link":            "보고서에서 보기",
	"direct":                  "AI 코드 검토가 찾은 문제 %d건: 문제 의심 %d · 참고(다시 확인: 문제 아님 %d · 판단 보류 %d · 다시 확인 못 함 %d)",
	"direct_listed":           "AI 코드 검토가 찾은 문제 %d건: 문제 의심 %d · 다시 확인 못 함 %d · 참고(다시 확인: 문제 아님 %d · 판단 보류 %d)",
	"static_recheck":          "먼저 보일 정적 분석 결과 %d건을 다시 확인함: 문제 의심 %d · 참고(다시 확인: 문제 아님 %d · 판단 보류 %d) · 다시 확인 못 함 %d",
	"recheck":                 "%s (확인 %d번 중 %d번 답함)",
	"on_lines":                "변경 줄에 댓글",
	// The repository settings file (docs/DECISIONS.md A114).
	"settings_applied":     "기준 커밋 %s의 저장소 설정 파일(.codeye.yml)을 적용했습니다. 변경 파일 %d개를 분석에서 뺐고, 도구 진단 %d건을 보고서에서 뺐습니다.",
	"settings_unavailable": "기준 커밋 %s의 저장소 설정 파일을 읽지 못해 설정 없이 분석했습니다.",
	"settings_changed":     "이 pull request는 저장소 설정 파일(.codeye.yml)을 바꿉니다. 이번 분석은 기준 커밋의 설정을 썼고, 바뀐 설정은 병합한 뒤의 분석부터 적용됩니다.",
	// The line comments (inline.go) and what the result comment says of them.
	"review_body":       "CODEYE AI 코드 검토가 먼저 확인할 항목 %d건을 변경 줄에 남겼습니다. 전체 결과는 이 pull request의 CODEYE 분석 결과 댓글과 보고서에 있습니다.",
	"review_footer":     "AI 판단입니다.",
	"inline_posted":     "변경 줄 댓글: 먼저 확인할 항목 %d건에 변경 줄 댓글이 있습니다(이번 분석 %d건, 이전 분석 %d건).",
	"inline_already":    "한 발견에는 pull request마다 댓글을 한 번만 답니다. 이전 분석에서 단 댓글은 줄이 옮겨져도 다시 달지 않으므로 이전 커밋의 줄에 있을 수 있습니다.",
	"inline_failed":     "먼저 확인할 항목 %d건은 변경 줄 댓글을 남기지 못했습니다(%s).",
	"inline_skipped":    "변경 줄 댓글을 남기지 않았습니다(%s).",
	"inline_pending":    "변경 줄 댓글은 아직 남기는 중입니다(%s). 다음 시도가 이 줄을 고칩니다.",
	"inline_rest":       "%s은(는) 이 댓글과 보고서에서 확인합니다.",
	"inline_outside":    "변경 줄 밖이거나 위치를 정할 수 없는 먼저 확인할 항목 %d건",
	"inline_over_limit": "한 번에 남기는 상한 %d건을 넘은 %d건",
	// The result of an analysis by stages (staged.go).
	"staged.status":               "상태: %s",
	"staged.files":                "바뀐 파일 %d개(추가 %d줄, 삭제 %d줄)와 관련된 것만 분석했습니다.",
	"staged.whole_files":          "바뀐 줄을 계산하지 못해 바뀐 파일 %d개 전체를 변경으로 보았습니다.",
	"staged.not_recorded":         "단계가 남긴 기록이 없습니다.",
	"staged.folded":               "(그중 %d개는 드물거나 지금은 생기지 않는다)",
	"staged.outside":              "이 PR의 변경 밖에서 찾은 문제 %d건은 보고서에 따로 있습니다.",
	"staged.tools_unread":         "정적 분석 도구가 찾은 것 %d건은 모델이 읽지 못해 위의 수에 없습니다. 보고서에서 봅니다.",
	"staged.not_done":             "못 한 단계",
	"staged.unblock":              "할 일: %s",
	"staged.not_applicable":       "이 변경에서 볼 것이 없던 단계: %s",
	"staged.review_body":          "CODEYE가 다시 확인한 문제 %d건을 변경 줄에 남겼습니다. 전체 결과는 이 pull request의 CODEYE 분석 결과 댓글과 보고서에 있습니다.",
	"staged.inline_posted":        "변경 줄 댓글: 확인된 문제 %d건에 변경 줄 댓글이 있습니다(이번 분석 %d건, 이전 분석 %d건).",
	"staged.inline_already":       "한 문제에는 pull request마다 댓글을 한 번만 답니다. 이전 분석에서 단 댓글은 줄이 옮겨져도 다시 달지 않으므로 이전 커밋의 줄에 있을 수 있습니다.",
	"staged.inline_failed":        "확인된 문제 %d건은 변경 줄 댓글을 남기지 못했습니다(%s).",
	"staged.inline_outside":       "변경 줄에 위치가 없는 확인된 문제 %d건",
	"staged.not_found_again":      "이전 분석이 단 변경 줄 댓글 가운데 %d건은 그 뒤에 줄이 바뀌었고, 이번 분석에서 같은 문제가 나오지 않았습니다. 고쳐졌다면 대화를 닫아도 됩니다:",
	"staged.not_found_again_rest": "외 %d건",
}

// inlineReasons are the line-comment reasons in words; any other is shown
// as its code.
var inlineReasons = map[string]string{
	InlineReasonHeadMoved:              "분석 뒤 pull request의 head가 바뀌어 변경 줄의 위치를 맞출 수 없음",
	InlineReasonReviewForbidden:        "플랫폼 GitHub 계정에 pull request 검토를 쓸 권한이 없음",
	InlineReasonReviewRejected:         "GitHub가 그 줄의 댓글을 받지 않음",
	InlineReasonOutcomeUnknown:         "GitHub의 응답을 받지 못해 게시 여부를 모름. 다음 분석이 먼저 확인함",
	InlineReasonSentElsewhere:          "같은 pull request의 다른 분석이 같은 발견의 줄 댓글을 보내는 중",
	InlineReasonCommentUnavailable:     "보고서에서 이 발견의 줄 댓글 글을 만들 수 없음",
	"classic_scope_missing":            "플랫폼 토큰에 저장소 쓰기 scope가 없음",
	"repository_archived":              "보관된 저장소",
	"installation_excludes_repository": "GitHub App 설치에 이 저장소가 없음",
	"github_unauthorized":              "GitHub가 플랫폼 인증정보를 거부함",
	"github_forbidden":                 "GitHub가 요청을 거부함",
	"github_not_found":                 "pull request를 찾을 수 없음",
	"github_rate_limited":              "GitHub API 사용 한도 초과",
	"github_unavailable":               "GitHub에 연결하지 못함",
	"github_response_invalid":          "GitHub의 응답을 이해하지 못함",
	"github_body_too_large":            "GitHub가 댓글 내용이 너무 길다고 거부함",
	"token_refused":                    "GitHub가 플랫폼 인증정보를 거부함",
	"no_credential":                    "이 GitHub 호스트의 플랫폼 인증정보가 없음",
	ReasonStore:                        "CODEYE 데이터베이스를 쓸 수 없음",
}

var severities = map[string]string{
	"critical": "매우 높음",
	"high":     "높음",
	"medium":   "보통",
	"low":      "낮음",
	"info":     "정보",
}

func msg(k string) string {
	if t, ok := messages[k]; ok {
		return t
	}
	return k
}

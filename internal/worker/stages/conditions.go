package stages

import (
	"net/http"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/report"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/pack"
	"github.com/jihoon22-lee/CODEYE/internal/worker/opencode"
	"github.com/jihoon22-lee/CODEYE/internal/worker/space"
)

// Reason codes of a stage whose work the platform could not hold.
const (
	// ReasonTimeUsed: the analysis's time limit was reached before the stage.
	ReasonTimeUsed = "stage_time_used"
	// ReasonReviewWindow: the remaining time is for downstream work.
	ReasonReviewWindow = "stage_review_time_reserved"
	// ReasonQAWindow: this check has no time left before the next work.
	ReasonQAWindow  = "stage_qa_time_reserved"
	ReasonWorkQueue = "stage_work_unavailable"
	// ReasonWorkspace: the stages' own working copy could not be made.
	ReasonWorkspace = "stage_workspace_unavailable"
	// ReasonStopped: an earlier stage left a process or a directory whose
	// cleanup could not be confirmed.
	ReasonStopped = "stage_not_started_after_recovery"
	// ReasonUnfinished: the conversation ended, twice followed up, without
	// ending the stage.
	ReasonUnfinished = "stage_conversation_unfinished"
	// ReasonTimeout: the conversation's time limit was reached.
	ReasonTimeout = "stage_conversation_timeout"
	// ReasonRequestRefused: the model's server refused the request itself,
	// the same one each time it was asked.
	ReasonRequestRefused = "model_request_refused"
	// ReasonBuildFailed: the app did not start in the build stage.
	ReasonBuildFailed = "stage_app_not_started"
	// ReasonNothingGiven: the stage before left nothing to work through.
	ReasonNothingGiven = "stage_nothing_handed_over"
	// ReasonNotApplicable: the environment stage said the stage does not
	// concern the project.
	ReasonNotApplicable = "stage_does_not_apply"
	// ReasonListUnchanged: no file changed since an analysis went through
	// the saved checklist, so the stage takes it as it is.
	ReasonListUnchanged = "stage_checklist_unchanged"
	// ReasonDocumentsUnchanged: the last analysis read all the documents and
	// none of them has to be read again, so the stage takes them and their
	// promises as they are.
	ReasonDocumentsUnchanged = "stage_documents_unchanged"
	// ReasonProblemsUnchanged: no problem was found and those of the last
	// analysis need not be argued again, so they keep their verdicts.
	ReasonProblemsUnchanged = "stage_problems_unchanged"
	// ReasonListForChange: the checklist of a pull request is the saved items
	// the change concerns; the platform chose them.
	ReasonListForChange = "stage_checklist_from_change"
	// ReasonOutsideChange: a pull request changes nothing the stage looks at.
	ReasonOutsideChange = "stage_outside_change"
)

// condition is why a stage was not done and what would allow it, in the
// words of the report.
type condition struct {
	Code    string
	Reason  string
	Unblock string
	Status  domain.TaskStatus
}

const (
	unblockModel  = "관리자가 설정의 모델 연결을 확인하고 연결 점검을 통과시킨 다음 다시 분석한다"
	unblockSpace  = "Linux 일반 계정이 이름공간을 만들 수 있는 컴퓨터에서 분석하거나, 이 컴퓨터의 관리자가 이름공간 생성을 허용한 다음 다시 분석한다"
	unblockAgain  = "다시 분석한다"
	unblockSwitch = "프로젝트 설정에서 \"저장소의 빌드 스크립트 실행\"을 켜고 다시 분석한다"
)

// conditions words each code. Status is the task status of a stage no
// conversation was held for (docs/EXECUTION.md#분석-단계-실행).
var conditions = map[string]condition{
	domain.ReasonModelSourceNotApproved: {Reason: "이 프로젝트는 소스를 모델에 보내지 않도록 설정되어 있다", Status: domain.TaskSkippedPolicy,
		Unblock: "프로젝트 설정에서 \"소스를 모델에 보냄\"을 켜고 다시 분석한다"},
	domain.ReasonModelReviewNotOffered: {Reason: "관리자가 다른 사용자의 모델 사용을 허용하지 않았다", Status: domain.TaskSkippedPolicy,
		Unblock: "관리자에게 모델 사용을 허용해 달라고 한 다음 다시 분석한다"},
	opencode.ReasonNotConfigured: {Reason: "모델이 설정되어 있지 않다", Status: domain.TaskUnsupported,
		Unblock: "관리자가 설정에서 모델을 연결한 다음 다시 분석한다"},
	opencode.ReasonConfigurationUnusable: {Reason: "설정한 모델을 쓸 수 없다", Status: domain.TaskUnsupported, Unblock: unblockModel},
	opencode.ReasonEndpointNotConfigured: {Reason: "오프라인에서 쓸 모델 주소가 설정되어 있지 않다", Status: domain.TaskUnsupported, Unblock: unblockModel},
	opencode.ReasonCredentialUnavailable: {Reason: "모델의 인증 정보를 읽지 못했다", Status: domain.TaskUnsupported, Unblock: unblockModel},
	opencode.ReasonModelNameInvalid:      {Reason: "설정한 모델 이름이 올바르지 않다", Status: domain.TaskUnsupported, Unblock: unblockModel},
	opencode.ReasonToolsUnsupported: {Reason: "이 컴퓨터의 OpenCode가 도구를 쓰는 대화를 지원하지 않는 버전이다", Status: domain.TaskUnsupported,
		Unblock: "OpenCode를 2.x로 올리고 다시 분석한다"},
	opencode.ReasonToolsVersionUnknown: {Reason: "이 컴퓨터의 OpenCode 버전을 읽지 못했다", Status: domain.TaskUnsupported,
		Unblock: "OpenCode가 설치되어 실행되는지 확인하고 다시 분석한다"},
	opencode.ReasonToolsNotVerified: {Reason: "연결한 모델이 도구를 제대로 부르는지 확인되지 않았다", Status: domain.TaskUnsupported,
		Unblock: "도구 호출이 확인된 모델을 연결하거나 OpenCode 설정 파일에 등록한 모델을 고르고 다시 분석한다"},

	"model_unavailable":          {Reason: "모델이 답하지 않았다", Unblock: "모델 서버가 도는지 확인하고 다시 분석한다"},
	ReasonRequestRefused:         {Reason: "모델 서버가 요청을 받지 않았다", Unblock: "관리자가 모델 서버의 기록에서 거절한 까닭을 확인한 다음 다시 분석한다"},
	"model_rate_limited":         {Reason: "모델 공급자의 사용량 제한에 걸렸다", Unblock: "사용량 제한이 풀린 다음 다시 분석한다"},
	opencode.ReasonStepTimeout:   {Reason: "모델이 5분 넘게 아무것도 보내지 않았다", Unblock: "모델 서버가 답하는지 확인하고 다시 분석한다"},
	opencode.ReasonAuthFailed:    {Reason: "모델 공급자가 인증 정보를 거부했다", Unblock: "관리자가 모델의 인증 정보를 고친 다음 다시 분석한다"},
	opencode.ReasonModelNotFound: {Reason: "모델 공급자에 설정한 모델이 없다", Unblock: "관리자가 설정의 모델 이름을 고친 다음 다시 분석한다"},

	pack.ReasonRepositoryCodeNotAllowed: {Reason: "프로젝트의 명령을 실행하도록 허가되어 있지 않다", Status: domain.TaskSkippedPolicy, Unblock: unblockSwitch},
	pack.ReasonRepositoryCodeNotOffered: {Reason: "관리자가 다른 사용자의 명령 실행을 허용하지 않았다", Status: domain.TaskSkippedPolicy,
		Unblock: "관리자에게 저장소의 빌드 스크립트 실행을 허용해 달라고 한 다음 다시 분석한다"},
	pack.ReasonRepositoryCodeFromFork: {Reason: "포크에서 온 코드라 명령을 실행하지 않는다", Status: domain.TaskSkippedPolicy,
		Unblock: "변경을 이 저장소의 브랜치에 올린 다음 분석한다"},
	space.ReasonUnsupportedOS:   {Reason: "명령을 격리해 실행하는 기능은 Linux에서만 쓸 수 있다", Status: domain.TaskUnsupported, Unblock: "Linux 컴퓨터에서 분석한다"},
	space.ReasonNamespaceDenied: {Reason: "이 컴퓨터가 일반 계정의 이름공간 생성을 허용하지 않아 명령을 격리해 실행할 수 없다", Status: domain.TaskUnsupported, Unblock: unblockSpace},
	space.ReasonMountDenied:     {Reason: "이 컴퓨터가 격리 공간의 파일 시스템 구성을 허용하지 않아 명령을 실행할 수 없다", Status: domain.TaskUnsupported, Unblock: unblockSpace},
	space.ReasonProcDenied:      {Reason: "이 컴퓨터가 격리 공간의 프로세스 목록 구성을 허용하지 않아 명령을 실행할 수 없다", Status: domain.TaskUnsupported, Unblock: unblockSpace},
	space.ReasonInitFailed:      {Reason: "격리 공간이 시작되지 않아 명령을 실행할 수 없다", Status: domain.TaskUnsupported, Unblock: "다시 분석한다. 되풀이되면 관리자가 노드의 기록을 확인한다"},

	ReasonWorkQueue:    {Reason: "에이전트 작업의 배정이나 결과 저장을 확인하지 못했다", Status: domain.TaskFailed, Unblock: unblockAgain},
	ReasonTimeUsed:     {Reason: "이 분석의 전체 시간 한도를 다 썼다", Status: domain.TaskBudgetExhausted, Unblock: "볼 범위를 좁혀 다시 분석한다"},
	ReasonReviewWindow: {Reason: "후속 판정과 적용 가능한 검사, 보고서 작성에 필요한 시간을 남기고 검토를 멈췄다", Status: domain.TaskBudgetExhausted, Unblock: "확인하지 못한 항목으로 범위를 좁혀 다시 분석한다"},
	ReasonQAWindow:     {Reason: "실행 결과 판정과 보고서 작성에 필요한 시간을 남기고 이 검사를 멈췄다", Status: domain.TaskBudgetExhausted, Unblock: "확인하지 못한 항목으로 범위를 좁혀 다시 분석한다"},
	ReasonWorkspace:    {Reason: "명령을 실행할 작업 사본을 만들지 못했다", Status: domain.TaskFailed, Unblock: "분석하는 컴퓨터의 남은 디스크 공간을 확인하고 다시 분석한다"},
	ReasonStopped:      {Reason: "앞 단계의 프로그램이 모두 끝났는지 확인하지 못해 시작하지 않았다", Status: domain.TaskFailed, Unblock: "관리자가 남은 프로그램을 정리한 다음 다시 분석한다"},

	ReasonUnfinished:                      {Reason: "모델이 기록을 끝맺지 않고 멈췄다", Unblock: "다시 분석한다. 되풀이되면 도구를 잘 쓰는 모델로 바꾼다"},
	ReasonTimeout:                         {Reason: "정한 시간 안에 끝내지 못했다", Unblock: "볼 범위를 좁혀 다시 분석한다"},
	"policy_blocked":                      {Reason: "모델이 허용하지 않은 도구를 요청해 이 대화의 기록을 버렸다", Unblock: "다시 분석한다. 되풀이되면 도구를 잘 쓰는 모델로 바꾼다"},
	opencode.ReasonExplorationUnavailable: {Reason: "모델에 플랫폼의 도구가 보이지 않았다", Unblock: unblockModel},
	"recovery_required":                   {Reason: "끝난 프로그램의 정리를 확인하지 못했다", Unblock: "관리자가 남은 프로그램을 정리한 다음 다시 분석한다"},
}

// conditionOf words a code; one without words of its own takes the report's.
func conditionOf(code string) condition {
	c, ok := conditions[code]
	if !ok {
		c.Reason = "모델과의 대화가 끊겼다(" + code + ")"
		if text, known := report.Korean.CodeLabel(code); known {
			c.Reason = text
		}
		c.Unblock = unblockAgain
	}
	if c.Status == "" {
		c.Status = domain.TaskFailed
	}
	c.Code = code
	return c
}

// requestRefused reports an answer that says the request is wrong or too
// large, not that the server is away: waiting does not change it.
func requestRefused(r opencode.Reply) bool {
	if r.Reason != "model_unavailable" || r.Provider == nil {
		return false
	}
	switch r.Provider.Status {
	case http.StatusBadRequest, http.StatusRequestEntityTooLarge, http.StatusUnsupportedMediaType, http.StatusUnprocessableEntity:
		return true
	}
	return false
}

// modelGone reports a provider answer that no later call can change.
func modelGone(code string) bool {
	return code == opencode.ReasonAuthFailed || code == opencode.ReasonModelNotFound
}

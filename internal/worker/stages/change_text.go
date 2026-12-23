package stages

import "github.com/jihoon22-lee/CODEYE/internal/domain"

// What the stages are told of a pull request. The sentences stand beside the
// guide: they say what of the project a stage looks at, never how it works.
const (
	textChangeHead    = "pull request #%d의 변경을 보는 분석이다"
	textChangeProblem = "바뀐 줄이 원인이거나 이 변경 때문에 드러난 것만 문제로 적는다. 전부터 있던 문제는 적지 않는다."

	textChangedFiles = "바뀐 파일 %d개(added 새로 생김, modified 바뀜, deleted 지움, renamed 이름 바뀜, copied 베낌. lines는 지금 파일에서 바뀐 줄, removed_at은 줄이 지워진 자리, whole_file은 바뀐 줄을 몰라 전체를 바뀐 것으로 보는 파일)"
	textMoreFiles    = "나머지 %d개는 싣지 않았다."
	// A pull request that changes excluded files only.
	textNoFileInScope = "볼 범위에 바뀐 파일이 없다."

	textOtherResults = "바뀌지 않은 파일의 도구 결과 %d건(번호가 없고 판단하지 않아도 된다. 이 변경 때문에 생긴 것만 문제로 적는다)"

	textNoSavedItem = "저장된 점검 목록에는 이 변경과 관련된 항목이 없다. 바뀐 것에서 새로 만든다."

	textOutside = "바뀐 줄 근처가 아닌 문제 %d개. 이 변경 밖의 문제로 나눠 보이고, 먼저 볼 문제의 후보에는 들지 않는다"

	textNothingItems    = "이 변경과 관련된 점검 항목이 없다"
	textNothingPromises = "이 변경과 관련된 약속이 없다"
)

// changeRules say what one stage does with the change.
var changeRules = map[domain.Stage][]string{
	domain.StageEnvironment: {"프로젝트 전체를 평소처럼 적는다. 뒤 단계가 쓴다."},
	domain.StageDocuments:   {"약속은 평소처럼 모두 뽑는다. 이 변경과 관련된 약속은 플랫폼이 고른다."},
	domain.StageBuild:       {"프로젝트 전체를 평소처럼 빌드하고 띄운다.", textChangeProblem},
	domain.StageStaticAnalysis: {"번호가 있는 도구 결과는 바뀐 파일의 것이다. 모두 판단한다.",
		textChangeProblem},
	domain.StageStructure: {"모듈과 흐름은 바뀐 파일이 든 것과 그것을 쓰는 것만 적는다. 견주는 것도 바뀐 코드에서 시작한다.",
		"바뀐 코드가 없으면 이유와 함께 not_applicable로 끝낸다.", textChangeProblem},
	domain.StageChecklist: {"바뀐 파일이 구현하는 것과 바뀐 파일을 쓰는 것만 항목으로 적는다. 20개까지다.",
		"관련된 것이 하나도 없으면 이유와 함께 not_applicable로 끝낸다."},
	domain.StageTest:        {"받은 점검 항목만 본다.", textChangeProblem},
	domain.StageCodeReview:  {"받은 점검 항목만 본다. 지운 파일과 지운 자리도 그 코드를 쓰던 곳에서 확인한다.", textChangeProblem},
	domain.StageConformance: {"받은 약속만 대조한다.", textChangeProblem},
	domain.StageApp:         {"점검 목록의 항목만 써 본다.", textChangeProblem},
	domain.StageLoad:        {"점검 목록의 항목만 잰다.", textChangeProblem},
	domain.StageRecheck:     {"받은 문제를 평소처럼 다시 따진다."},
	domain.StageSummary:     {"이 변경이 무엇을 바꿨고 무엇이 문제인지부터 적는다."},
}

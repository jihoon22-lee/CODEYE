package report

// legacyTemplates are the fixed sentences of tool-derived findings that
// builders before OpeningSince wrote in the plain style. A code-free export
// of such a revision keeps them verbatim like the current ones
// (safeTemplates).
var legacyTemplates = []string{
	"정책 go-vet-v1: go vet은 심각도를 제공하지 않으며 영향을 검토하지 않았다. 검토 전 기본값 low이다.",
	"정책 go-vet-v1: 분류표에 없는 analyzer라 정확성 범주로 두었다. go vet은 심각도를 제공하지 않으며 영향을 검토하지 않았다. 검토 전 기본값 low이다.",
	"go vet이 이 snapshot 위치에 진단을 보고했다.",
	"도구가 보고한 진단이다. 실제 영향은 검토하지 않았다(validation=unreviewed).",
	"도구 메시지와 해당 snapshot 코드를 확인한다.",
	"수정 뒤 이 보고서의 실행 기록과 같은 argv로 go vet을 다시 실행해 진단이 사라지는지 확인한다.",
	"사람이나 AI가 검토하지 않은 도구 진단이다.",
	"정적 도구 관찰만 포함하며 실행으로 재현하지 않았다.",
	"go vet stdout의 원시 진단(JSON pointer로 위치 지정).",
	"진단 위치. 경로와 blob hash를 snapshot manifest와 대조했다. 줄 범위는 노드가 manifest hash와 같은 snapshot 파일로 확인했다.",
	"분석 도구 진단의 심각도는 검토 전 기본값 low이다. 도구가 표시한 원문 등급은 관찰에 그대로 남기며 영향을 검토하지 않았다.",
	"정적 분석 도구가 이 snapshot 위치에 진단을 보고했다.",
	"수정 뒤 이 보고서의 실행 기록과 같은 argv로 같은 도구를 다시 실행해 진단이 사라지는지 확인한다.",
	"도구 출력 stream의 원시 진단(레코드 순번과 byte 범위로 위치 지정).",
	"문자열·숫자·일반 객체처럼 Error가 아닌 값을 Promise의 거부 사유로 쓰면, 오류 처리부가 Error의 메시지와 스택을 기대할 때 실패 원인을 추적하기 어려울 수 있다.",
	"근거에 표시된 거부 호출의 인자와 호출부의 오류 처리 계약을 확인한다. 호출부가 원래 값을 읽는다면 그 동작을 보존하면서 Error 객체를 전달할 수 있는지 검토한다. 이미 받은 Error 객체는 메시지와 스택을 보존하도록 그대로 전달한다.",
	"현재 파일의 서식이 기록된 gofmt 버전의 출력과 다르다.",
	"해당 파일에 gofmt를 적용한 뒤 변경된 서식을 검토한다.",
	"같은 버전의 gofmt -l로 해당 파일을 다시 검사해 출력이 없는지 확인한다.",
	"파일 전체의 비교 결과이며 표시 위치는 파일 첫 줄이다.",
	"해당 실패 경로를 실행해 기존 오류 처리 계약과 사용자 안내 문구가 유지되고 오류 처리부가 메시지와 스택을 얻는지 확인한다.",
}

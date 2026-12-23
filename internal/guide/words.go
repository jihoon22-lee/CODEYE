package guide

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"
)

// formWords are the words of the result form that tell a reader of the report
// nothing, each with what to write instead. Left out are the ones programmers
// write in Latin letters in any case (status, test, error, pass), and
// schema_version, which only a project's own text speaks of.
var formWords = map[string]string{
	StatusDone: "했음", StatusPartial: "일부만 함", StatusNotDone: "하지 못함", StatusNotApplicable: "해당 없음",
	resultNotTried: "해 보지 못함", resultNotRun: "돌리지 못함", "no_test": "테스트 없음", "ran": "돌았음",
	"met": "지켜짐", "different": "다름", "missing": "없음", "data_lost": "데이터를 잃음", "did_not_restart": "다시 뜨지 않음", "not_needed": "필요 없어짐",

	VerdictReproduced: "재현됨", VerdictByCode: "코드로 확인함", VerdictUnconfirmed: "확인하지 못함", VerdictWrong: "틀림", VerdictFixed: "고쳐짐",
	itemVulnerability: "취약점", itemDocGap: "문서와 구현 차이", ItemImprovement: "보강할 부분",
	"severity": "심각도", "critical": "매우 높음", "high": "높음", "medium": "보통", "low": "낮음",
	"occurs": "얼마나 자주 생기는지", OccursUsual: "흔히 생김", OccursSometimes: "가끔 생김", OccursRare: "드물게 생김",

	"web_app": "웹 앱", "api_server": "API 서버", "desktop_app": "데스크톱 앱",
	"risky_code": "위험한 코드", "input_boundary": "외부 입력을 받는 곳", "shared_state": "공유 상태", "data_storage": "저장하는 곳", "frequent_change": "자주 바뀌는 곳",

	"stage": "단계", "stages": "단계", "static_analysis": "정적 분석", "code_review": "코드 검토", "conformance": "구현 확인", "recheck": "문제 재확인",
	"applicability": "해당하는 단계", "entry_points": "실행이 시작되는 곳", "recipes": "실행 방법", "blockers": "막힌 곳", "cleared": "풀린 막힌 곳", "judgements": "도구 결과의 판단",
	"comparisons": "나란히 놓고 견준 곳", "checklist": "점검 목록", "suites": "있던 테스트", "measurements": "부하 측정",
	"concurrent_checks": "함께 바꾼 뒤 값 확인", "restart_checks": "껐다 켠 뒤 확인", "verdicts": "다시 확인한 결과", "priorities": "먼저 볼 문제",

	"unblock": "푸는 방법", "evidence": "근거", "verdict": "판정", "result_item": "문제의 종류", "broken_promise": "어긴 약속", "user_harm": "사용자에게 생기는 일",
	"checklist_id": "점검 항목", "promise_id": "약속", "component_id": "구성 요소", "problem_id": "문제", "problem_ids": "문제", "finding_ids": "도구 결과",
	"command_id": "명령", "test_path": "테스트 파일", "how_to_check": "확인하는 법", "ready_check": "준비 확인",
	"requests_per_second": "초당 처리한 요청 수", "p50_ms": "요청 절반의 응답 시간", "p95_ms": "요청 95%의 응답 시간",
}

// titles are what the report calls the lists and the items of the form that
// have no other word in formWords.
var titles = map[string]string{
	"components": "구성 요소", "files": "찾은 문서", "modules": "모듈", "items": "점검 항목",
	"overview": "요약", itemError: "에러", "implementation": "구현 수준", StatusNotDone: "못 한 것과 이유",
	"errors": "에러", "security": "보안",
}

// forReader is a gap in the words of the report. A model is told the gap with
// the names it writes.
func (p *Pack) forReader(g Gap) Gap {
	title := func(name string) string { return cmp.Or(titles[name], formWords[name], name) }
	each := func(word func(string) string) {
		g.Names = slices.Clone(g.Names)
		for i, n := range g.Names {
			g.Names[i] = word(n)
		}
	}
	switch g.What {
	case gapEmpty, gapItems:
		each(title)
	case gapStages:
		g.What = "해당하는지 정하지 않은 단계"
		each(func(id string) string {
			if s := p.Stage(id); s != nil {
				return s.Title
			}
			return id
		})
	case gapFocus:
		each(func(name string) string {
			id, focus, _ := strings.Cut(strings.TrimSuffix(name, ")"), "(")
			return id + "(" + title(focus) + ")"
		})
	case gapResults:
		g.Names = []string{fmt.Sprintf("%d개", len(g.Names))}
	}
	return g
}

// summaryTexts are the texts that sum the analysis up for the reader of the
// report, by list, each with its field.
var summaryTexts = map[string]string{"texts": "text", "priorities": "reason"}

var (
	// quotedCode is what a text marks as a name of the code.
	quotedCode = regexp.MustCompile("(?s)```.*?```|`[^`]+`")
	// latinRun is a name as it stands in code, a path or an option: a word
	// that is a part of one is not the form's.
	latinRun      = regexp.MustCompile(`[A-Za-z0-9_$@#%&+\\./-]+`)
	commandNumber = regexp.MustCompile(`^C[1-9][0-9]*$`)
)

// Word is a word of the form in a text for a reader who does not know the
// form, with what to write instead. Plain is "" for the number of a command.
type Word struct{ Found, Plain string }

// FormWords are the words of the form in texts, each named once.
func (h *Hand) FormWords(texts ...string) []Word { return h.book.formWords(texts...) }

func (b *Book) formWords(texts ...string) []Word {
	var found []Word
	for _, s := range texts {
		// In an English sentence they are words like any other.
		if !strings.ContainsFunc(s, func(r rune) bool { return unicode.Is(unicode.Hangul, r) }) {
			continue
		}
		s = quotedCode.ReplaceAllString(s, "`")
		runs := latinRun.FindAllStringIndex(s, -1)
		// beside reports that nothing but gap parts the run at i from the one
		// at j, a word the form does not have.
		beside := func(i, j int, gap string) bool {
			if j < 0 || j >= len(runs) || strings.Trim(s[runs[min(i, j)][1]:runs[max(i, j)][0]], gap) != "" {
				return false
			}
			name := s[runs[j][0]:runs[j][1]]
			return unicode.IsLetter(rune(name[0])) && b.wordsOf(name) == nil
		}
		for i, at := range runs {
			// A plain word may be part of another name, "high availability"
			// or "stage=prod", of a call or of an English sentence.
			foreign := strings.HasPrefix(s[at[1]:], "()") || beside(i, i+1, " =:") || beside(i, i-1, " ") && beside(i-1, i-2, " ")
			for _, w := range b.wordsOf(s[at[0]:at[1]]) {
				if plain := w.Plain != "" && !strings.Contains(w.Found, "_"); !(plain && foreign) && !slices.Contains(found, w) {
					found = append(found, w)
				}
			}
		}
	}
	return found
}

// wordsOf are the words a run of letters consists of, nil unless each of them
// is one of the form or the number of a command.
func (b *Book) wordsOf(run string) []Word {
	var out []Word
	for _, s := range strings.Split(strings.ReplaceAll(strings.TrimRight(run, "."), "-", "/"), "/") {
		plain, ok := formWords[s]
		if !ok && commandNumber.MatchString(s) {
			_, ok = b.command(s)
		}
		if !ok {
			return nil
		}
		out = append(out, Word{s, plain})
	}
	return out
}

package guide

import (
	"slices"
	"strings"
	"testing"
	"unicode"
)

// said joins what formWords found, a command's number as it stands.
func said(words []Word) string {
	var out []string
	for _, w := range words {
		out = append(out, w.Found)
	}
	return strings.Join(out, " ")
}

// TC-1873: the words of the form and the numbers of commands are found where
// they stand as words of a Korean sentence. A name of the project, a name in
// backticks and a word programmers write in Latin letters anyway are not.
func TestFormWordsInAText(t *testing.T) {
	b := pack(t).NewBook(pack(t).Stage("summary"), &Result{}, World{Command: func(id string) (Command, bool) {
		return Command{ID: id}, slices.Contains([]string{"C3", "C12", "C15"}, id)
	}})
	for text, want := range map[string]string{
		"앱 실행·QA는 partial이다":                                 "partial",
		"빌드는 done이고 부하 테스트는 not_tried다.":                     "done not_tried",
		"severity가 high인 문제 3건, medium 5건":                   "severity high medium",
		"severity=high, status: partial, verdict: wrong":     "",
		"문제는 severity=high, status: partial, verdict: wrong": "severity high partial verdict wrong",
		"테스트 하나가 돌지 않았다(could_not_run).":                     "could_not_run",
		"done/partial 가운데 '**partial**'과 \"done\"":           "done partial",
		"stage 3개가 partial...":                               "stage partial",
		"partial로 끝낸 partial":                                "partial",
		"빌드가 실패했다(C12). C3~C15의 출력, C3/C12":                  "C12 C3 C15",
		"high severity 문제와 p95_ms":                           "high severity p95_ms",
		"severity가 `high`인 문제":                               "severity",
		"not_tried item 두 개":                                 "not_tried",

		"`partial`이다. `C12`와 ```\ndone\n```도 코드다":               "",
		"state_dir와 test_deploy, write_issues를 읽는다":             "",
		"partial_index와 not_tried_yet, high-availability":       "",
		"--partial, app/stage.py, stage.name, done.md, ./done":  "",
		"$done, @stage, #done, done()을 부르지 않는다":                 "",
		"high availability와 critical section이 깨진다":              "",
		"'Something went wrong!'만 보이고 Docker build stage에서 멈춘다": "",
		"앱 실행·QA partial, build done이다":                         "partial done",
		"할 일의 done: true와 stage=prod":                           "",
		"C99 표준, c12, C012, AC12, C12H22O11":                    "",
		"Partial, DONE":                                         "",
		"The stage is partial, see C12.":                        "",
		"test 3개가 fail이고 status 200에 error가 있다":                 "",
		"": "",
	} {
		if got := said(b.formWords(text)); got != want {
			t.Errorf("%q: found %q, want %q", text, got, want)
		}
	}
	if got := b.formWords("심각도 없음", "partial이다", "partial과 C3이다"); !slices.Equal(got, []Word{{"partial", "일부만 함"}, {"C3", ""}}) {
		t.Errorf("%v", got)
	}
}

// TC-1873: every word of the form is either one a text is asked to do without
// or one left alone, so that a new one is decided on; and what to write
// instead is Korean and holds none of them.
func TestEveryWordOfTheFormIsDecidedOn(t *testing.T) {
	// Words programmers write in Latin letters in a Korean sentence, or that
	// are more often a name of the project than a word of the form.
	alone := strings.Fields(`1 action actual api app applies broken build checks clear cli command complexity components concurrency
		condition conflict consistent correct description documents duplication environment error errors existing expected fail failed
		failures feature files fix flows focus id impact implementation install interface item items kind languages library limit load
		location locations modules name new none note order origin other overview pass passed path problem problems project promises purpose
		read reason recovered removed requests result revision risks role schema_version scope screen screenshot searched security
		services setting settings setup skip skipped start status steps stop stored structure subject summary target test text texts
		title tools version worker works`)
	form := map[string]bool{}
	var collect func(n *node)
	collect = func(n *node) {
		if n == nil {
			return
		}
		n, err := pack(t).form.resolved(n)
		if err != nil {
			t.Fatal(err)
		}
		for _, v := range enumOf(n) {
			form[v] = true
		}
		if v, ok := n.constant.(string); ok {
			form[v] = true
		}
		for _, name := range n.Properties.names {
			form[name] = true
			collect(n.Properties.parts[name])
		}
		collect(n.Items)
	}
	collect(pack(t).form.root)
	for _, w := range sortedKeys(form) {
		if _, asked := formWords[w]; asked == slices.Contains(alone, w) {
			t.Errorf("%s: asked for in other words: %v, left alone: %v", w, asked, !asked)
		}
	}
	b := pack(t).NewBook(pack(t).Stage("summary"), &Result{}, World{})
	for _, w := range sortedKeys(formWords) {
		plain := formWords[w]
		if !form[w] || !strings.ContainsFunc(plain, func(r rune) bool { return unicode.Is(unicode.Hangul, r) }) || said(b.formWords(plain)) != "" {
			t.Errorf("%s: of the form %v, %q", w, form[w], plain)
		}
	}
}

// TC-1873: a text of the summary that has them is kept and told of once.
// Another one is told of again; the texts of the other stages are not looked
// at.
func TestSummaryTextWithFormWordsIsKeptAndToldOnce(t *testing.T) {
	r := example(t)
	b, h, _ := bookAt(t, "summary", nil)
	record := func(list string, e Entry) string {
		t.Helper()
		out, faults, err := h.Record(list, raw(t, e))
		if err != nil || faults != nil {
			t.Fatalf("%s: %s %v", list, texts(faults), err)
		}
		return said(out.Words)
	}
	overview := Entry{"item": "overview", "text": "앱 실행은 partial이다"}
	if got := record("texts", overview); got != "partial" || b.Lists()["texts"][0].Str("text") != overview["text"] {
		t.Errorf("found %q, kept %v", got, b.Lists()["texts"])
	}
	overview["text"] = "앱 실행은 partial이고 부하 테스트는 not_done이다"
	if got := record("texts", overview); got != "" || len(b.Lists()["texts"]) != 1 || b.Lists()["texts"][0].Str("text") != overview["text"] {
		t.Errorf("the same text again: %q, %v", got, b.Lists()["texts"])
	}
	if got := record("texts", Entry{"item": "error", "text": "severity가 높은 문제가 있다"}); got != "severity" {
		t.Errorf("another text: %q", got)
	}
	first := clone(t, r.List("summary.priorities")[0], Entry{"reason": "verdict가 reproduced다"})
	if got := record("priorities", first) + "," + record("priorities", first); got != "verdict reproduced," {
		t.Errorf("a priority: %q", got)
	}
	_, h, _ = bookAt(t, "test", nil)
	if got := record("problems", clone(t, r.List("test.problems")[0], Entry{"title": "partial이다"})); got != "" {
		t.Errorf("a problem's title: %q", got)
	}
}

// TC-1874: what the platform itself says a stage left open names lists,
// stages and tool results as the report does. The model is told the names it
// writes.
func TestWhatIsLeftIsToldInTheReportsWords(t *testing.T) {
	p := pack(t)
	before := &Result{Stages: map[string]*StageResult{"checklist": {Lists: map[string][]Entry{"items": {{"id": "login"}}}}}}
	for _, c := range []struct {
		// kept is the one list of the stage that is not empty.
		stage, kept string
		want        string
	}{
		{"environment", "languages", "해당하는지 정하지 않은 단계: 빌드·실행 준비, 테스트, 앱 실행·QA, 부하 테스트. 비어 있는 목록: 구성 요소"},
		{"documents", "promises", "비어 있는 목록: 찾은 문서"},
		{"build", "steps", "비어 있는 목록: 실행 방법"},
		{"static_analysis", "tools", "판단하지 않은 도구 결과: 9개"},
		{"structure", "risks", "비어 있는 목록: 모듈, 나란히 놓고 견준 곳"},
		{"checklist", "removed", "비어 있는 목록: 점검 항목"},
		{"code_review", "problems", "보지 않은 것: login(에러), login(보안)"},
		{"load", "problems", "비어 있는 목록: 함께 바꾼 뒤 값 확인, 부하 측정, 껐다 켠 뒤 확인"},
		{"summary", "priorities", "글이 없는 항목: 요약, 에러, 취약점, 구현 수준, 문서와 구현 차이, 보강할 부분, 못 한 것과 이유"},
	} {
		lists := p.NewStageResult(c.stage).Lists
		lists[c.kept] = []Entry{{"id": "x", "result": "ran"}}
		s := p.Settle(p.Stage(c.stage), before, Records{Lists: lists, Commands: 1, Findings: strings.Fields("F1 F2 F3 F4 F5 F6 F7 F8 F9"), Turns: []Turn{{Finish: finish("done", "", "")}}})
		if s.Status != StatusPartial || s.Reason != c.want || !strings.HasSuffix(strings.Join(s.Changes, " "), c.want) {
			t.Errorf("%s: %+v", c.stage, s)
		}
	}
	if got := p.Missing(p.Stage("load"), before, p.NewStageResult("load").Lists, nil, nil); len(got) != 1 || got[0].String() != "비어 있는 목록: concurrent_checks, measurements, restart_checks" {
		t.Errorf("the model is told %v", got)
	}
}

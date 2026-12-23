package stages

import (
	"cmp"
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/checklist"
	"github.com/jihoon22-lee/CODEYE/internal/guide"
	"github.com/jihoon22-lee/CODEYE/internal/report"
	"github.com/jihoon22-lee/CODEYE/internal/reposettings"
	"github.com/jihoon22-lee/CODEYE/internal/worker/opencode"
)

// documented is the small project with documents in more than one place. A
// change to "" takes the file out.
func documented(change map[string]string) map[string]string {
	files := maps.Clone(testProject)
	files["docs/setup.md"], files["docs/meetings/week.md"], files["CHANGELOG.md"] = strings.Repeat("line\n", 10), "line\n", "line\n"
	for p, text := range change {
		if files[p] = text; text == "" {
			delete(files, p)
		}
	}
	return files
}

// lastReport is the stored report of an analysis of documented: its build
// stage was stopped twice, other stages could not make every check, and every
// document was read.
func lastReport(t *testing.T, change func(a *report.Analysis)) []byte {
	t.Helper()
	line := func(path string, first, last int) report.AnalysisPlace {
		return report.AnalysisPlace{Path: path, StartLine: first, EndLine: last}
	}
	promise := func(id, kind, text string, at report.AnalysisPlace, result, note string) report.AnalysisPromise {
		return report.AnalysisPromise{ID: id, Kind: kind, Text: text, Location: at, Result: result, Note: note}
	}
	a := &report.Analysis{
		Stages: []report.AnalysisStage{
			{ID: "documents", Status: "done", Records: map[string][]map[string]any{"files": {
				{"path": "README.md", "result": "read", "note": "기능"}, {"path": "docs/setup.md", "result": "read", "note": "설정"},
				{"path": "docs/meetings/", "result": "skipped", "note": "회의록이다"}, {"path": "CHANGELOG.md", "result": "skipped", "note": "변경 이력이다"}}}},
			{ID: "build", Status: "partial", Reason: "막힌 곳: mail-server, old-python", Records: map[string][]map[string]any{"blockers": {
				{"id": "mail-server", "title": "메일 서버", "reason": "메일 서버가 이 컴퓨터에 없다", "unblock": "메일 서버를 설치한다", "evidence": []any{"C7"}},
				{"id": "old-python", "title": "Python 3.8", "reason": "3.8이 이 컴퓨터에 없다", "unblock": "3.8을 설치한다"}}}},
			{ID: "test", Status: "partial", Records: map[string][]map[string]any{"suites": {{"command_id": "C9", "name": "메일 테스트", "result": "could_not_run", "note": "메일 서버가 없어 멈췄다"}}}},
			{ID: "conformance", Status: "partial"},
			{ID: "app", Status: "partial"},
			{ID: "load", Status: "not_done", Reason: "부하를 걸 주소가 없다"},
		},
		Checklist: []report.AnalysisChecked{
			{ID: "item-a", Name: "주문 item-a", App: report.AnalysisAppCheck{Checks: []report.AnalysisAppTry{{ID: "open-mail", Result: "not_tried", Action: "가입 메일을 연다", Note: "Chromium을 받지 못했다"}}}},
			{ID: "item-b", Name: "주문 item-b", App: report.AnalysisAppCheck{Checks: []report.AnalysisAppTry{{ID: "list", Result: "pass", Action: "목록을 연다"}}}}},
		Promises: []report.AnalysisPromise{
			promise("order-list", "feature", "주문 목록을 보인다", line("README.md", 3, 3), "met", ""),
			promise("order-limit", "limit", "주문은 한 번에 열 개까지다", line("README.md", 5, 6), "met", ""),
			promise("port-setting", "setting", "PORT로 포트를 정한다", line("docs/setup.md", 4, 4), "met", ""),
			promise("db-setting", "setting", "DB_NAME으로 DB를 정한다", line("docs/setup.md", 9, 10), "not_tried", "DB 서버가 없다")}}
	if change != nil {
		change(a)
	}
	b, err := json.Marshal(report.Report{RunID: "run_last", CreatedAt: "2026-12-22T03:00:00Z", Coverage: report.Coverage{ScopeMode: "full"}, Analysis: a})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// analyzedAgain is the next attempt at the project, whose files are files now.
// What it starts from is worked out of the stored report as the controller
// does it.
func analyzedAgain(t *testing.T, last []byte, files map[string]string, turn func(c *chat) opencode.Reply) *rig {
	t.Helper()
	return analyzedAfter(t, last, documented(nil), files, turn)
}

// analyzedAfter is analyzedAgain for a project whose files were others then.
func analyzedAfter(t *testing.T, last []byte, were, files map[string]string, turn func(c *chat) opencode.Reply) *rig {
	t.Helper()
	s := savedList(nil)
	s.Changes, s.MoreChanges = checklist.Compare(were, files)
	e, err := report.EarlierAnalysis(last, func(report.Finding, int) bool { return false })
	if err != nil {
		t.Fatal(err)
	}
	if e != nil {
		s.Carry(*e)
	}
	r := savedRig(t, s, turn)
	r.project(files)
	return r
}

// playing is analyse with one stage played by turn.
func playing(stage string, turn func(c *chat) opencode.Reply) func(c *chat) opencode.Reply {
	return func(c *chat) opencode.Reply {
		if c.stage == stage {
			return turn(c)
		}
		return analyse(c)
	}
}

// builds plays a build stage that installs and starts the app, then does what
// more does with the number of the command that passed.
func builds(more func(c *chat, passed string) opencode.Reply) func(c *chat) opencode.Reply {
	return playing("build", func(c *chat) opencode.Reply {
		c.use("run", object{"command": "pip install", "purpose": "설치"})
		c.use("app_start", object{"command": "serve", "ready_url": "http://127.0.0.1:8000/"})
		c.record("steps", object{"command_id": "C1", "purpose": "설치", "result": "pass"})
		c.record("recipes", object{"component_id": "shop", "install": "pip install", "start": "serve", "evidence": []string{"C1", "C2"}})
		return more(c, "C1")
	})
}

// has and hasNot look for parts of a text a conversation was told; a first
// message is read from what follows the guide.
func has(t *testing.T, what, text string, want ...string) {
	t.Helper()
	_, told, _ := strings.Cut(text, "# 이 대화의 도구")
	for _, w := range want {
		if !strings.Contains(text, w) {
			t.Errorf("%s does not say %q: %s", what, w, cmp.Or(told, text))
		}
	}
}

func hasNot(t *testing.T, what, text string, not ...string) {
	t.Helper()
	for _, w := range not {
		if _, after, found := strings.Cut(text, w); found {
			t.Errorf("%s says %q %s", what, w, shorter(after, maxWhy))
		}
	}
}

// inSource checks every place of every record against the files there are: the
// report refuses the whole record of a stage for one that is not.
func (r *rig) inSource() {
	r.t.Helper()
	files := newPlaces(r.job.Snapshot)
	for id, p := range r.parts {
		for name, l := range p.Lists {
			for _, e := range l {
				for _, at := range append(guide.Entry(e).Strs("locations"), guide.Entry(e).Str("location")) {
					if at == "" {
						continue
					}
					place, ok := guide.ParsePlace(at)
					if n, there := files.Lines(place.Path); !ok || !there || place.End > n {
						r.t.Errorf("%s.%s: %q is no place in the project", id, name, at)
					}
				}
			}
		}
	}
}

// TC-1893: the next build stage is told what stopped the last one. What is
// still in the way is recorded again and what works or is not needed is
// cleared; one the stage says nothing of is asked for once, by name and
// reason, and then keeps the stage from being done.
func TestNextBuildAnswersForWhatStoppedTheLast(t *testing.T) {
	blocked := func(id string) object {
		return object{"id": id, "title": "다시 막힘", "reason": "아직 이 컴퓨터에 없다", "unblock": "설치한다"}
	}
	for name, c := range map[string]struct {
		turn              func(c *chat, passed string) opencode.Reply
		status, reason    string
		blockers, cleared []string
	}{
		"recorded again": {func(c *chat, _ string) opencode.Reply {
			c.record("blockers", blocked("mail-server"), blocked("old-python"))
			return c.finish("partial", "메일과 옛 Python은 확인하지 못했다", "")
		}, "partial", "메일과 옛 Python은 확인하지 못했다", []string{"mail-server", "old-python"}, nil},
		"cleared": {func(c *chat, passed string) opencode.Reply {
			c.record("cleared", object{"id": "mail-server", "result": "works", "reason": "가짜 메일 서버로 받았다", "evidence": []string{passed}}, object{"id": "old-python", "result": "not_needed", "reason": "이제 3.12를 쓴다"})
			return c.finish("done", "", "")
		}, "done", "", nil, []string{"mail-server", "old-python"}},
		"not a word of one": {func(c *chat, _ string) opencode.Reply {
			c.record("cleared", object{"id": "old-python", "result": "not_needed", "reason": "이제 3.12를 쓴다"})
			text, refused := c.try("finish", object{"status": "done"})
			if !refused {
				t.Error("the stage ended without a word of mail-server")
			}
			has(t, "the refusal", text, "mail-server", "메일 서버가 이 컴퓨터에 없다", "blockers", "cleared")
			hasNot(t, "the refusal", text, "old-python")
			return c.finish("done", "", "")
		}, "partial", "다시 해 보지 않은 지난 막힌 곳: mail-server", []string{"mail-server"}, []string{"old-python"}},
		"partial, and not a word": {func(c *chat, _ string) opencode.Reply {
			if text, refused := c.try("finish", object{"status": "partial", "reason": "시간이 모자랐다"}); !refused || !strings.Contains(text, "old-python") {
				t.Errorf("not asked: %s", text)
			}
			return c.finish("partial", "시간이 모자랐다", "")
		}, "partial", "시간이 모자랐다", []string{"mail-server", "old-python"}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			r := analyzedAgain(t, lastReport(t, nil), documented(nil), builds(c.turn))
			r.model.lenient = false
			r.run(stageTask("environment"))
			r.run(stageTask("documents"))
			r.run(stageTask("build"))
			p := r.parts["build"]
			if p.Status != c.status || p.Reason != c.reason || !slices.Equal(entryIDs(p.Lists["blockers"]), c.blockers) || !slices.Equal(entryIDs(p.Lists["cleared"]), c.cleared) {
				t.Errorf("%s %q, blockers %v, cleared %v", p.Status, p.Reason, entryIDs(p.Lists["blockers"]), entryIDs(p.Lists["cleared"]))
			}
			has(t, "the stage", r.model.of("build")[0].texts[0], "지난 분석에서 막힌 곳 2개", `"id":"mail-server"`, "메일 서버가 이 컴퓨터에 없다", "3.8을 설치한다")
			// A blocker nobody looked at again is there with why, and one that
			// was recorded says what this analysis found.
			for _, b := range p.Lists["blockers"] {
				reason, _ := b["reason"].(string)
				if again := reason == "아직 이 컴퓨터에 없다"; again == strings.HasSuffix(reason, textNotTriedAgain) || b["evidence"] != nil {
					t.Errorf("%v", b)
				}
			}
		})
	}
}

// TC-1895: what stopped the last analysis stays where no conversation looks at
// it: without the permission to run commands, without a model, and when the
// conversation breaks off. However many analyses pass by, it says once that it
// was not tried again.
func TestBlockersStayWithoutAConversation(t *testing.T) {
	for name, change := range map[string]func(r *rig){
		"commands not allowed": func(r *rig) { r.job.AllowRepositoryCode = false },
		"no model":             func(r *rig) { r.job.AllowModelReview = false },
		"a broken conversation": func(r *rig) {
			r.model.turn = playing("build", func(*chat) opencode.Reply { return opencode.Reply{Reason: "model_unavailable"} })
		},
	} {
		t.Run(name, func(t *testing.T) {
			last := lastReport(t, func(a *report.Analysis) {
				l := a.Stages[1].Records["blockers"]
				l[1]["reason"] = l[1]["reason"].(string) + textNotTriedAgain
			})
			r := analyzedAgain(t, last, documented(nil), analyse)
			change(r)
			r.run(stageTask("environment"))
			r.run(stageTask("documents"))
			r.run(stageTask("build"))
			p := r.parts["build"]
			if p.Status != "not_done" || !slices.Equal(entryIDs(p.Lists["blockers"]), []string{"mail-server", "old-python"}) || p.Lists["blockers"][0]["reason"] != "메일 서버가 이 컴퓨터에 없다"+textNotTriedAgain || p.Lists["blockers"][1]["reason"] != "3.8이 이 컴퓨터에 없다"+textNotTriedAgain {
				t.Errorf("%s %v", p.Status, p.Lists["blockers"])
			}
			for _, c := range r.model.of("build") {
				hasNot(t, "the stage", c.texts[0], textNotTriedAgain)
			}
		})
	}
	// A stage that does not concern the project any more has nothing in its way.
	r := analyzedAgain(t, lastReport(t, nil), documented(nil), playing("environment", func(c *chat) opencode.Reply {
		c.record("components", object{"id": "notes", "kind": "documents", "path": ".", "role": "글"})
		for _, s := range []string{"build", "test", "app", "load"} {
			c.record("applicability", object{"stage": s, "applies": false, "reason": "글만 있다"})
		}
		return c.finish("done", "", "")
	}))
	r.run(stageTask("environment"))
	r.run(stageTask("documents"))
	r.run(stageTask("build"))
	if p := r.parts["build"]; p.Status != "not_applicable" || len(p.Lists["blockers"]) != 0 {
		t.Errorf("%s %v", p.Status, p.Lists["blockers"])
	}
}

// TC-1896: when no document changed since they were all read, the documents
// stage takes them and their promises as they are, without a conversation and
// also without a model. Code that changed, a document that was passed over
// for what it is, and one that is gone without having promised anything
// change nothing about that. The later stages work with the same promises.
func TestUnchangedDocumentsAreTakenAsTheyWere(t *testing.T) {
	quiet := func(a *report.Analysis) { a.Promises = a.Promises[:2] }
	for name, c := range map[string]struct {
		last    func(*report.Analysis)
		change  map[string]string
		off     bool
		files   int
		promise []string
	}{
		"nothing changed":                    {nil, nil, false, 4, []string{"order-list", "order-limit", "port-setting", "db-setting"}},
		"without a model":                    {nil, nil, true, 4, []string{"order-list", "order-limit", "port-setting", "db-setting"}},
		"code and build files changed":       {nil, map[string]string{"app/main.py": "x\n", "requirements.txt": "x\n", "app/new.py": "x\n"}, false, 4, []string{"order-list", "order-limit", "port-setting", "db-setting"}},
		"the change log and a meeting's":     {nil, map[string]string{"CHANGELOG.md": "x\n", "docs/meetings/next.md": "x\n"}, false, 4, []string{"order-list", "order-limit", "port-setting", "db-setting"}},
		"a document gone, nothing in it":     {quiet, map[string]string{"docs/setup.md": ""}, false, 3, []string{"order-list", "order-limit"}},
		"a passed over one gone with others": {nil, map[string]string{"docs/meetings/week.md": "", "CHANGELOG.md": ""}, false, 2, []string{"order-list", "order-limit", "port-setting", "db-setting"}},
	} {
		t.Run(name, func(t *testing.T) {
			r := analyzedAgain(t, lastReport(t, c.last), documented(c.change), analyse)
			r.job.AllowModelReview = !c.off
			r.all()
			d, p := r.docs["documents"], r.parts["documents"]
			if len(r.model.of("documents")) != 0 || p.Status != "done" || p.Reason != "" || d.Condition != ReasonDocumentsUnchanged || d.Why != ReasonDocumentsUnchanged {
				t.Errorf("%d conversations, %s %q %s", len(r.model.of("documents")), p.Status, p.Reason, d.Condition)
			}
			if len(p.Lists["files"]) != c.files || !slices.Equal(entryIDs(p.Lists["promises"]), c.promise) {
				t.Errorf("%v %v", p.Lists["files"], p.Lists["promises"])
			}
			if p.Lists["promises"][1]["location"] != "README.md:5-6" || p.Lists["promises"][0]["kind"] != "feature" {
				t.Errorf("%v", p.Lists["promises"])
			}
			if !c.off && !slices.Equal(r.model.of("conformance")[0].share(), c.promise) {
				t.Errorf("compared %v", r.model.of("conformance")[0].share())
			}
			r.inSource()
		})
	}
}

// TC-1897: with one document changed and one new, the others and their
// promises are recorded from the start. The promises of the changed one are
// shown to be found again: the one that is still there keeps its id, and the
// one that is not is asked for once and lowers nothing.
func TestOnlyChangedDocumentsAreReadAgain(t *testing.T) {
	files := documented(map[string]string{"docs/setup.md": strings.Repeat("new\n", 6), "docs/export.md": "a\nb\n"})
	r := analyzedAgain(t, lastReport(t, nil), files, playing("documents", func(c *chat) opencode.Reply {
		if got := c.use("records", object{}); !strings.Contains(got, `"order-limit"`) || !strings.Contains(got, `"docs/meetings/"`) || strings.Contains(got, `"port-setting"`) || strings.Contains(got, `"docs/setup.md"`) {
			t.Errorf("recorded at the start: %s", got)
		}
		c.record("files", object{"path": "docs/setup.md", "result": "read", "note": "설정"})
		c.record("promises", object{"id": "port-setting", "kind": "setting", "text": "PORT로 포트를 정한다", "location": "docs/setup.md:2"})
		text, refused := c.try("finish", object{"status": "done"})
		if !refused {
			t.Error("the new document is not asked for")
		}
		has(t, "the refusal", text, "docs/export.md", "db-setting", "DB_NAME으로 DB를 정한다")
		hasNot(t, "the refusal", text, "port-setting", "order-list")
		c.record("files", object{"path": "docs/export.md", "result": "read", "note": "내보내기"})
		c.record("promises", object{"id": "export-csv", "kind": "feature", "text": "CSV로 내보낸다", "location": "docs/export.md:1"})
		return c.finish("done", "", "")
	}))
	r.all()
	d, p := r.docs["documents"], r.parts["documents"]
	if p.Status != "done" || d.Condition != "" || !slices.Equal(entryIDs(p.Lists["promises"]), []string{"order-list", "order-limit", "port-setting", "export-csv"}) || len(p.Lists["files"]) != 5 {
		t.Errorf("%s %q %v %v", p.Status, p.Reason, p.Lists["promises"], p.Lists["files"])
	}
	told := r.model.of("documents")[0].texts[0]
	has(t, "the stage", told, "docs/setup.md 바뀜", "docs/export.md 새로 생김", "이미 기록되어 있는 문서 3개", "약속 2개", `"location":"docs/setup.md:4"`, `"id":"db-setting"`)
	hasNot(t, "the stage", told, "week.md 바뀜", "README.md 바뀜")
	r.inSource()

	// A document nobody reads again keeps the stage from being done, and what
	// it promised stays.
	r = analyzedAgain(t, lastReport(t, nil), documented(map[string]string{"docs/setup.md": "one\ntwo\n"}), playing("documents", func(c *chat) opencode.Reply {
		return c.finish("partial", "시간이 모자랐다", "")
	}))
	r.run(stageTask("environment"))
	r.run(stageTask("documents"))
	if p := r.parts["documents"]; p.Status != "partial" || !slices.Equal(entryIDs(p.Lists["promises"]), []string{"order-list", "order-limit", "port-setting", "db-setting"}) || p.Lists["promises"][2]["location"] != "docs/setup.md:2" {
		t.Errorf("%s %q %v", p.Status, p.Reason, p.Lists["promises"])
	}
	r.inSource()
}

// TC-1898: a document that is gone takes its record with it. Its promises are
// shown as such, and none of them is left with a place that is not there.
func TestPromisesOfADocumentThatIsGone(t *testing.T) {
	for name, c := range map[string]struct {
		change map[string]string
		turn   func(c *chat) opencode.Reply
		want   []string
	}{
		"not made anywhere": {map[string]string{"docs/setup.md": ""}, func(c *chat) opencode.Reply {
			if text, refused := c.try("finish", object{"status": "done"}); !refused || !strings.Contains(text, "port-setting") || !strings.Contains(text, "db-setting") {
				t.Errorf("not asked: %s", text)
			}
			return c.finish("done", "", "")
		}, []string{"order-list", "order-limit"}},
		"moved to another": {map[string]string{"docs/setup.md": "", "docs/settings.md": "a\nb\nc\n"}, func(c *chat) opencode.Reply {
			c.record("files", object{"path": "docs/settings.md", "result": "read", "note": "설정"})
			c.record("promises", object{"id": "port-setting", "kind": "setting", "text": "PORT로 포트를 정한다", "location": "docs/settings.md:2"},
				object{"id": "db-setting", "kind": "setting", "text": "DB_NAME으로 DB를 정한다", "location": "docs/settings.md:3"})
			return c.finish("done", "", "")
		}, []string{"order-list", "order-limit", "port-setting", "db-setting"}},
		"the conversation broke off": {map[string]string{"docs/setup.md": ""}, func(*chat) opencode.Reply {
			return opencode.Reply{Reason: "model_unavailable"}
		}, []string{"order-list", "order-limit"}},
	} {
		t.Run(name, func(t *testing.T) {
			r := analyzedAgain(t, lastReport(t, nil), documented(c.change), playing("documents", c.turn))
			r.all()
			p := r.parts["documents"]
			if !slices.Equal(entryIDs(p.Lists["promises"]), c.want) || slices.ContainsFunc(p.Lists["files"], func(e map[string]any) bool { return e["path"] == "docs/setup.md" }) {
				t.Errorf("%s %v %v", p.Status, p.Lists["promises"], p.Lists["files"])
			}
			if want := map[bool]string{true: "not_done", false: "done"}[name == "the conversation broke off"]; p.Status != want {
				t.Errorf("%s %s", p.Status, p.Reason)
			}
			has(t, "the stage", r.model.of("documents")[0].texts[0], "docs/setup.md 없어짐", `"id":"port-setting"`)
			r.inSource()
		})
	}
	// A folder recorded as one is read again when a file in it changes, and a
	// line past the end of an unchanged document is its last.
	folder := func(a *report.Analysis) {
		a.Stages[0].Records["files"] = append(a.Stages[0].Records["files"][2:], map[string]any{"path": "README.md", "result": "read", "note": "기능"}, map[string]any{"path": "docs/", "result": "read", "note": "설정과 회의록"})
		a.Promises[0].Location.StartLine, a.Promises[0].Location.EndLine = 11, 40
	}
	r := analyzedAgain(t, lastReport(t, folder), documented(map[string]string{"docs/setup.md": "x\n"}), playing("documents", func(c *chat) opencode.Reply {
		if text, _ := c.try("finish", object{"status": "done"}); !strings.Contains(text, "다시 읽지 않은 바뀐 문서: docs/") {
			t.Errorf("%s", text)
		}
		c.record("files", object{"path": "docs", "result": "read", "note": "설정과 회의록"})
		c.record("promises", object{"id": "port-setting", "kind": "setting", "text": "PORT로 포트를 정한다", "location": "docs/setup.md:1"})
		return c.finish("done", "", "")
	}))
	r.run(stageTask("environment"))
	r.run(stageTask("documents"))
	if p := r.parts["documents"]; p.Status != "done" || len(p.Lists["files"]) != 4 || p.Lists["promises"][0]["location"] != "README.md:11-12" {
		t.Errorf("%s %q %v %v", p.Status, p.Reason, p.Lists["files"], p.Lists["promises"])
	}
	r.inSource()
}

// TC-1899: where it is not known which documents changed, or the last analysis
// did not get through them, all of them are read. The promises are shown with
// their ids, those not recorded again are asked for once, and one whose
// document nobody opened stays.
func TestDocumentsAreAllReadWhenTheChangesAreNotKnown(t *testing.T) {
	for name, c := range map[string]struct {
		last   func(*report.Analysis)
		saved  func(*checklist.Saved)
		change map[string]string
		why    string
	}{
		"nothing to compare with": {nil, func(s *checklist.Saved) { s.Compared = false }, nil, "알 수 없다"},
		"more files than told":    {nil, func(s *checklist.Saved) { s.MoreChanges = 1 }, nil, "알 수 없다"},
		"the last did not finish": {func(a *report.Analysis) { a.Stages[0].Status = "partial" }, nil, nil, "끝까지 읽지 못했다"},
		"the settings changed":    {nil, nil, map[string]string{reposettings.FileName: "exclude: [app]\n"}, "저장소 설정"},
		"another form":            {func(a *report.Analysis) { a.Promises[2].Kind = "slogan" }, nil, nil, "기록 양식이 바뀌었다"},
	} {
		t.Run(name, func(t *testing.T) {
			r := analyzedAgain(t, lastReport(t, c.last), documented(c.change), playing("documents", func(c *chat) opencode.Reply {
				if got := c.use("records", object{}); strings.Contains(got, `"order-list"`) || strings.Contains(got, "README.md") {
					t.Errorf("recorded at the start: %s", got)
				}
				c.record("files", object{"path": "README.md", "result": "read", "note": "기능"})
				c.record("promises", object{"id": "order-list", "kind": "feature", "text": "주문 목록을 보인다", "location": "README.md:3"})
				text, refused := c.try("finish", object{"status": "done"})
				if !refused {
					t.Error("not asked for the others")
				}
				has(t, "the question", text, "order-limit", "port-setting", "db-setting")
				hasNot(t, "the question", text, "order-list:")
				return c.finish("done", "", "")
			}))
			if c.saved != nil {
				c.saved(r.job.Checklist)
			}
			r.run(stageTask("environment"))
			r.run(stageTask("documents"))
			p := r.parts["documents"]
			// README.md was read and does not say order-limit any more, and the
			// form has no place for a promise of a kind it does not know.
			want := []string{"order-list", "port-setting", "db-setting"}
			if name == "another form" {
				want = []string{"order-list", "db-setting"}
			}
			if p.Status != "done" || !slices.Equal(entryIDs(p.Lists["promises"]), want) || len(p.Lists["files"]) != 1 {
				t.Errorf("%s %q %v", p.Status, p.Reason, p.Lists["promises"])
			}
			has(t, "the stage", r.model.of("documents")[0].texts[0], c.why, "지난 분석의 약속 4개", `"id":"order-limit"`)
		})
	}
	// The form takes no more promises than sixty, however many are left.
	full := func(a *report.Analysis) {
		a.Stages[0].Status = "partial"
		for i := range 60 - len(a.Promises) {
			p := a.Promises[2]
			p.ID = "setting-" + string(rune('a'+i/26)) + string(rune('a'+i%26))
			a.Promises = append(a.Promises, p)
		}
	}
	r := analyzedAgain(t, lastReport(t, full), documented(nil), playing("documents", func(c *chat) opencode.Reply {
		c.record("files", object{"path": "CHANGELOG.md", "result": "skipped", "note": "변경 이력이다"})
		c.record("promises", object{"id": "new-one", "kind": "feature", "text": "새 기능", "location": "README.md:3"}, object{"id": "new-two", "kind": "feature", "text": "새 기능", "location": "README.md:4"})
		c.try("finish", object{"status": "done"})
		return c.finish("done", "", "")
	}))
	r.run(stageTask("environment"))
	r.run(stageTask("documents"))
	if n := len(r.parts["documents"].Lists["promises"]); n != 60 {
		t.Errorf("%d promises", n)
	}
}

// TC-1900: a conversation is told which of the checks it is handed the last
// analysis could not make, and why; the build stage is told of all of them, to
// prepare what it can. It is told only.
func TestStagesAreToldWhatCouldNotBeTried(t *testing.T) {
	r := analyzedAgain(t, lastReport(t, nil), documented(nil), analyse)
	r.h.cfg.Limits.Batch = 2
	r.spaces.answers["pytest"], r.spaces.code["pytest"] = "11 passed, 1 failed\n", 1
	for i := range 10 { // enough for a second conversation of the app stage
		r.job.Checklist.Items = append(r.job.Checklist.Items, savedItem("item-"+string(rune('c'+i)), "app/main.py:4"))
	}
	r.all()
	const head = "지난 분석이 해 보지 못한 것"
	has(t, "the build stage", r.model.of("build")[0].texts[0], "Chromium을 받지 못했다", "가입 메일을 연다", "메일 테스트", "메일 서버가 없어 멈췄다", "DB 서버가 없다", "부하를 걸 주소가 없다")
	app := r.model.of("app")
	has(t, "item-a", app[0].texts[0], head, "item-a", "가입 메일을 연다", "Chromium을 받지 못했다")
	hasNot(t, "the other items", app[1].texts[0], head, "Chromium을 받지 못했다")
	// The tests nobody could run are told until a run is recorded.
	test := r.model.of("test")
	has(t, "the first tests", test[0].texts[0], head, "메일 테스트", "메일 서버가 없어 멈췄다")
	hasNot(t, "the next tests", test[1].texts[0], head)
	for _, c := range r.model.of("conformance") {
		if mine := slices.Contains(c.share(), "db-setting"); mine != strings.Contains(c.texts[0], "DB 서버가 없다") {
			t.Errorf("%v: told %v", c.share(), !mine)
		}
	}
	has(t, "the load stage", r.model.of("load")[0].texts[0], head, "부하를 걸 주소가 없다")
	for _, id := range []string{"environment", "static_analysis", "structure", "summary"} {
		hasNot(t, id, r.model.of(id)[0].texts[0], head, "Chromium을 받지 못했다")
	}
	// The records of this analysis alone decide.
	if p := r.parts["app"]; p.Status != "done" {
		t.Errorf("%s %s", p.Status, p.Reason)
	}
}

// TC-1892: what the last analysis left is in the record of the environment
// stage and of no other, and it is what every stage went by. Without one the
// stages do as they did before.
func TestTheLastAnalysisIsRecordedOnce(t *testing.T) {
	r := analyzedAgain(t, lastReport(t, nil), documented(nil), analyse)
	r.all()
	for id, d := range r.docs {
		if (d.Earlier != nil) != (id == "environment") {
			t.Errorf("%s: %+v", id, d.Earlier)
		}
	}
	e := r.docs["environment"].Earlier
	if e == nil || e.RunID != "run_last" || e.FinishedAt != "2026-12-22T03:00:00Z" || !e.Compared || len(e.Blockers) != 2 || len(e.Documents.Promises) != 4 || len(e.NotTried) != 4 {
		t.Errorf("%+v", e)
	}
	for _, change := range []func(*checklist.Saved){func(s *checklist.Saved) { s.Compared = false }, func(s *checklist.Saved) { s.MoreChanges = 3 }} {
		r := analyzedAgain(t, lastReport(t, nil), documented(nil), analyse)
		change(r.job.Checklist)
		r.run(stageTask("environment"))
		if r.docs["environment"].Earlier.Compared {
			t.Error("compared without knowing every change")
		}
	}

	none := analyzedAgain(t, []byte(`{"run_id":"run_last"}`), documented(nil), analyse)
	none.all()
	if d, p := none.docs["environment"], none.parts["documents"]; d.Earlier != nil || p.Status != "done" || !slices.Equal(entryIDs(p.Lists["promises"]), []string{"promise-1", "promise-2", "promise-3"}) {
		t.Errorf("%+v %s %v", d.Earlier, p.Status, p.Lists["promises"])
	}
	if p := none.parts["build"]; p.Status != "done" {
		t.Errorf("%s %s", p.Status, p.Reason)
	}
	for _, c := range none.model.chats {
		hasNot(t, c.stage, c.texts[0], "지난 분석에서 막힌 곳 ", "지난 분석이 해 보지 못한 것")
	}
}

// TC-1893, TC-1897: with little time left nothing of the last analysis holds a
// conversation back, and one that says the stage cannot be done is not asked.
func TestFinishIsNotHeldBackForTheLastAnalysisWithoutTime(t *testing.T) {
	left := []guide.Entry{{"id": "mail-server", "title": "메일", "reason": "없다", "unblock": "x"}}
	for _, c := range []struct {
		stage, status string
		left          time.Duration
		refused       int
	}{
		{"build", "done", time.Hour, 1}, {"build", "partial", time.Hour, 1}, {"build", "not_done", time.Hour, 0}, {"build", "not_applicable", time.Hour, 0},
		{"build", "done", retryTime, 1}, {"build", "partial", retryTime - time.Second, 0}, {"documents", "done", time.Hour, 1}, {"documents", "done", time.Minute, 0},
	} {
		p, _ := testPen(t, c.stage)
		p.unanswered = func() []guide.Entry { return left }
		p.left = func() time.Duration { return c.left }
		n := 0
		for ; p.finished() == nil && n < 5; n++ {
			call(t, p, "finish", object{"status": c.status, "reason": "까닭", "unblock": "할 일"})
		}
		if n-1 != c.refused {
			t.Errorf("%s said %s with %s left: sent back %d times", c.stage, c.status, c.left, n-1)
		}
	}
	// Only a question is no reason to call the stage done in part.
	p, _ := testPen(t, "documents")
	p.unanswered = func() []guide.Entry {
		return []guide.Entry{{"id": "port-setting", "text": "PORT로 정한다", "location": "docs/setup.md:4"}}
	}
	r := call(t, p, "finish", object{"status": "done"})
	has(t, "the question", r.Text, "port-setting", "PORT로 정한다", "docs/setup.md:4")
	hasNot(t, "the question", r.Text, "partial")
	if r := call(t, p, "finish", object{"status": "done"}); r.IsError {
		t.Errorf("asked twice: %s", r.Text)
	}
}

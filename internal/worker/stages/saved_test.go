package stages

import (
	"slices"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/checklist"
	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/guide"
	"github.com/jihoon22-lee/CODEYE/internal/worker/opencode"
)

func savedItem(id, location string) checklist.Item {
	return checklist.Item{ID: id, Kind: "api", Name: "주문 " + id, HowToCheck: "보내고 답을 본다", Location: location, Origin: checklist.ByAnalysis}
}

// savedList is a project's list as a second analysis receives it.
func savedList(change func(*checklist.Saved)) *checklist.Saved {
	s := &checklist.Saved{Revision: 3, Complete: true, Compared: true, Changes: []checklist.FileChange{}, Content: checklist.Content{
		Items: []checklist.Item{savedItem("item-a", "app/main.py:4"), savedItem("item-b", "app/store.py:2-90")},
		Recipes: []checklist.Recipe{{ComponentID: "shop", Install: "pip install", Start: "serve", Settings: []string{"DB_NAME"}, Services: []string{}, Origin: checklist.ByUser,
			Change: &checklist.RecipeChange{Fields: []string{"start"}, Failed: []checklist.FailedCommand{}}}},
	}.Whole()}
	if change != nil {
		change(s)
	}
	return s
}

// savedRig is an attempt of a project that keeps saved. The model of the
// other stages goes on with the eight items of analyse: what it says of an
// item this list does not have is refused.
func savedRig(t *testing.T, saved *checklist.Saved, turn func(c *chat) opencode.Reply) *rig {
	t.Helper()
	r := newRig(t, testBase(), Limits{}, turn)
	r.job.Checklist, r.model.lenient = saved, true
	return r
}

func entryIDs(l []map[string]any) []string {
	var out []string
	for _, e := range l {
		id, _ := e["id"].(string)
		out = append(out, id)
	}
	return out
}

// TC-1732: a second analysis begins its checklist with the saved items
// recorded, is told what changed in the project since, which items have to
// be found again and which a person took out, and leaves the list as it is
// now. A person's words stay.
func TestChecklistStartsFromTheSavedList(t *testing.T) {
	saved := savedList(func(s *checklist.Saved) {
		mine, added := savedItem("mine", "app/main.py:7"), savedItem("added", "")
		mine.Edited, added.Origin = true, checklist.ByUser
		gone := savedItem("gone", "app/main.py:30")
		gone.Origin, gone.Missing = checklist.ByUser, "화면이 없다"
		s.Items = append(s.Items, mine, added, savedItem("lost", "app/export.py:3"), gone)
		s.Removed = []checklist.Removed{{Item: savedItem("unwanted", "app/main.py:2"), Reason: "쓰지 않는 기능", RemovedBy: checklist.ByUser}, {Item: savedItem("old", ""), Reason: "x", RemovedBy: checklist.ByAnalysis}}
		s.Changes, s.MoreChanges = []checklist.FileChange{{Path: "app/export.py", Kind: checklist.FileRemoved}, {Path: "app/main.py", Kind: checklist.FileChanged}}, 4
	})
	r := savedRig(t, saved, func(c *chat) opencode.Reply {
		if c.stage != "checklist" {
			return analyse(c)
		}
		if got := c.use("records", object{"list": "items"}); !strings.Contains(got, `"item-a"`) || !strings.Contains(got, `"mine"`) || strings.Contains(got, `"lost"`) {
			t.Errorf("recorded at the start: %s", got)
		}
		if text, refused := c.try("record", object{"list": "items", "entry": object{"id": "unwanted", "kind": "api", "name": "x", "how_to_check": "x", "location": "app/main.py:1"}}); !refused || !strings.Contains(text, "사용자가 뺀 항목") || !strings.Contains(text, "쓰지 않는 기능") {
			t.Errorf("an item a person took out: %s", text)
		}
		if text := c.use("record", object{"list": "items", "entry": object{"id": "mine", "kind": "screen", "name": "다른 이름", "how_to_check": "다른 방법", "location": "app/main.py:9"}}); !strings.Contains(text, "사람이 적은") {
			t.Errorf("an item a person wrote: %s", text)
		}
		c.record("removed", object{"id": "lost", "reason": "내보내기 코드가 없어졌다"})
		if text, refused := c.try("finish", object{"status": "done"}); !refused || !strings.Contains(text, "added") {
			t.Errorf("finished with an item left to find: %s", text)
		}
		c.record("items", object{"id": "added", "kind": "api", "name": "x", "how_to_check": "x", "location": "app/main.py:20"})
		return c.finish("done", "", "")
	})
	r.all()
	d, p := r.docs["checklist"], r.parts["checklist"]
	if p.Status != "done" || !slices.Equal(entryIDs(p.Lists["items"]), []string{"item-a", "item-b", "mine", "added"}) || !slices.Equal(entryIDs(p.Lists["removed"]), []string{"lost"}) {
		t.Errorf("%s %s: items %v, removed %v", p.Status, p.Reason, entryIDs(p.Lists["items"]), entryIDs(p.Lists["removed"]))
	}
	if b, mine := p.Lists["items"][1], p.Lists["items"][2]; b["location"] != "app/store.py:2-20" || mine["name"] != "주문 mine" || mine["location"] != "app/main.py:9" {
		t.Errorf("%v %v", b, mine)
	}
	if d.Saved == nil || d.Saved.Revision != 3 || !slices.Equal(d.Saved.Items, []string{"item-a", "item-b", "mine", "added", "lost", "gone"}) {
		t.Errorf("the record's saved list %+v", d.Saved)
	}
	told := r.model.of("checklist")[0].texts[0]
	for _, want := range []string{"저장된 점검 목록 3개", "위치를 다시 찾아야 하는 항목 2개", "지난 분석이 코드에서 찾지 못한 항목 1개", "화면이 없다", "사용자가 뺀 항목 1개", "쓰지 않는 기능",
		"지난 분석 뒤 달라진 파일 6개", "app/main.py 바뀜", "app/export.py 없어짐", "나머지 4개"} {
		if !strings.Contains(told, want) {
			t.Errorf("the stage is not told %q", want)
		}
	}
	for id, d := range r.docs {
		if (d.Saved != nil) != (id == "checklist") {
			t.Errorf("%s: saved %+v", id, d.Saved)
		}
	}
}

// TC-1732: a run narrowed to some folders works with the items whose place
// is in them; the id of another item is not used for something else.
func TestNarrowedRunUsesTheItemsInItsScope(t *testing.T) {
	saved := savedList(func(s *checklist.Saved) {
		s.Items = append(s.Items, savedItem("docs", "README.md:3"), savedItem("added", ""))
		s.Changes = []checklist.FileChange{{Path: "README.md", Kind: checklist.FileChanged}, {Path: "app/main.py", Kind: checklist.FileChanged}}
	})
	files := newPlaces(testSnapshot(t, testProject))
	l := newKept(saved, domain.Scope{Kind: "paths", Paths: []string{"app"}}, files)
	var ids []string
	for _, e := range l.start.Entries {
		ids = append(ids, e.Str("id"))
	}
	if !slices.Equal(ids, []string{"item-a", "item-b"}) || !slices.Equal(l.start.Find, []string{"added"}) || !strings.Contains(l.start.Refuse["docs"], "볼 범위 밖") {
		t.Errorf("%+v", l.start)
	}
	var f facts
	l.tell(domain.StageChecklist, &f)
	if text := factsText(f, 1<<20); strings.Contains(text, "README.md") || !strings.Contains(text, "달라진 파일 1개") {
		t.Errorf("%s", text)
	}
}

// TC-1733: when no file changed since an analysis went through the whole
// list, the stage takes the list as it is without a conversation, also where
// the model cannot be used. Anything left open calls the model.
func TestUnchangedProjectKeepsTheListWithoutTheModel(t *testing.T) {
	r := savedRig(t, savedList(nil), analyse)
	r.all()
	d, p := r.docs["checklist"], r.parts["checklist"]
	if len(r.model.of("checklist")) != 0 || p.Status != guide.StatusDone || p.Reason != "" || d.Condition != ReasonListUnchanged || d.Why != ReasonListUnchanged || r.result["checklist"].Status != domain.TaskSucceeded {
		t.Errorf("%d conversations, %s %q %s", len(r.model.of("checklist")), p.Status, p.Reason, d.Condition)
	}
	if !slices.Equal(entryIDs(p.Lists["items"]), []string{"item-a", "item-b"}) || d.Saved == nil {
		t.Errorf("items %v", p.Lists["items"])
	}
	// The run's screen is told that the stage is done, and of no conversation (TC-1774).
	if r.result["checklist"].RecordStatus != guide.StatusDone || len(r.told["checklist"]) != 0 {
		t.Errorf("the task says %q, conversations %v", r.result["checklist"].RecordStatus, r.told["checklist"])
	}
	if got := r.model.of("code_review")[0].share(); !slices.Equal(got, []string{"item-a", "item-b"}) {
		t.Errorf("the review is handed %v", got)
	}

	off := savedRig(t, savedList(nil), analyse)
	off.job.AllowModelReview = false
	off.all()
	if p := off.parts["checklist"]; p.Status != guide.StatusDone || len(off.model.chats) != 0 {
		t.Errorf("without the model: %s", p.Status)
	}

	files := newPlaces(r.job.Snapshot)
	for name, change := range map[string]func(*checklist.Saved){
		"a file changed":             func(s *checklist.Saved) { s.Changes = []checklist.FileChange{{Path: "x", Kind: checklist.FileRemoved}} },
		"nothing to compare with":    func(s *checklist.Saved) { s.Compared = false },
		"the list was not finished":  func(s *checklist.Saved) { s.Complete = false },
		"an item without a place":    func(s *checklist.Saved) { s.Items = append(s.Items, savedItem("added", "")) },
		"an empty list":              func(s *checklist.Saved) { s.Items = nil },
		"only items out of the code": func(s *checklist.Saved) { s.Items = s.Items[:1]; s.Items[0].Missing = "없다" },
	} {
		if newKept(savedList(change), domain.Scope{Kind: "full"}, files).unchanged() {
			t.Errorf("%s: the model is not asked", name)
		}
	}
	if (*kept)(nil).unchanged() {
		t.Error("no saved list, yet unchanged")
	}
}

// TC-1733: a conversation that breaks off before its first record leaves
// the stage not done, and the stages after it still have the saved list.
func TestSavedListSurvivesABrokenConversation(t *testing.T) {
	r := savedRig(t, savedList(func(s *checklist.Saved) { s.Compared = false }), func(c *chat) opencode.Reply {
		if c.stage == "checklist" {
			return opencode.Reply{Reason: "model_unavailable"}
		}
		return analyse(c)
	})
	r.all()
	p := r.parts["checklist"]
	if p.Status != guide.StatusNotDone || r.result["checklist"].Status != domain.TaskFailed || len(p.Lists["items"]) != 2 {
		t.Errorf("%s %s, task %+v, %d items", p.Status, p.Reason, r.result["checklist"], len(p.Lists["items"]))
	}
	if !strings.Contains(r.model.of("checklist")[0].texts[0], "견줄 지난 스냅샷이 없다") {
		t.Error("the stage is not told that nothing could be compared")
	}
	if got := r.model.of("code_review"); len(got) != 1 || !slices.Equal(got[0].share(), []string{"item-a", "item-b"}) {
		t.Errorf("%d reviews", len(got))
	}
}

// TC-1734: the environment stage is told the component ids the saved
// recipes use, and the build stage the recipes, whose words are a person's
// and what the last analysis had to change.
func TestSavedRecipesReachTheirStages(t *testing.T) {
	r := savedRig(t, savedList(nil), analyse)
	r.all()
	if told := r.model.of("environment")[0].texts[0]; !strings.Contains(told, "저장된 실행 방법의 구성 요소") || !strings.Contains(told, "\nshop\n") {
		t.Error("the environment stage is not told the ids")
	}
	told := r.model.of("build")[0].texts[0]
	for _, want := range []string{"저장된 실행 방법 1개", `{"component_id":"shop","install":"pip install","settings":["DB_NAME"],"start":"serve"}`, "사람이 고친 방법"} {
		if !strings.Contains(told, want) {
			t.Errorf("the build stage is not told %q", want)
		}
	}
	for _, id := range []string{"documents", "test", "app"} {
		if strings.Contains(r.model.of(id)[0].texts[0], "저장된 실행 방법") {
			t.Errorf("%s is told the saved recipes", id)
		}
	}
}

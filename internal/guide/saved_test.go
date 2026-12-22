package guide

import (
	"slices"
	"strings"
	"testing"
)

func startItem(id, location string) Entry {
	return Entry{"id": id, "kind": "feature", "name": id, "how_to_check": "부르고 답을 본다", "location": location}
}

// TC-1732: a stage that starts from a kept list has its entries from the
// first moment. A person's words stay whatever the model writes, an id a
// person took out is refused with the reason, and an entry whose place has
// to be found again is done once it is recorded or taken out.
func TestStageStartsFromAKeptList(t *testing.T) {
	r := example(t)
	place := r.List("checklist.items")[0].Str("location")
	b, h, _ := bookAt(t, "checklist", nil)
	b.Start(Start{List: "items",
		Entries: []Entry{startItem("kept", place), startItem("theirs", place), startItem("broken", "no place")},
		Find:    []string{"lost"}, Gone: []string{"gone"},
		Own:    map[string]Entry{"theirs": {"name": "사람의 이름", "how_to_check": "사람의 방법", "kind": "api"}},
		Refuse: map[string]string{"out": "사용자가 뺀 항목이다. 필요 없다"}, Most: 6})
	if got := fields(b.Lists()["items"], "id"); !slices.Equal(got, []string{"kept", "theirs"}) {
		t.Fatalf("starts with %v", got)
	}
	if got := b.Unfound(); !slices.Equal(got, []string{"lost", "broken"}) || b.Recorded() != 0 {
		t.Errorf("to find %v, %d recorded", got, b.Recorded())
	}
	out, faults, _ := h.Record("items", raw(t, startItem("theirs", place)))
	if e := b.Lists()["items"][1]; len(faults) > 0 || !out.Replaced || !out.Own || e.Str("name") != "사람의 이름" || e.Str("how_to_check") != "사람의 방법" || e.Str("kind") != "api" || e.Str("location") != place {
		t.Errorf("%+v %s, kept %v", out, texts(faults), e)
	}
	if out, faults, _ := h.Record("items", raw(t, startItem("kept", place))); len(faults) > 0 || out.Own {
		t.Errorf("an analysis's own item: %+v %s", out, texts(faults))
	}
	if _, faults, _ := h.Record("items", raw(t, startItem("out", place))); len(faults) != 1 || faults[0].Field != "id" || !strings.Contains(faults[0].Text, "사용자가 뺀 항목") {
		t.Errorf("an id a person took out: %v", faults)
	}
	// One is found again, the other is not there any more; one the last
	// analysis missed may come back or stay away.
	if out, faults, _ := h.Record("removed", raw(t, Entry{"id": "lost", "reason": "코드가 없다"})); len(faults) > 0 || out.Dropped {
		t.Errorf("%+v %s", out, texts(faults))
	}
	if _, faults, _ := h.Record("items", raw(t, startItem("broken", place))); len(faults) > 0 {
		t.Error(texts(faults))
	}
	if got := b.Unfound(); len(got) != 0 || len(b.Lists()["removed"]) != 1 {
		t.Errorf("still to find %v, removed %v", got, b.Lists()["removed"])
	}
	for _, id := range []string{"gone", "new-a", "new-b"} {
		if _, faults, _ := h.Record("items", raw(t, startItem(id, place))); len(faults) > 0 {
			t.Error(texts(faults))
		}
	}
	if _, faults, _ := h.Record("items", raw(t, startItem("new-c", place))); len(faults) != 1 || !strings.Contains(faults[0].Text, "6개까지") {
		t.Errorf("past the most a list holds: %v", faults)
	}
	if _, faults, _ := h.Record("items", raw(t, startItem("new-b", place))); len(faults) > 0 {
		t.Errorf("an entry again in a full list: %s", texts(faults))
	}
}

// TC-1732: entries a stage started with are no work of it. A conversation
// cut before its first record leaves the stage not done; one that found
// nothing to change ends as it says, and an unanswered entry lowers it.
func TestSettlingAKeptList(t *testing.T) {
	p, r := pack(t), example(t)
	st := p.Stage("checklist")
	lists := map[string][]Entry{"items": r.List("checklist.items"), "removed": {}}
	done := []Turn{{Finish: &Proposal{Status: StatusDone}}}
	for name, c := range map[string]struct {
		r      Records
		status string
		reason string
	}{
		"nothing to change":     {Records{Turns: done, Untouched: true}, StatusDone, ""},
		"cut before a record":   {Records{Turns: []Turn{{Cut: "모델이 답하지 않았다"}}, Untouched: true}, StatusNotDone, "모델이 답하지 않았다"},
		"cut after a record":    {Records{Turns: []Turn{{Cut: "모델이 답하지 않았다"}}}, StatusPartial, "모델이 답하지 않았다"},
		"an entry not answered": {Records{Turns: done, Unfound: []string{"export-xml"}}, StatusPartial, "위치를 다시 찾지 않은 항목: export-xml"},
	} {
		c.r.Lists = lists
		if got := p.Settle(st, r, c.r); got.Status != c.status || got.Reason != c.reason {
			t.Errorf("%s: %+v", name, got.Proposal)
		}
	}
}

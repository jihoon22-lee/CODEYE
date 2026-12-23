package guide

import (
	"slices"
	"strings"
	"testing"
)

func blocker(id, reason string) Entry {
	return Entry{"id": id, "title": "막힌 " + id, "reason": reason, "unblock": "준비한다"}
}

// earlierBuild is the build stage of the example after an analysis that left
// two blockers.
func earlierBuild(t *testing.T) (*Book, *Hand, *Result) {
	t.Helper()
	b, h, r := bookAt(t, "build", nil)
	r.Earlier.Blockers = []Entry{blocker("mail-server", "이미지가 없다"), blocker("old-python", "3.8이 없다")}
	command(b, "C900", 1)
	command(b, "C901", 0)
	return b, h, r
}

// TC-1894: only what kept the last analysis from going on can be cleared, one
// that works by a command that shows it, and an entry is in one of the two
// lists.
func TestEarlierBlockerIsClearedWithACommand(t *testing.T) {
	b, h, _ := earlierBuild(t)
	clear := func(id, result string, evidence ...any) Entry {
		e := Entry{"id": id, "result": result, "reason": "다시 해 보았다"}
		if evidence != nil {
			e["evidence"] = evidence
		}
		return e
	}
	for name, c := range map[string]struct {
		entry Entry
		want  string
	}{
		"not one of the last analysis":    {clear("redis-missing", "works", "C901"), "id: 지난 분석의 막힌 곳이 아니다"},
		"nothing to show it works":        {clear("mail-server", "works"), "evidence: 꼭"},
		"an empty list of commands":       {clear("mail-server", "works", []any{}...), "evidence"},
		"a command that failed":           {clear("mail-server", "works", "C900"), "evidence: 종료 코드 0으로 끝난 명령이 없다"},
		"a command nobody ran":            {clear("mail-server", "works", "C999"), "evidence[0]: C999은 명령 기록에 없다"},
		"a command that says nothing":     {clear("mail-server", "not_needed", "C999"), "evidence[0]: C999은 명령 기록에 없다"},
		"a result the form does not have": {clear("mail-server", "gone", "C901"), "result"},
	} {
		if _, faults, err := h.Record("cleared", raw(t, c.entry)); err != nil || !strings.Contains(texts(faults), c.want) {
			t.Errorf("%s: %q does not say %q (%v)", name, texts(faults), c.want, err)
		}
	}
	lists := func() string {
		l := b.Lists()
		return strings.Join(fields(l["blockers"], "id"), " ") + "|" + strings.Join(fields(l["cleared"], "id"), " ")
	}
	record := func(list string, e Entry, want string) {
		t.Helper()
		out, faults, err := h.Record(list, raw(t, e))
		if err != nil || len(faults) > 0 || out.Dropped {
			t.Fatalf("%+v %s %v", out, texts(faults), err)
		}
		if got := lists(); got != want {
			t.Errorf("blockers|cleared %q, want %q", got, want)
		}
	}
	record("cleared", clear("mail-server", "works", "C900", "C901"), "|mail-server")
	record("cleared", clear("old-python", "not_needed"), "|mail-server old-python")
	record("blockers", blocker("mail-server", "다시 막혔다"), "mail-server|old-python")
	record("cleared", clear("mail-server", "works", "C901"), "|old-python mail-server")
	// A blocker of this analysis has nothing to do with the last one.
	record("blockers", blocker("redis-missing", "Redis가 없다"), "redis-missing|old-python mail-server")
}

// TC-1893: a build stage is not done while something the last analysis was
// stopped by is neither recorded again nor cleared, and it says what.
func TestEarlierBlockersNeedAnAnswer(t *testing.T) {
	p, r := pack(t), example(t)
	r.Earlier.Blockers = []Entry{blocker("mail-server", "이미지가 없다"), blocker("old-python", "3.8이 없다")}
	st := p.Stage("build")
	done, partial := finish(StatusDone, "", ""), finish(StatusPartial, "메일을 보내 보지 못했다", "")
	cleared := func(ids ...string) (out []Entry) {
		for _, id := range ids {
			out = append(out, Entry{"id": id, "result": "not_needed", "reason": "쓰지 않는다"})
		}
		return out
	}
	for name, c := range map[string]struct {
		blockers, cleared []Entry
		finish            *Proposal
		open              string
		status, why       string
		reason            string
	}{
		"said nothing":   {nil, nil, done, "mail-server old-python", StatusPartial, WhyIncomplete, "다시 해 보지 않은 지난 막힌 곳: mail-server, old-python"},
		"one answered":   {nil, cleared("old-python"), done, "mail-server", StatusPartial, WhyIncomplete, "다시 해 보지 않은 지난 막힌 곳: mail-server"},
		"both cleared":   {nil, cleared("old-python", "mail-server"), done, "", StatusDone, WhyModel, ""},
		"recorded again": {r.Earlier.Blockers, nil, done, "", StatusPartial, WhyIncomplete, "막힌 곳: mail-server, old-python"},
		"one still in the way, the other not named": {r.Earlier.Blockers[:1], nil, done, "old-python", StatusPartial, WhyIncomplete, "막힌 곳: mail-server. 다시 해 보지 않은 지난 막힌 곳: old-python"},
		"called partial, one not named":             {r.Earlier.Blockers[:1], nil, partial, "old-python", StatusPartial, WhyModel, "메일을 보내 보지 못했다"},
	} {
		lists := map[string][]Entry{"steps": r.List("build.steps"), "recipes": r.List("build.recipes"), "blockers": c.blockers, "cleared": c.cleared}
		if got := strings.Join(fields(p.Unanswered(st, r, lists), "id"), " "); got != c.open {
			t.Errorf("%s: %q not answered, want %q", name, got, c.open)
		}
		got := p.Settle(st, r, Records{Lists: lists, Commands: 3, Turns: []Turn{{Finish: c.finish}}})
		if got.Status != c.status || got.Why != c.why || got.Reason != c.reason {
			t.Errorf("%s: %+v", name, got)
		}
		// The conversation is asked for them apart from what else is left.
		for _, g := range p.Missing(st, r, lists, nil, nil) {
			if strings.Contains(g.String(), "지난") {
				t.Errorf("%s: %v", name, g)
			}
		}
	}
	// No other stage is asked for them.
	if got := p.Unanswered(p.Stage("test"), r, map[string][]Entry{}); got != nil {
		t.Errorf("%v", got)
	}
}

// TC-1897: a documents stage that starts from the last analysis's records is
// done once every changed document has a record, its own or that of its
// folder. A promise of a changed document that is not recorded again is told
// and lowers nothing: it is not in the document any more.
func TestChangedDocumentsAreReadAgain(t *testing.T) {
	p, r := pack(t), example(t)
	st := p.Stage("documents")
	kept := r.List("documents.files")
	file := func(path string) Entry { return Entry{"path": path, "result": "read", "note": "설정"} }
	promise := Entry{"id": "port-setting", "kind": "setting", "text": "PORT로 정한다", "location": "docs/setup.md:3"}
	r.Earlier.Documents, r.Earlier.Promises = []string{"docs/setup.md", "notes"}, []Entry{promise}
	done := []Turn{{Finish: finish(StatusDone, "", "")}}
	for name, c := range map[string]struct {
		files  []Entry
		reason string
	}{
		"neither read":               {nil, "다시 읽지 않은 바뀐 문서: docs/setup.md, notes"},
		"one read":                   {[]Entry{file("docs/setup.md")}, "다시 읽지 않은 바뀐 문서: notes"},
		"both read":                  {[]Entry{file("docs/setup.md"), file("notes/")}, ""},
		"the folder recorded whole":  {[]Entry{file("docs"), file("notes")}, ""},
		"everything as one":          {[]Entry{file(".")}, ""},
		"a name that only begins so": {[]Entry{file("docs/set"), file("notes")}, "다시 읽지 않은 바뀐 문서: docs/setup.md"},
	} {
		lists := map[string][]Entry{"files": slices.Concat(kept, c.files), "promises": r.List("documents.promises")}
		got := p.Settle(st, r, Records{Lists: lists, Turns: done})
		if want := map[bool]string{true: StatusDone, false: StatusPartial}[c.reason == ""]; got.Status != want || got.Reason != c.reason {
			t.Errorf("%s: %+v", name, got.Proposal)
		}
		if left := p.Unanswered(st, r, lists); len(left) != 1 || left[0].Str("id") != "port-setting" {
			t.Errorf("%s: %v", name, left)
		}
		lists["promises"] = append(slices.Clone(lists["promises"]), promise)
		if left := p.Unanswered(st, r, lists); len(left) != 0 {
			t.Errorf("%s: recorded again and still open: %v", name, left)
		}
	}
}

// TC-1894: a record made before the list was there is one without entries.
func TestStageWithoutTheListOfClearedBlockers(t *testing.T) {
	p := pack(t)
	got, err := p.DecodeStage("build", []byte(`{"status":"not_done","reason":"허가가 없다","unblock":"켠다","steps":[],"recipes":[],"blockers":[],"problems":[]}`))
	if err != nil {
		t.Fatal(err)
	}
	if l, ok := got.Lists["cleared"]; !ok || len(l) != 0 {
		t.Errorf("%v", got.Lists)
	}
}

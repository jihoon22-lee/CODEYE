package stages

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/checklist"
	"github.com/jihoon22-lee/CODEYE/internal/guide"
	"github.com/jihoon22-lee/CODEYE/internal/report"
	"github.com/jihoon22-lee/CODEYE/internal/reposettings"
	"github.com/jihoon22-lee/CODEYE/internal/worker/opencode"
	"github.com/jihoon22-lee/CODEYE/internal/worker/stages/stagedoc"
)

// linked is a small project whose files use each other: the server uses the
// orders and the orders use the store; the reports stand alone. analyse plays
// a model that knows it.
func linked(change map[string]string) map[string]string {
	lines := func(first string, n int) string { return first + strings.Repeat("line\n", n) }
	files := map[string]string{
		"app/main.py":    lines("from app.orders import (\n    place,\n)\n", 37),
		"app/orders.py":  lines("import json\nfrom app.store import save\n", 38),
		"app/store.py":   lines("import sqlite3\n", 19),
		"app/reports.py": lines("import csv\n", 29),
		"web/config.js":  lines("// 설정\n", 5),
		"README.md":      lines("# 주문\n", 11),
		"docs/setup.md":  lines("# 설정\n", 9),
	}
	for p, text := range change {
		switch files[p] = strings.TrimPrefix(text, emptied); text {
		case "":
			delete(files, p)
		}
	}
	return files
}

// emptied is a change to a file with nothing in it.
const emptied = "\x00"

// leftover is a problem of an earlier analysis as the controller sends it,
// settled by the recheck: nothing but a change makes it one to argue again.
func leftover(id, item, severity string, entry, verdict map[string]any) checklist.Problem {
	p := checklist.Problem{Stage: "code_review", Commands: []string{"C24"}, EvidenceRunID: "run_last", FoundRunID: "run_first", FoundAt: "2026-12-20T03:00:00Z", Fingerprint: "fp2:" + id, FingerprintBasis: []byte(`{"scheme":"fp2"}`),
		Entry: map[string]any{"id": id, "result_item": item, "severity": severity, "title": "제목 " + id, "condition": "언제", "impact": "무엇을 잃는다", "fix": "고친다", "occurs": "usual"}}
	maps.Copy(p.Entry, entry)
	if verdict != nil {
		p.Verdict = map[string]any{"verdict": guide.VerdictReproduced, "reason": "그 일이 일어났다", "broken_promise": "", "user_harm": "주문을 잃는다", "occurs": "usual"}
		maps.Copy(p.Verdict, verdict)
	}
	return p
}

// carriedOn is the next attempt at linked, whose files are files now, with
// problems left by the last one.
func carriedOn(t *testing.T, problems []checklist.Problem, files map[string]string, turn func(c *chat) opencode.Reply) *rig {
	t.Helper()
	s := savedList(nil)
	s.Changes, s.MoreChanges = checklist.Compare(linked(nil), files)
	s.Earlier = &checklist.Earlier{RunID: "run_last", FinishedAt: "2026-12-22T03:00:00Z", Problems: problems,
		Documents: &checklist.Documents{Status: "done", Promises: []checklist.Promise{{ID: "csv-report", Kind: "feature", Text: "CSV로 낸다", Location: "docs/setup.md:3"}}}}
	r := savedRig(t, s, turn)
	r.project(files)
	return r
}

// standsAt is the part of an entry that names its places.
func standsAt(places ...string) map[string]any {
	var l []any
	for _, p := range places {
		l = append(l, p)
	}
	return map[string]any{"locations": l}
}

// TC-1918: a problem goes on with its places where this source has them, and
// the platform says whether the code it is about changed: a file it or its
// verdict names, one that such a file imports or is imported by, or anything
// where the two sources cannot be compared. What had changed before the last
// analysis, which nobody argued since, still counts. A place in a file that is
// gone is set aside, and one outside what the run reads is dropped.
func TestWhetherTheCodeOfAProblemChanged(t *testing.T) {
	in := func(more map[string]any, places ...string) map[string]any {
		out := standsAt(places...)
		maps.Copy(out, more)
		return out
	}
	for name, c := range map[string]struct {
		entry, verdict map[string]any
		change         map[string]string
		saved          func(*checklist.Saved)
		state, where   string
		near           string
	}{
		"nothing changed":                    {standsAt("app/orders.py:3-9"), map[string]any{}, nil, nil, "same", "app/orders.py:3-9", ""},
		"a file of its own":                  {standsAt("app/orders.py:3-9"), map[string]any{}, map[string]string{"app/orders.py": "a\nb\nc\nd\n"}, nil, "changed", "app/orders.py:3-4", "app/orders.py"},
		"one that the verdict names":         {standsAt("app/reports.py:3"), standsAt("app/store.py:4"), map[string]string{"app/store.py": strings.Repeat("x\n", 3)}, nil, "changed", "app/reports.py:3 / app/store.py:3", "app/store.py"},
		"one that it imports":                {standsAt("app/orders.py:3"), nil, map[string]string{"app/store.py": strings.Repeat("x\n", 30)}, nil, "changed", "app/orders.py:3", "app/store.py"},
		"one that imports it":                {standsAt("app/orders.py:3"), nil, map[string]string{"app/main.py": "from app.orders import place\n"}, nil, "changed", "app/orders.py:3", "app/main.py"},
		"one that newly imports it":          {standsAt("app/store.py:3"), nil, map[string]string{"app/api.py": "import app.store\n", "app/reports.py": "x\n"}, nil, "changed", "app/store.py:3", "app/api.py"},
		"two steps away":                     {standsAt("app/store.py:3"), map[string]any{}, map[string]string{"app/main.py": "from app.orders import place\n"}, nil, "same", "app/store.py:3", ""},
		"others only":                        {standsAt("app/orders.py:3"), nil, map[string]string{"app/reports.py": "x\n", "README.md": "x\n"}, nil, "same", "app/orders.py:3", ""},
		"one file of two is gone":            {standsAt("app/reports.py:3", "app/orders.py:3-9"), standsAt("app/reports.py:4"), map[string]string{"app/reports.py": ""}, nil, "changed", "app/orders.py:3-9 - app/reports.py:3 app/reports.py:4", "app/reports.py"},
		"every file is gone":                 {standsAt("app/reports.py:3"), standsAt("app/reports.py:3-8"), map[string]string{"app/reports.py": ""}, nil, "gone", " - app/reports.py:3 app/reports.py:3-8", "app/reports.py"},
		"an empty file has no place":         {standsAt("app/reports.py:3"), nil, map[string]string{"app/reports.py": emptied}, nil, "gone", " - app/reports.py:3", "app/reports.py"},
		"places fall together at the end":    {standsAt("app/reports.py:20", "app/reports.py:25-28", "app/reports.py:2"), nil, map[string]string{"app/reports.py": "a\nb\nc\n"}, nil, "changed", "app/reports.py:3 app/reports.py:2", "app/reports.py"},
		"no source to compare with":          {standsAt("app/orders.py:3"), map[string]any{}, nil, func(s *checklist.Saved) { s.Compared = false }, "changed", "app/orders.py:3", ""},
		"more changes than were told":        {standsAt("app/orders.py:3"), map[string]any{}, nil, func(s *checklist.Saved) { s.MoreChanges = 1 }, "changed", "app/orders.py:3", ""},
		"changed before the last analysis":   {standsAt("app/orders.py:3"), map[string]any{}, nil, func(s *checklist.Saved) { s.Earlier.Problems[0].Changed = true }, "changed", "app/orders.py:3", ""},
		"no place, and code changed":         {nil, map[string]any{}, map[string]string{"app/reports.py": "x\n"}, nil, "changed", "", ""},
		"no place, and a document changed":   {nil, map[string]any{}, map[string]string{"README.md": "x\n"}, nil, "same", "", ""},
		"no place, and what is left out did": {nil, map[string]any{}, map[string]string{"web/app.js": "x\n"}, nil, "same", "", ""},
		"the document with the promise":      {in(map[string]any{"result_item": "doc_gap", "promise_id": "csv-report"}, "app/reports.py:3"), nil, map[string]string{"docs/setup.md": "x\n"}, nil, "changed", "app/reports.py:3", "docs/setup.md"},
		"the promise of what is no such gap": {in(map[string]any{"promise_id": "csv-report"}, "app/reports.py:3"), nil, map[string]string{"docs/setup.md": "x\n"}, nil, "same", "app/reports.py:3", ""},
		"a place newly left out":             {standsAt("web/config.js:1", "app/reports.py:3"), standsAt("web/config.js:2"), map[string]string{reposettings.FileName: "x\n"}, nil, "same", "app/reports.py:3", ""},
		"every place newly left out":         {standsAt("web/config.js:1"), standsAt("web/config.js:2"), map[string]string{reposettings.FileName: "x\n"}, nil, "", "", ""},
		"left out for the last one too":      {standsAt("web/config.js:1"), nil, nil, nil, "same", "web/config.js:1", ""},
	} {
		t.Run(name, func(t *testing.T) {
			r := carriedOn(t, []checklist.Problem{leftover("one", "error", "high", c.entry, c.verdict)}, linked(c.change), analyse)
			r.job.RepositorySettings = reposettings.Build(reposettings.Settings{Exclude: []string{"web/"}}, r.job.Scope)
			if c.saved != nil {
				c.saved(r.job.Checklist)
			}
			e := newEarlier(r.job, newPlaces(r.job.Snapshot), r.h.cfg.Guide)
			if len(e.problems) == 0 {
				if c.state != "" {
					t.Fatal("not gone on with")
				}
				return
			}
			p := e.problems[0]
			where := strings.Join(guide.Entry(p.Entry).Strs("locations"), " ")
			if v := guide.Entry(p.Verdict).Strs("locations"); len(v) > 0 {
				where += " / " + strings.Join(v, " ")
			}
			if len(p.Gone) > 0 {
				where += " - " + strings.Join(p.Gone, " ")
			}
			if p.State != c.state || where != c.where || strings.Join(p.near, " ") != c.near || e.lost != 0 {
				t.Errorf("%q at %q near %q (%d lost), want %q at %q near %q", p.State, where, strings.Join(p.near, " "), e.lost, c.state, c.where, c.near)
			}
			if _, empty := p.Entry["locations"]; empty != (len(guide.Entry(p.Entry).Strs("locations")) > 0) {
				t.Errorf("%v", p.Entry)
			}
		})
	}
}

// theLeft are problems a last analysis left of linked: each but the first is one
// to argue again for a reason of its own, and one a person hid.
func theLeft() []checklist.Problem {
	open := map[string]any{"verdict": guide.VerdictUnconfirmed, "reason": "시간이 모자랐다"}
	silent := leftover("left-no-occurs", "vulnerability", "critical", standsAt("app/reports.py:9"), standsAt("app/reports.py:9"))
	delete(silent.Entry, "occurs")
	delete(silent.Verdict, "occurs")
	hidden := leftover("left-hidden", "error", "high", standsAt("app/store.py:4"), map[string]any{})
	hidden.Hidden = true
	return []checklist.Problem{
		silent,
		leftover("left-settled", "error", "high", standsAt("app/reports.py:3"), standsAt("app/reports.py:3-4")),
		leftover("left-open", "error", "high", standsAt("app/reports.py:5"), open),
		leftover("left-changed", "error", "medium", standsAt("app/store.py:3"), map[string]any{"locations": []any{"app/store.py:3-30"}, "severity": "low"}),
		leftover("left-never-argued", "improvement", "low", standsAt("app/reports.py:7"), nil),
		hidden,
	}
}

// storeChanged is linked with another store.
var storeChanged = map[string]string{"app/store.py": strings.Repeat("new\n", 20)}

func shares(l []*chat) string {
	var out []string
	for _, c := range l {
		out = append(out, strings.Join(c.share(), "+"))
	}
	return strings.Join(out, " ")
}

func judged(l []map[string]any) string {
	var out []string
	for _, v := range l {
		id, _ := v["problem_id"].(string)
		verdict, _ := v["verdict"].(string)
		out = append(out, id+"="+verdict)
	}
	return strings.Join(out, " ")
}

// TC-1919: the recheck argues the problems of the last analysis whose code
// changed, that were not confirmed, or that nobody said how often they happen,
// with the new ones: the severe ones first, a new one before an old one, the
// improvements last. The others keep their verdicts without a conversation, and
// so does one a person put aside.
func TestOnlyWhatChangedIsArguedAgain(t *testing.T) {
	r := carriedOn(t, theLeft(), linked(storeChanged), analyse)
	r.spaces.answers["pytest"], r.spaces.code["pytest"] = "11 passed, 1 failed\n", 1
	r.all()
	const want = "left-no-occurs review-order-negative left-open test-order-total left-changed review-order-names left-never-argued"
	if got := shares(r.model.of("recheck")); got != want {
		t.Errorf("argued %s, want %s", got, want)
	}
	d, p := r.docs["recheck"], r.parts["recheck"]
	if p.Status != "done" || d.Condition != "" || len(p.Lists["verdicts"]) != 7 {
		t.Errorf("%s %q, %s", p.Status, p.Reason, judged(p.Lists["verdicts"]))
	}
	var states []string
	for _, x := range r.docs["environment"].Earlier.Problems {
		e := guide.Entry(x.Entry)
		states = append(states, e.Str("id")+" "+x.State)
	}
	if got := strings.Join(states, ", "); got != "left-no-occurs same, left-settled same, left-open same, left-changed changed, left-never-argued same, left-hidden changed" {
		t.Error(got)
	}
	r.inSource()
}

// TC-1919: an old problem the recheck does not come to, for the limit of one
// analysis or because its conversation broke off, keeps the verdict it had:
// the record makes none up for it. The stage is as far from done as with a new
// one that is left.
func TestAProblemTheRecheckDidNotComeToKeepsItsVerdict(t *testing.T) {
	tests := func(r *rig) { r.spaces.answers["pytest"], r.spaces.code["pytest"] = "11 passed, 1 failed\n", 1 }
	r := carriedOn(t, theLeft(), linked(storeChanged), analyse)
	tests(r)
	r.h.cfg.Limits.Problems = 3
	r.all()
	d, p := r.docs["recheck"], r.parts["recheck"]
	if got := judged(p.Lists["verdicts"]); got != "left-no-occurs=confirmed_by_code review-order-negative=confirmed_by_code left-open=confirmed_by_code test-order-total=unconfirmed review-order-names=unconfirmed" {
		t.Error(got)
	}
	const why = "문제 2개는 다시 따지지 못해 확인 못 함으로 남겼다. 지난 분석의 문제 2개는 다시 따지지 못해 지난 판정을 그대로 두었다"
	if p.Status != "partial" || p.Reason != why || d.Why != guide.WhyOverLimit {
		t.Errorf("%s %q %s", p.Status, p.Reason, d.Why)
	}

	// Cut off at one problem, old or new, the stage ends the same.
	ends := map[string]string{}
	for _, id := range []string{"left-open", "test-order-total"} {
		r := carriedOn(t, theLeft(), linked(storeChanged), playing("recheck", func(c *chat) opencode.Reply {
			if c.share()[0] == id {
				return opencode.Reply{Reason: "model_unavailable"}
			}
			return analyse(c)
		}))
		tests(r)
		r.all()
		d, p := r.docs["recheck"], r.parts["recheck"]
		ends[id] = p.Status + " " + d.Why
		if old := strings.HasPrefix(p.Reason, "지난 분석의 문제 1개는 다시 따지지 못해"); old != (id == "left-open") {
			t.Errorf("%s: %q", id, p.Reason)
		}
		made := slices.ContainsFunc(p.Lists["verdicts"], func(v map[string]any) bool { return v["problem_id"] == id })
		if made != (id == "test-order-total") {
			t.Errorf("%s: %s", id, judged(p.Lists["verdicts"]))
		}
	}
	if old, young := ends["left-open"], ends["test-order-total"]; old != "partial "+guide.WhyIncomplete || old != young {
		t.Errorf("%q and %q", old, young)
	}
}

// quiet is analyse without a problem to be found.
func quiet(c *chat) opencode.Reply {
	switch c.stage {
	case "test":
		for _, id := range c.share() {
			c.record("checks", object{"checklist_id": id, "result": "no_test", "note": "없다"})
		}
	case "code_review":
		for _, id := range c.share() {
			c.record("checks", object{"checklist_id": id, "focus": "errors", "result": "clear", "files": []string{"app/main.py"}, "note": "보았다"}, object{"checklist_id": id, "focus": "security", "result": "clear", "files": []string{"app/main.py"}, "note": "보았다"})
		}
	default:
		return analyse(c)
	}
	return c.finish("done", "", "")
}

// TC-1919: with nothing new and nothing changed the recheck is done without a
// conversation, for the problems there are have their verdicts. Without any
// it does not apply, as before.
func TestNothingToArgueAgain(t *testing.T) {
	settled := theLeft()[1:2]
	r := carriedOn(t, settled, linked(nil), quiet)
	r.all()
	d, p := r.docs["recheck"], r.parts["recheck"]
	if len(r.model.of("recheck")) != 0 || p.Status != "done" || p.Reason != "" || d.Condition != ReasonProblemsUnchanged || d.Why != ReasonProblemsUnchanged || len(p.Lists["verdicts"]) != 0 {
		t.Errorf("%s %q %s %s", p.Status, p.Reason, d.Condition, judged(p.Lists["verdicts"]))
	}
	if l := r.docs["environment"].Earlier.Problems; len(l) != 1 || l[0].Verdict["verdict"] != guide.VerdictReproduced {
		t.Errorf("%+v", l)
	}
	r = carriedOn(t, nil, linked(nil), quiet)
	r.all()
	if d, p := r.docs["recheck"], r.parts["recheck"]; p.Status != "not_applicable" || d.Condition != ReasonNothingGiven {
		t.Errorf("%s %s", p.Status, d.Condition)
	}
	// Who did not get to look for new ones has nothing to say of them.
	r = carriedOn(t, settled, linked(nil), quiet)
	r.job.AllowModelReview = false
	r.all()
	if p := r.parts["recheck"]; p.Status != "not_done" || len(r.docs["environment"].Earlier.Problems) != 1 {
		t.Errorf("%s", p.Status)
	}
}

// TC-1920: the recheck takes "fixed" for a problem of the last analysis whose
// code changed, shown by a line of a changed file or by a command that ran to
// its end. A file that is as it was shows nothing, unless it is not known what
// changed or the file with the problem is gone.
func TestWhatShowsThatAProblemIsFixed(t *testing.T) {
	fixed := func(id string, more object) object {
		e := object{"problem_id": id, "verdict": "fixed", "occurs": "none", "reason": "이제 거절한다"}
		maps.Copy(e, more)
		return e
	}
	at := func(places ...string) object { return object{"locations": places} }
	unknown := func(s *checklist.Saved) { s.Compared = false }
	before := func(s *checklist.Saved) { s.Earlier.Problems[2].Changed = true }
	for name, c := range map[string]struct {
		id     string
		change map[string]string
		saved  func(*checklist.Saved)
		more   object
		want   string
	}{
		"a line of a changed file":           {"left-changed", storeChanged, nil, at("app/store.py:3"), ""},
		"a line of a new file":               {"left-changed", map[string]string{"app/store.py": "from app.disk import save\n", "app/disk.py": "a\nb\n"}, nil, at("app/disk.py:2"), ""},
		"a line of a file as it was":         {"left-changed", storeChanged, nil, at("app/orders.py:3"), "고쳐졌다는 근거가 모자란다"},
		"a command that ended":               {"left-changed", storeChanged, nil, nil, ""},
		"nothing changed":                    {"left-open", storeChanged, nil, at("app/store.py:3"), "걸린 코드가 바뀌지 않았으니"},
		"not known what changed":             {"left-open", nil, unknown, at("app/reports.py:5"), ""},
		"changed before the last analysis":   {"left-open", storeChanged, before, at("app/reports.py:5"), ""},
		"the file is gone":                   {"left-changed", map[string]string{"app/store.py": ""}, nil, at("app/orders.py:2"), ""},
		"found by this analysis":             {"review-order-negative", storeChanged, nil, at("app/store.py:3"), "이번 분석에서 찾은 문제다"},
		"a command number of the last one's": {"left-changed", storeChanged, nil, object{"evidence": []string{"C24"}}, "C24은 명령 기록에 없다"},
	} {
		t.Run(name, func(t *testing.T) {
			asked := false
			r := carriedOn(t, theLeft(), linked(c.change), playing("recheck", func(x *chat) opencode.Reply {
				if x.share()[0] != c.id {
					return analyse(x)
				}
				asked = true
				more := c.more
				if more == nil {
					number, _, _ := strings.Cut(strings.TrimLeft(x.use("run", object{"command": "pytest", "purpose": "다시 해 본다"}), "[ "), " ")
					more = object{"evidence": []string{strings.Trim(number, "]:,.")}}
				}
				if text, refused := x.try("record", reviewRecord(x, fixed(c.id, more))); refused != (c.want != "") || !strings.Contains(text, c.want) {
					t.Errorf("%v: %s", refused, text)
				}
				return x.finish("done", "", "")
			}))
			if c.saved != nil {
				c.saved(r.job.Checklist)
			}
			r.all()
			if got := judged(r.parts["recheck"].Lists["verdicts"]); !asked || strings.Contains(got, c.id+"=fixed") != (c.want == "") {
				t.Errorf("asked %v: %s", asked, got)
			}
			r.inSource()
		})
	}
}

// TC-1921: a stage names a problem of the last analysis by its id among what a
// check found, and may not record it as its own.
func TestAStageKnowsTheProblemsThatWereLeft(t *testing.T) {
	r := carriedOn(t, theLeft(), linked(storeChanged), playing("code_review", func(c *chat) opencode.Reply {
		if len(c.texts) > 1 || !slices.Contains(c.share(), "item-a") {
			return c.finish("partial", "일부만 보았다", "")
		}
		if text, refused := c.try("record", object{"list": "problems", "entry": problem("left-settled", "error", "high", object{"locations": []string{"app/reports.py:3"}})}); !refused || !strings.Contains(text, "지난 분석에서 찾은 문제의 id다") {
			t.Errorf("%v: %s", refused, text)
		}
		again := object{"list": "problems", "entry": problem("review-report-total", "error", "high", object{"locations": []string{"app/reports.py:4-6"}})}
		if text, refused := c.try("record", again); !refused || !strings.Contains(text, "left-settled(제목 left-settled), left-open(제목 left-open)") {
			t.Errorf("%v: %s", refused, text)
		}
		if text, refused := c.try("record", again); refused {
			t.Error(text)
		}
		if text, refused := c.try("record", object{"list": "checks", "entry": object{"checklist_id": "item-a", "focus": "errors", "result": "problem", "files": []string{"app/reports.py"}, "problem_ids": []string{"left-settled", "left-hidden"}, "note": "그대로 있다"}}); refused {
			t.Error(text)
		}
		return c.finish("partial", "일부만 보았다", "")
	}))
	r.all()
	p := r.parts["code_review"]
	if len(p.Lists["checks"]) != 1 || !slices.Equal(entryIDs(p.Lists["problems"]), []string{"review-report-total"}) {
		t.Errorf("%v %v", p.Lists["checks"], p.Lists["problems"])
	}
}

// TC-1922: every stage that records problems is told of the ones that were
// left, a line of each: those of what its conversation is handed first, a
// hidden one as such. The recheck is told of the one it argues only, with its
// last verdict and what changed since, and never by the numbers the last
// analysis gave its commands.
func TestWhatIsToldOfTheProblemsThatWereLeft(t *testing.T) {
	left := theLeft()
	left[4].Entry["checklist_id"] = "item-b"
	r := carriedOn(t, left, linked(map[string]string{"app/store.py": storeChanged["app/store.py"], "app/new.py": "x\n", "docs/setup.md": ""}), playing("checklist", func(c *chat) opencode.Reply {
		return c.finish("done", "", "") // the saved items, in app/main.py and app/store.py
	}))
	r.h.cfg.Limits.Batch = 1
	r.all()
	const head = "지난 분석에서 찾아 아직 남은 문제 6개"
	for _, id := range []string{"build", "static_analysis", "structure", "test", "code_review", "conformance", "app", "load"} {
		has(t, id, r.model.of(id)[0].texts[0], head, "left-settled: 제목 left-settled (app/reports.py:3, 코드 그대로)", "left-changed: 제목 left-changed (app/store.py:3, 그 뒤 코드가 바뀜)", "left-hidden: 제목 left-hidden (app/store.py:4, 그 뒤 코드가 바뀜, 사람이 숨김)")
	}
	for _, id := range []string{"environment", "documents", "checklist", "recheck"} {
		hasNot(t, id, r.model.of(id)[0].texts[0], head)
	}
	order := func(c *chat) string {
		_, told, _ := strings.Cut(c.texts[0], head)
		var ids []string
		for _, line := range strings.Split(told, "\n")[1:7] {
			id, _, _ := strings.Cut(line, ":")
			ids = append(ids, strings.TrimPrefix(id, "left-"))
		}
		return strings.Join(c.share(), " ") + ": " + strings.Join(ids, " ")
	}
	reviews := r.model.of("code_review")
	if a, b := order(reviews[0]), order(reviews[1]); a != "item-a: no-occurs settled open changed never-argued hidden" || b != "item-b: never-argued changed hidden no-occurs settled open" {
		t.Errorf("%s\n%s", a, b)
	}

	told := map[string]string{}
	for _, c := range r.model.of("recheck") {
		told[c.share()[0]] = c.texts[0]
		hasNot(t, c.share()[0], c.texts[0], "C24")
	}
	has(t, "a changed one", told["left-changed"], "이 문제는 지난 분석에서 찾았다", `지난 판정: {"broken_promise":"","locations":["app/store.py:3-20"]`, `"verdict":"reproduced"`, "걸린 코드가 바뀌었다",
		"지난 분석 뒤 바뀐 파일 3개. 이 문제에 걸린 것이 앞에 있다\napp/store.py 바뀜\napp/new.py 새로 생김\ndocs/setup.md 없어짐", `"severity":"low"`)
	has(t, "one that is as it was", told["left-open"], "시간이 모자랐다", "바뀌지 않았다. fixed로 적을 수 없다")
	hasNot(t, "one that is as it was", told["left-open"], "app/store.py 바뀜")
	has(t, "one nobody argued", told["left-never-argued"], "지난 분석은 이 문제를 다시 따지지 않았다")
	hasNot(t, "a new one", told["review-order-negative"], "이 문제는 지난 분석에서 찾았다", "지난 판정: ")

	gone := carriedOn(t, left[1:2], linked(map[string]string{"app/reports.py": ""}), analyse)
	gone.all()
	has(t, "one whose file is gone", gone.model.of("recheck")[1].texts[0], "파일이 없어진 곳: app/reports.py:3, app/reports.py:3-4", "app/reports.py 없어짐")
	unknown := carriedOn(t, left[1:2], linked(nil), analyse)
	unknown.job.Checklist.Compared = false
	unknown.all()
	has(t, "one nobody can compare", unknown.model.of("recheck")[1].texts[0], "어느 파일이 바뀌었는지 알 수 없다")
	left[1].Changed = true
	before := carriedOn(t, left[1:2], linked(map[string]string{"docs/setup.md": ""}), analyse)
	before.all()
	has(t, "one that changed before", before.model.of("recheck")[1].texts[0], "걸린 코드가 바뀌었다", "지난 분석 전에 바뀐 파일은 아래 목록에 없다", "docs/setup.md 없어짐")
	if p := before.docs["environment"].Earlier.Problems[0]; p.State != stagedoc.ProblemChanged || p.Changed {
		t.Errorf("%+v", p)
	}

	// Many are cut to a number of lines, and the count is said.
	var many []checklist.Problem
	for i := range 60 {
		many = append(many, leftover("many-"+string(rune('a'+i/26))+string(rune('a'+i%26)), "error", "low", standsAt("app/reports.py:3"), map[string]any{}))
	}
	r = carriedOn(t, many, linked(nil), analyse)
	r.run(stageTask("environment"))
	r.run(stageTask("documents"))
	r.run(stageTask("build"))
	text := r.model.of("build")[0].texts[0]
	has(t, "the build stage", text, "아직 남은 문제 60개", "many-bn: ", "밖 20개")
	hasNot(t, "the build stage", text, "many-bo: ")
}

// argues plays a recheck that ends the problems as verdicts says, and the
// others confirmed.
func argues(verdicts map[string]object) func(c *chat) opencode.Reply {
	return playing("recheck", func(c *chat) opencode.Reply {
		v, said := verdicts[c.share()[0]]
		if !said {
			return analyse(c)
		}
		e := object{"problem_id": c.share()[0], "occurs": "usual", "reason": "다시 보았다", "locations": []string{"app/store.py:3"}, "broken_promise": "", "user_harm": "주문을 잃는다"}
		maps.Copy(e, v)
		c.use("record", reviewRecord(c, e))
		return c.finish("done", "", "")
	})
}

// TC-1923: the summary is told what became of the problems of the last
// analysis, apart from the new ones: those that stand, with the verdict of this
// analysis or the last one, and those that are fixed. One found wrong and one
// a person put aside are in neither. Of these only what stands is something to
// see first.
func TestSummaryTellsOldProblemsFromNewOnes(t *testing.T) {
	turn := argues(map[string]object{"left-changed": {"verdict": "fixed", "reason": "저장한 뒤 닫는다"}, "left-open": {"verdict": "wrong", "reason": "라우터가 막는다"},
		"left-no-occurs": {"verdict": "confirmed_by_code", "severity": "medium"}, "left-never-argued": {"verdict": "unconfirmed", "reason": "자료가 없다"}})
	r := carriedOn(t, theLeft(), linked(storeChanged), func(c *chat) opencode.Reply {
		if c.stage != "summary" {
			return turn(c)
		}
		for id, want := range map[string]bool{"left-changed": false, "left-open": false, "left-hidden": false, "left-settled": true, "left-no-occurs": true} {
			if text, refused := c.try("record", object{"list": "priorities", "entry": object{"order": 1, "problem_id": id, "reason": "먼저다"}}); refused == want {
				t.Errorf("%s: refused %v: %s", id, refused, text)
			}
		}
		return analyse(c)
	})
	r.all()
	text := r.model.of("summary")[0].texts[0]
	_, told, _ := strings.Cut(text, "지난 분석에서 찾아 아직 남은 문제 3개")
	standing, fixed, ok := strings.Cut(told, "이번에 고쳐진 것을 확인한 문제 1개")
	fixed, _, _ = strings.Cut(fixed, "\n#")
	if !ok {
		t.Fatalf("not told: %s", told)
	}
	has(t, "what stands", standing, `"id":"left-settled"`, `"this_time":"코드가 그대로여서 지난 판정을 두었다"`, `"id":"left-no-occurs"`, `"severity":"medium"`, `"this_time":"이번에 다시 따졌다"`, `"id":"left-never-argued"`, `"verdict":"unconfirmed"`)
	has(t, "what is fixed", fixed, `"id":"left-changed"`, "저장한 뒤 닫는다")
	hasNot(t, "either", standing+fixed, "left-open", "left-hidden", "C24")
	if p := r.parts["summary"]; p.Status != "done" || len(p.Lists["priorities"]) != 1 {
		t.Errorf("%s %q %v", p.Status, p.Reason, p.Lists["priorities"])
	}

	// One nobody got to is said to be so, and to see first as it stood: how
	// often it happens is said of none that has it from nowhere.
	left := theLeft()
	delete(left[1].Entry, "occurs")
	delete(left[1].Verdict, "occurs")
	r = carriedOn(t, left, linked(storeChanged), analyse)
	r.h.cfg.Limits.Problems = 1
	r.all()
	has(t, "the summary", r.model.of("summary")[0].texts[0], `"this_time":"다시 확인하지 못해 지난 판정을 두었다"`,
		`{"problem_id":"left-settled","result_item":"error","severity":"high","title":"제목 left-settled","verdict":"reproduced"}`)
	// And without a last analysis nothing is said of any.
	r = newRig(t, testBase(), Limits{}, analyse)
	r.spaces.answers["pytest"], r.spaces.code["pytest"] = "11 passed, 1 failed\n", 1
	r.all()
	hasNot(t, "the summary", r.model.of("summary")[0].texts[0], "이번에 새로 찾은 것이고", "이번에 고쳐진 것을 확인한 문제")
}

// reportOf is the stored report of an attempt as far as the next one reads its
// problems: what the last analysis left with what became of it, and the new
// ones.
func reportOf(t *testing.T, r *rig, run, finished string) []byte {
	t.Helper()
	verdicts := map[string]guide.Entry{}
	for _, v := range r.parts["recheck"].Lists["verdicts"] {
		verdicts[guide.Entry(v).Str("problem_id")] = v
	}
	out := report.Report{RunID: run, CreatedAt: finished, Coverage: report.Coverage{ScopeMode: "full"}, Analysis: &report.Analysis{}, Findings: []report.Finding{}}
	places := func(e guide.Entry) (l []report.Location) {
		for _, at := range e.Strs("locations") {
			p, _ := guide.ParsePlace(at)
			l = append(l, report.Location{Path: p.Path, StartLine: p.Start, EndLine: p.End})
		}
		return l
	}
	add := func(stage string, e, v guide.Entry, fingerprint string, commands []string, earlier *report.ProblemEarlier) {
		at := guide.Stand(e, v)
		f := report.Finding{ID: e.Str("id"), Title: e.Str("title"), Impact: e.Str("impact"), Severity: at.Severity, Locations: places(e), Fingerprint: fingerprint,
			FingerprintBasis: &report.FingerprintBasis{Scheme: "fp2"}, Recommendation: report.Recommendation{Summary: e.Str("fix")},
			Conditions: []report.Condition{{Statement: e.Str("condition"), EvidenceIDs: []string{"again"}}}, Claims: []report.Claim{{EvidenceIDs: []string{"first"}}},
			Problem: &report.FindingProblem{ID: e.Str("id"), Stage: stage, ResultItem: at.Item, Occurs: at.Occurs, Verdict: at.Verdict, VerdictReason: v.Str("reason"), BrokenPromise: v.Str("broken_promise"), UserHarm: v.Str("user_harm"),
				ChecklistID: e.Str("checklist_id"), PromiseID: e.Str("promise_id"), Commands: append([]string{}, commands...), Earlier: earlier}}
		if at.Item != e.Str("result_item") {
			f.Problem.RecordedItem = e.Str("result_item")
		}
		if at.Severity != e.Str("severity") {
			f.Problem.RecordedSeverity = e.Str("severity")
		}
		for _, l := range places(v) {
			f.Evidence = append(f.Evidence, report.Evidence{ID: "again", Location: &l})
		}
		out.Findings = append(out.Findings, f)
	}
	if left := r.docs["environment"].Earlier; left != nil {
		for _, p := range left.Problems {
			id := guide.Entry(p.Entry).Str("id")
			from := &report.ProblemEarlier{State: report.EarlierKept, FoundRunID: p.FoundRunID, FoundAt: p.FoundAt, EvidenceRunID: p.EvidenceRunID, Commands: p.Commands, Changed: p.State != stagedoc.ProblemSame, Gone: p.Gone}
			v, commands := verdicts[id], []string(nil)
			switch {
			case v.Str("verdict") == guide.VerdictFixed:
				from.State, commands = report.EarlierFixed, v.Strs("evidence")
			case v != nil:
				from.State, commands = report.EarlierConfirmed, v.Strs("evidence")
				if v.Str("verdict") != guide.VerdictUnconfirmed {
					from.Changed, from.Gone = false, nil
				}
			case p.Again():
				from.State = report.EarlierNotChecked
			}
			if v == nil {
				v = p.Verdict
			}
			add(p.Stage, p.Entry, v, p.Fingerprint, commands, from)
		}
	}
	for _, st := range r.h.cfg.Guide.Stages {
		for _, e := range r.parts[st.ID].Lists["problems"] {
			x := guide.Entry(e)
			v := verdicts[x.Str("id")]
			add(st.ID, x, v, "fp2:"+x.Str("id"), slices.Concat(x.Strs("evidence"), v.Strs("evidence")), nil)
		}
	}
	b, err := json.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// TC-1924: a problem stays from one analysis to the next until one finds it
// fixed or wrong, whatever becomes of the ones between: without a model, and
// when it was stopped after the checklist. It keeps its name, its identity, its
// text, when it was found first and how often it happens, and the commands that
// show it are those of the analysis that ran them.
func TestProblemsStayFromOneAnalysisToTheNext(t *testing.T) {
	finds := func(found map[string][]object, verdicts map[string]object) func(c *chat) opencode.Reply {
		again := argues(verdicts)
		return func(c *chat) opencode.Reply {
			switch c.stage {
			case "code_review":
				if slices.Contains(c.share(), "item-a") && len(c.texts) == 1 {
					c.record("problems", found["code_review"]...)
				}
				return quiet(c)
			case "recheck":
				if v := verdicts[c.share()[0]]; v["evidence"] != nil {
					c.use("run", object{"command": "try " + c.share()[0], "purpose": "다시 해 본다"})
				}
				return again(c)
			}
			return quiet(c)
		}
	}
	at := func(id, item, severity, place string) object {
		return problem(id, item, severity, object{"locations": []string{place}})
	}
	// next is the attempt after the one last is the report of.
	next := func(last []byte, were, files map[string]string, turn func(c *chat) opencode.Reply) *rig {
		return analyzedAfter(t, last, were, files, turn)
	}
	// leaves is what an attempt leaves: each problem with the analyses that
	// found it and that ran its commands, and its last verdict with how often
	// it happens.
	leaves := func(last []byte) string {
		e, err := report.EarlierAnalysis(last, func(report.Finding, int) bool { return false })
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, p := range e.Problems {
			x := guide.Entry(p.Entry)
			if p.Fingerprint != "fp2:"+x.Str("id") || x.Str("title") != x.Str("id") || x.Str("condition") != "수량이 0보다 작을 때" || x.Str("fix") != "거절한다" || p.Stage != "code_review" {
				t.Errorf("%+v", p)
			}
			out = append(out, strings.TrimSpace(x.Str("id")+" "+p.FoundRunID+"/"+p.EvidenceRunID+" "+guide.Entry(p.Verdict).Str("verdict")+" "+guide.Entry(p.Verdict).Str("occurs")+" "+strings.Join(p.Commands, ",")))
		}
		return strings.Join(out, "\n")
	}
	want := func(what string, last []byte, lines ...string) {
		t.Helper()
		if got := leaves(last); got != strings.Join(lines, "\n") {
			t.Errorf("%s leaves\n%s\nwant\n%s", what, got, strings.Join(lines, "\n"))
		}
	}

	first := newRig(t, testBase(), Limits{}, finds(map[string][]object{"code_review": {at("save-twice", "error", "high", "app/store.py:3"), at("report-total", "error", "medium", "app/reports.py:5"), at("report-names", "improvement", "low", "app/reports.py:9")}},
		map[string]object{"save-twice": {"verdict": "reproduced", "evidence": []string{"C7"}}, "report-total": {"verdict": "confirmed_by_code", "occurs": "rare", "locations": []string{"app/reports.py:5"}}, "report-names": {"verdict": "unconfirmed"}}))
	first.project(linked(nil))
	first.model.lenient = true
	first.all()
	one := reportOf(t, first, "run_1", "2026-12-20T03:00:00Z")
	want("the first", one, "save-twice run_1/run_1 reproduced usual C7", "report-total run_1/run_1 confirmed_by_code rare", "report-names run_1/run_1 unconfirmed usual")

	// The second finds another one, and argues again what changed and what was
	// not confirmed.
	second := next(one, linked(nil), linked(storeChanged), finds(map[string][]object{"code_review": {at("order-total", "error", "medium", "app/orders.py:5")}},
		map[string]object{"save-twice": {"verdict": "reproduced", "evidence": []string{"C7"}}, "report-names": {"verdict": "confirmed_by_code", "locations": []string{"app/reports.py:9"}}, "order-total": {"verdict": "confirmed_by_code", "locations": []string{"app/orders.py:5"}}}))
	second.all()
	if got := shares(second.model.of("recheck")); got != "save-twice order-total report-names" {
		t.Errorf("the second argued %s", got)
	}
	two := reportOf(t, second, "run_2", "2026-12-21T03:00:00Z")
	all := []string{"save-twice run_1/run_2 reproduced usual C7", "report-total run_1/run_1 confirmed_by_code rare", "order-total run_2/run_2 confirmed_by_code usual", "report-names run_1/run_2 confirmed_by_code usual"}
	want("the second", two, all...)

	// The third may not ask a model, and the fourth is stopped after the
	// checklist: both leave what they were left.
	third := next(two, linked(storeChanged), linked(storeChanged), quiet)
	third.job.AllowModelReview = false
	third.all()
	three := reportOf(t, third, "run_3", "2026-12-22T03:00:00Z")
	want("the third", three, all...)
	ordered := map[string]string{"app/store.py": storeChanged["app/store.py"], "app/orders.py": "from app.store import save\n" + strings.Repeat("new\n", 30)}
	fourth := next(three, linked(storeChanged), linked(ordered), quiet)
	for _, id := range []string{"environment", "documents", "build", "static_analysis", "structure", "checklist"} {
		fourth.run(stageTask(id))
	}
	four := reportOf(t, fourth, "run_4", "2026-12-23T03:00:00Z")
	want("the fourth", four, all...)

	// The fifth finds the source as the fourth did, and argues what changed for
	// that one. The two it settles are gone from what it leaves.
	fifth := next(four, linked(ordered), linked(ordered), finds(nil, map[string]object{"order-total": {"verdict": "fixed", "occurs": "none", "locations": []string{"app/orders.py:5"}}, "save-twice": {"verdict": "wrong"}}))
	fifth.all()
	if got := shares(fifth.model.of("recheck")); got != "save-twice order-total save-twice order-total" {
		t.Errorf("the fifth argued %s", got)
	}
	five := reportOf(t, fifth, "run_5", "2026-12-24T03:00:00Z")
	want("the fifth", five, "report-total run_1/run_1 confirmed_by_code rare", "report-names run_1/run_2 confirmed_by_code usual")
}

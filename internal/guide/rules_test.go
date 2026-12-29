package guide

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// bookAt opens the records of a stage of the example, with what the stages
// before it left.
func bookAt(t *testing.T, stage string, share Share) (*Book, *Hand, *Result) {
	t.Helper()
	r := example(t)
	p := pack(t)
	b := p.NewBook(p.Stage(stage), r, exampleWorld(t, r))
	return b, b.Hand(share), r
}

func clone(t *testing.T, e Entry, set Entry) Entry {
	t.Helper()
	var out Entry
	if err := json.Unmarshal(raw(t, e), &out); err != nil {
		t.Fatal(err)
	}
	for k, v := range set {
		if v == nil {
			delete(out, k)
		} else {
			out[k] = v
		}
	}
	return out
}

func texts(faults []Fault) string {
	var out []string
	for _, f := range faults {
		out = append(out, f.String())
	}
	return strings.Join(out, "\n")
}

// TC-1694: an entry that is wrong is refused where it is wrong. The rows are
// the changes prompts/guide/check_result.py proves its own rules with.
func TestWrongEntryIsRefusedWithItsField(t *testing.T) {
	r := example(t)
	of := func(name string, i int, set Entry) Entry { return clone(t, r.List(name)[i], set) }
	any1 := func(s ...string) []any {
		out := make([]any, len(s))
		for i, x := range s {
			out[i] = x
		}
		return out
	}
	for name, c := range map[string]struct {
		list  string
		entry Entry
		want  string
	}{
		"name in other letters":     {"checklist.items", of("checklist.items", 0, Entry{"id": "로그인"}), "id: 영어 소문자"},
		"place without a line":      {"checklist.items", of("checklist.items", 0, Entry{"location": "app/auth.py"}), "location: 경로:줄"},
		"line zero":                 {"checklist.items", of("checklist.items", 0, Entry{"location": "app/auth.py:0"}), "location: 경로:줄"},
		"absolute place":            {"checklist.items", of("checklist.items", 0, Entry{"location": "/srv/app/auth.py:3"}), "location: 경로:줄"},
		"place outside":             {"checklist.items", of("checklist.items", 0, Entry{"location": "../auth.py:3"}), "프로젝트 안의"},
		"file that is not there":    {"checklist.items", of("checklist.items", 0, Entry{"location": "app/ghost.py:3"}), "location: 프로젝트에 없는 파일"},
		"line past the end":         {"checklist.items", of("checklist.items", 0, Entry{"location": "app/auth.py:99999"}), "줄까지 있다"},
		"range backwards":           {"test.problems", of("test.problems", 0, Entry{"locations": any1("app/loans.py:9-3")}), "locations[0]: 끝 줄이"},
		"field the form has not":    {"checklist.items", of("checklist.items", 0, Entry{"owner": "x"}), "owner: 이 목록에 없는 필드"},
		"number of another shape":   {"test.checks", of("test.checks", 0, Entry{"evidence": any1("7")}), "evidence[0]: C3"},
		"no evidence":               {"test.checks", of("test.checks", 0, Entry{"evidence": any1()}), "evidence: 적어도 1개"},
		"command that never was":    {"test.checks", of("test.checks", 0, Entry{"evidence": any1("C999")}), "evidence[0]: C999은 명령 기록에 없다"},
		"count as text":             {"test.suites", of("test.suites", 0, Entry{"passed": "14"}), "passed: 값의 종류가 정수"},
		"count below zero":          {"test.suites", of("test.suites", 0, Entry{"passed": -1.0}), "passed: 0보다"},
		"count nobody printed":      {"test.suites", of("test.suites", 0, Entry{"passed": 777.0}), "passed: C"},
		"file twice":                {"code_review.checks", of("code_review.checks", 0, Entry{"files": any1("app/auth.py", "app/auth.py")}), "files: 같은 값"},
		"fix without a problem":     {"static_analysis.judgements", of("static_analysis.judgements", 0, Entry{"problem_id": nil}), "problem_id: 꼭 적어야"},
		"tool result nobody gave":   {"static_analysis.judgements", of("static_analysis.judgements", 0, Entry{"finding_ids": any1("F999")}), "finding_ids[0]: 받은 도구 결과에 없는"},
		"missing without a search":  {"conformance.checks", of("conformance.checks", 3, Entry{"searched": nil}), "searched: 꼭"},
		"verdict without evidence":  {"recheck.verdicts", of("recheck.verdicts", 0, Entry{"evidence": nil}), "evidence: 꼭"},
		"verdict without a harm":    {"recheck.verdicts", of("recheck.verdicts", 0, Entry{"user_harm": nil}), "user_harm: 꼭"},
		"verdict without how often": {"recheck.verdicts", of("recheck.verdicts", 0, Entry{"occurs": nil}), "occurs: 꼭"},
		"problem without how often": {"test.problems", of("test.problems", 0, Entry{"occurs": nil}), "occurs: 꼭"},
		"how often in other words":  {"test.problems", of("test.problems", 0, Entry{"occurs": "often"}), "occurs: 쓸 수 없는 값"},
		"wrong without a proof":     {"recheck.verdicts", of("recheck.verdicts", 5, Entry{"locations": nil, "evidence": nil}), "locations, evidence"},
		"problem without a place":   {"test.problems", of("test.problems", 1, Entry{"locations": nil, "evidence": nil}), "locations, evidence"},
		"no such checklist item":    {"test.checks", of("test.checks", 0, Entry{"checklist_id": "logout"}), "checklist_id: 점검 목록에 없는"},
		"no such promise":           {"conformance.checks", of("conformance.checks", 0, Entry{"promise_id": "pay"}), "promise_id: 약속 목록에 없는"},
		"no such component":         {"build.recipes", of("build.recipes", 0, Entry{"component_id": "db"}), "component_id: 구성 요소 목록에 없는"},
		"no such problem to argue":  {"recheck.verdicts", of("recheck.verdicts", 0, Entry{"problem_id": "ghost"}), "problem_id: 문제 목록에 없는"},
		"no such problem":           {"app.checks", of("app.checks", 9, Entry{"problem_ids": any1("ghost")}), "problem_ids[0]: 문제 목록에 없는"},
		"problem of another stage":  {"load.problems", of("load.problems", 0, Entry{"id": "test-create-loan-limit"}), "이미 쓴 문제 id"},
		"placeless without an item": {"load.problems", of("load.problems", 0, Entry{"locations": nil, "checklist_id": nil}), "checklist_id: 코드 위치가 없는"},
		"promise only improvable":   {"conformance.checks", of("conformance.checks", 4, Entry{"problem_ids": any1("test-import-books-untested")}), "보강할 부분"},
		"priority that was wrong":   {"summary.priorities", of("summary.priorities", 0, Entry{"problem_id": "review-book-sort-query-injection"}), "problem_id: 먼저 볼 문제의 후보가 아니다"},
		"a name like a key":         {"test.problems", of("test.problems", 0, Entry{"id": "sk-" + strings.Repeat("a", 24)}), "id: 비밀번호나 키"},
		"screen nobody saved":       {"app.checks", of("app.checks", 0, Entry{"screenshot": "ghost.png"}), "screenshot: 저장한 화면이 아니다"},
	} {
		stage, list, _ := strings.Cut(c.list, ".")
		b, h, _ := bookAt(t, stage, nil)
		for _, e := range r.List(stage + "." + listProblems) {
			if list != listProblems {
				b.keep(listProblems, e, 1)
			}
		}
		_, faults, err := h.Record(list, raw(t, c.entry))
		if err != nil || !strings.Contains(texts(faults), c.want) {
			t.Errorf("%s: %q does not say %q (%v)", name, texts(faults), c.want, err)
		}
		if n := h.Count(); list != listProblems && n != len(b.lists[listProblems]) {
			t.Errorf("%s: a refused entry was kept", name)
		}
	}
}

func command(b *Book, id string, exit int) {
	old := b.world.Command
	b.world.Command = func(q string) (Command, bool) {
		if q == id {
			return Command{ID: id, Stage: b.stage.ID, Kind: "shell", Finished: true, ExitCode: &exit}, true
		}
		return old(q)
	}
}

// TC-1695 (part of TC-1659): a pass the command record denies is not a pass.
func TestPassNeedsACommandThatPassed(t *testing.T) {
	r := example(t)
	b, h, _ := bookAt(t, "test", nil)
	command(b, "C900", 1)
	suite := clone(t, r.List("test.suites")[0], Entry{"command_id": "C900", "result": "pass", "passed": nil, "failed": nil, "skipped": nil})
	if _, faults, _ := h.Record("suites", raw(t, suite)); !strings.Contains(texts(faults), "result: C900은 종료 코드 1로 끝났다") {
		t.Errorf("suite: %s", texts(faults))
	}
	check := clone(t, r.List("test.checks")[0], Entry{"result": "pass", "evidence": []any{"C900"}, "problem_ids": nil})
	if _, faults, _ := h.Record("checks", raw(t, check)); !strings.Contains(texts(faults), "evidence: 통과로 끝난 명령이 없다") {
		t.Errorf("check: %s", texts(faults))
	}
	command(b, "C901", 0)
	check["evidence"] = []any{"C900", "C901"}
	if _, faults, _ := h.Record("checks", raw(t, check)); len(faults) > 0 {
		t.Errorf("a test shown passing by itself: %s", texts(faults))
	}
	b.world.Command = func(id string) (Command, bool) { return Command{ID: id, NotStarted: true}, true }
	if _, faults, _ := h.Record("checks", raw(t, check)); !strings.Contains(texts(faults), "시작하지 못한 명령") {
		t.Errorf("a command that never ran: %s", texts(faults))
	}
}

// TC-1695: a number is taken when the tool printed it, as it is, rounded, or
// in seconds for a time in milliseconds.
func TestNumbersAreThoseOfTheOutput(t *testing.T) {
	r := example(t)
	b, h, _ := bookAt(t, "load", nil)
	for _, c := range []struct {
		output string
		set    Entry
		ok     bool
	}{
		{"requests 1,000 failed 0 p50 88.14 p95 164.9", Entry{"requests": 1000.0, "failures": 0.0, "p50_ms": 88.1, "p95_ms": 164.9}, true},
		{"requests 1000 50% in 0.0881 secs 95% in 0.1649 secs", Entry{"requests": 1000.0, "failures": 0.0, "p50_ms": 88.1, "p95_ms": 164.9}, true},
		{"requests 1000 p50 88.1", Entry{"requests": 1000.0, "failures": 0.0, "p50_ms": 88.1, "p95_ms": 164.9}, false},
		{"requests 1000 p50 88.1 p95 164.9", Entry{"requests": 1000.0, "failures": 12.0, "p50_ms": 88.1, "p95_ms": 164.9}, false},
	} {
		b.world.Output = func(string) string { return c.output + " concurrency 5" }
		c.set["concurrency"], c.set["requests_per_second"], c.set["note"] = 5.0, nil, nil
		_, faults, _ := h.Record("measurements", raw(t, clone(t, r.List("load.measurements")[0], c.set)))
		if (len(faults) == 0) != c.ok {
			t.Errorf("%q: %s", c.output, texts(faults))
		}
	}
}

// TC-1696: conversations of one stage do not overwrite each other, stay with
// their share, and see each other's problems.
func TestConversationsKeepToTheirShare(t *testing.T) {
	r := example(t)
	items := r.List("checklist.items")
	b, first, _ := bookAt(t, "code_review", Share{"checklist.items": items[:2]})
	problem := clone(t, r.List("code_review.problems")[0], nil)
	if _, faults, _ := first.Record(listProblems, raw(t, problem)); len(faults) > 0 {
		t.Fatal(texts(faults))
	}
	second := b.Hand(Share{"checklist.items": items[2:4]})
	if _, faults, _ := second.Record(listProblems, raw(t, problem)); !strings.Contains(texts(faults), "다른 대화가 이미 쓴") {
		t.Errorf("the id of another conversation: %s", texts(faults))
	}
	check := Entry{"checklist_id": items[0].Str("id"), "focus": "errors", "result": "problem", "files": r.List("code_review.checks")[0]["files"],
		"problem_ids": []any{problem.Str("id")}, "note": "x"}
	if _, faults, _ := second.Record(listChecks, raw(t, check)); !strings.Contains(texts(faults), "이 대화의 몫이 아니다") {
		t.Errorf("an item of another conversation: %s", texts(faults))
	}
	check["checklist_id"] = items[2].Str("id")
	if _, faults, _ := second.Record(listChecks, raw(t, check)); len(faults) > 0 {
		t.Errorf("a problem of an earlier conversation cannot be pointed at: %s", texts(faults))
	}
	out, faults, err := second.Record(listChecks, raw(t, clone(t, check, Entry{"note": "y"})))
	if err != nil || len(faults) > 0 || !out.Replaced || out.Count != 1 {
		t.Errorf("own entry again: %+v %s %v", out, texts(faults), err)
	}
	if got := b.Lists()[listChecks][0].Str("note"); got != "y" {
		t.Errorf("kept %q", got)
	}
	if first.Count() != 1 || second.Count() != 1 {
		t.Errorf("counts %d and %d", first.Count(), second.Count())
	}
}

// TC-1697: the checklist of an earlier analysis is there from the start; an
// entry named in removed leaves it, and only such an entry can be removed.
func TestStoredChecklistIsFilledInAndTrimmed(t *testing.T) {
	r := example(t)
	b, h, _ := bookAt(t, "checklist", nil)
	items := r.List("checklist.items")
	if left := b.Preset("items", append(slices.Clone(items[:3]), Entry{"id": "old"})); left != 1 {
		t.Errorf("%d left out", left)
	}
	if out, faults, _ := h.Record("items", raw(t, clone(t, items[0], Entry{"name": "새 이름"}))); len(faults) > 0 || !out.Replaced {
		t.Errorf("the same item again: %+v %s", out, texts(faults))
	}
	if _, faults, _ := h.Record("removed", raw(t, Entry{"id": items[1].Str("id"), "reason": "없앴다"})); len(faults) > 0 {
		t.Fatal(texts(faults))
	}
	if _, faults, _ := h.Record("removed", raw(t, Entry{"id": "never-was", "reason": "x"})); !strings.Contains(texts(faults), "점검 목록에 없는") {
		t.Errorf("removing nothing: %s", texts(faults))
	}
	own := clone(t, items[4], nil)
	if _, faults, _ := h.Record("items", raw(t, own)); len(faults) > 0 {
		t.Fatal(texts(faults))
	}
	if out, faults, _ := h.Record("removed", raw(t, Entry{"id": own.Str("id"), "reason": "잘못 적었다"})); len(faults) > 0 || !out.Dropped {
		t.Errorf("taking an own entry back: %+v %s", out, texts(faults))
	}
	lists := b.Lists()
	if got := fields(lists["items"], "id"); !slices.Equal(got, []string{items[0].Str("id"), items[2].Str("id")}) {
		t.Errorf("items %v", got)
	}
	if got := fields(lists["removed"], "id"); !slices.Equal(got, []string{items[1].Str("id")}) {
		t.Errorf("removed %v", got)
	}
}

// TC-1702: what a conversation without a valid end recorded is taken back
// whole: its entries, and the earlier ones it replaced or removed return.
func TestDiscardedConversationLeavesNoRecord(t *testing.T) {
	r := example(t)
	p := pack(t)
	b := p.NewBook(p.Stage("checklist"), r, exampleWorld(t, r))
	items := r.List("checklist.items")
	b.Preset("items", items[:2])
	var saved map[string][]Entry
	b.OnRecord(func(l map[string][]Entry) error { saved = l; return nil })
	h := b.Hand(nil)
	for list, e := range map[string]Entry{"items": clone(t, items[0], Entry{"name": "다른 이름"}), "removed": {"id": items[1].Str("id"), "reason": "없어진 기능"}} {
		if _, faults, err := h.Record(list, raw(t, e)); err != nil || faults != nil {
			t.Fatal(list, faults, err)
		}
	}
	if _, faults, err := h.Record("items", raw(t, items[2])); err != nil || faults != nil {
		t.Fatal(faults, err)
	}
	if len(b.Submitted("items")) != 2 || len(b.Submitted("removed")) != 1 {
		t.Fatal("missing accepted entries")
	}
	if err := h.Discard(); err != nil {
		t.Fatal(err)
	}
	if len(b.Submitted("items")) != 0 || len(b.Submitted("removed")) != 0 {
		t.Fatal("preset or discarded entry credited to the reader")
	}
	want := map[string][]Entry{"items": items[:2], "removed": {}}
	if got := b.Lists(); !reflect.DeepEqual(got, want) || !reflect.DeepEqual(saved, want) || h.Count() != 0 {
		t.Fatalf("lists %v, saved %v, count %d", got, saved, h.Count())
	}
}

// A record that could not be saved is not accepted.
func TestRecordIsSavedBeforeItIsAccepted(t *testing.T) {
	r := example(t)
	b, h, _ := bookAt(t, "documents", nil)
	var saved int
	b.OnRecord(func(l map[string][]Entry) error { saved = len(l["files"]); return nil })
	if _, faults, err := h.Record("files", raw(t, r.List("documents.files")[0])); len(faults) > 0 || err != nil || saved != 1 {
		t.Errorf("%s %v, saved %d", texts(faults), err, saved)
	}
	b.OnRecord(func(map[string][]Entry) error { return errors.New("disk full") })
	if _, _, err := h.Record("files", raw(t, r.List("documents.files")[1])); err == nil || len(b.Lists()["files"]) != 1 {
		t.Errorf("%v, %d kept", err, len(b.Lists()["files"]))
	}
}

func TestEntryIsReadAsModelsSendIt(t *testing.T) {
	r := example(t)
	_, h, _ := bookAt(t, "documents", nil)
	e := clone(t, r.List("documents.files")[0], nil)
	text, _ := json.Marshal(string(raw(t, e)))
	if _, faults, _ := h.Record("files", text); len(faults) > 0 {
		t.Errorf("an object written as text: %s", texts(faults))
	}
	e["note"], e["nothing"] = "x", nil
	b, _ := json.Marshal(e)
	if _, faults, _ := h.Record("files", b); len(faults) > 0 {
		t.Errorf("a field without a value: %s", texts(faults))
	}
	for name, body := range map[string]string{"a list": `[{}]`, "not JSON": `{`, "too long": `"` + strings.Repeat("a", maxEntryBytes) + `"`} {
		if _, faults, _ := h.Record("files", json.RawMessage(body)); len(faults) != 1 || faults[0].Field != "entry" {
			t.Errorf("%s: %v", name, faults)
		}
	}
	if _, faults, _ := h.Record("promise", raw(t, e)); !strings.Contains(texts(faults), "files, promises") {
		t.Errorf("a list of another name: %s", texts(faults))
	}
}

// TC-1698: a component's kind decides which stages concern it.
func TestComponentKindDecidesWhatApplies(t *testing.T) {
	p := pack(t)
	b := p.NewBook(p.Stage("environment"), &Result{}, World{Files: anyFile{"main.go": 9}})
	h := b.Hand(nil)
	record := func(list string, e Entry) string { _, f, _ := h.Record(list, raw(t, e)); return texts(f) }
	server := Entry{"id": "api", "kind": "api_server", "path": ".", "role": "x"}
	off := Entry{"stage": "load", "applies": false, "reason": "x"}
	if got := record("applicability", off); got != "" {
		t.Fatal(got)
	}
	if got := record("components", server); !strings.Contains(got, "applicability에 false") {
		t.Errorf("server while load is off: %q", got)
	}
	off["applies"] = true
	if got := record("applicability", off) + record("components", server); got != "" {
		t.Fatal(got)
	}
	off["applies"] = false
	if got := record("applicability", off); !strings.Contains(got, "api_server인 api에는") {
		t.Errorf("load off for a server: %q", got)
	}
}

// TC-1709: a secret in a text of an entry is masked before the entry is
// kept: what looks like a credential and what the secrets analysis found.
// Names, places and command numbers stay as they are.
func TestSecretsAreMaskedBeforeAnEntryIsKept(t *testing.T) {
	r := example(t)
	key, found := "sk-"+strings.Repeat("a1", 12), "hunter"+"-of-the-lake"
	b, h, _ := bookAt(t, "test", nil)
	b.world.Mask = func(s string) string { return strings.ReplaceAll(s, found, "[REDACTED]") }
	var saved map[string][]Entry
	b.OnRecord(func(l map[string][]Entry) error { saved = l; return nil })
	in := clone(t, r.List("test.problems")[0], Entry{"title": "키 " + key + "가 드러난다", "condition": "값 " + found + "을 넣을 때"})
	out, faults, err := h.Record("problems", raw(t, in))
	if err != nil || faults != nil || !out.Masked {
		t.Fatalf("%+v %s %v", out, texts(faults), err)
	}
	for _, e := range []Entry{b.Lists()["problems"][0], saved["problems"][0]} {
		if e.Str("title") != "키 [REDACTED]가 드러난다" || e.Str("condition") != "값 [REDACTED]을 넣을 때" {
			t.Errorf("kept as %q and %q", e.Str("title"), e.Str("condition"))
		}
		if e.Str("id") != in.Str("id") || !slices.Equal(e.Strs("locations"), in.Strs("locations")) || !slices.Equal(e.Strs("evidence"), in.Strs("evidence")) || e.Str("severity") != in.Str("severity") {
			t.Errorf("a name, a place or a number changed: %v", e)
		}
	}
	if out, _, _ := h.Record("problems", raw(t, clone(t, r.List("test.problems")[0], Entry{"id": "test-plain"}))); out.Masked {
		t.Error("nothing to mask")
	}

	b, h, _ = bookAt(t, "summary", nil)
	if _, faults, err := h.Record("texts", raw(t, Entry{"item": "overview", "text": "비밀번호는 " + key + "다"})); err != nil || faults != nil || b.Lists()["texts"][0].Str("text") != "비밀번호는 [REDACTED]다" {
		t.Errorf("%s %v %v", texts(faults), err, b.Lists())
	}
	if err := b.Put("texts", Entry{"item": "error", "text": key}); err != nil || b.Lists()["texts"][1].Str("text") != "[REDACTED]" {
		t.Errorf("the platform's own entry: %v %v", err, b.Lists())
	}
}

// TC-1709: a secret found in the project, or one shaped like a credential,
// refuses the entry when it stands where a sentence does not: a name, a
// path, a place, a number, a field the form does not have. The refusal names
// the field and never repeats the value.
func TestSecretOutsideATextRefusesTheEntry(t *testing.T) {
	r := example(t)
	found, key := "hunter"+"-of-the-lake", "sk-"+strings.Repeat("a1", 12)
	of := func(name string, i int, change Entry) Entry { return clone(t, r.List(name)[i], change) }
	for name, c := range map[string]struct {
		list  string
		entry Entry
		field string
	}{
		"id":                  {"test.problems", of("test.problems", 0, Entry{"id": "test-" + found}), "id"},
		"path":                {"environment.components", of("environment.components", 0, Entry{"path": "config/" + found + ".py"}), "path"},
		"location":            {"test.problems", of("test.problems", 0, Entry{"locations": []any{"config/" + found + ".py:3"}}), "locations[0]"},
		"command number":      {"test.problems", of("test.problems", 0, Entry{"evidence": []any{found}}), "evidence[0]"},
		"reference":           {"summary.priorities", of("summary.priorities", 0, Entry{"problem_id": found}), "problem_id"},
		"tool result":         {"static_analysis.judgements", of("static_analysis.judgements", 0, Entry{"finding_ids": []any{found + ":1"}}), "finding_ids[0]"},
		"value of a choice":   {"test.problems", of("test.problems", 0, Entry{"severity": found}), "severity"},
		"credential in an id": {"test.problems", of("test.problems", 0, Entry{"id": key}), "id"},
		"unknown field":       {"test.problems", of("test.problems", 0, Entry{"password": found}), "password"},
		"name of a field":     {"test.problems", of("test.problems", 0, Entry{found: "x"}), "entry"},
		"list for a text":     {"test.problems", of("test.problems", 0, Entry{"title": []any{found}}), "title[0]"},
		"object for a text":   {"test.problems", of("test.problems", 0, Entry{"title": map[string]any{"ko": found}}), "title.ko"},
	} {
		stage, list, _ := strings.Cut(c.list, ".")
		b, h, _ := bookAt(t, stage, nil)
		b.world.Mask = func(s string) string { return strings.ReplaceAll(s, found, "[REDACTED]") }
		before := len(b.Lists()[list])
		_, faults, err := h.Record(list, raw(t, c.entry))
		if err != nil || len(faults) != 1 || faults[0].Field != c.field || !strings.Contains(faults[0].Text, "비밀번호나 키") {
			t.Errorf("%s: %s %v", name, texts(faults), err)
		}
		if said := texts(faults); strings.Contains(said, found) || strings.Contains(said, key) {
			t.Errorf("%s: the refusal repeats the value", name)
		}
		if err := b.Put(list, c.entry); err == nil || strings.Contains(err.Error(), found) || strings.Contains(err.Error(), key) {
			t.Errorf("%s: the platform's own entry: %v", name, err)
		}
		if left := b.Preset(list, []Entry{c.entry}); left != 1 || len(b.Lists()[list]) != before {
			t.Errorf("%s: an entry of an earlier analysis was kept", name)
		}
	}
	// A word the form itself offers is no secret, whatever the project uses
	// as its password.
	b, h, _ := bookAt(t, "test", nil)
	b.world.Mask = func(s string) string { return strings.ReplaceAll(s, "critical", "[REDACTED]") }
	if _, faults, err := h.Record("problems", raw(t, of("test.problems", 0, Entry{"severity": "critical"}))); err != nil || faults != nil {
		t.Errorf("a value of the form: %s %v", texts(faults), err)
	}
}

// TC-1755: a list the form bounds takes no entry past its bound. An entry of
// the same name still replaces the one that is there.
func TestListTakesNoMoreThanTheFormSays(t *testing.T) {
	r := example(t)
	b, h, _ := bookAt(t, "documents", nil)
	most := b.pack.form.mostOf("documents", "promises")
	if most != 60 || b.pack.form.mostOf("documents", "files") != maxListEntries {
		t.Fatalf("promises %d, files %d", most, b.pack.form.mostOf("documents", "files"))
	}
	promise := func(i int, text string) json.RawMessage {
		return raw(t, clone(t, r.List("documents.promises")[0], Entry{"id": fmt.Sprintf("promise-%d", i), "text": text}))
	}
	for i := range most {
		if _, faults, _ := h.Record("promises", promise(i, "한다")); len(faults) > 0 {
			t.Fatal(i, texts(faults))
		}
	}
	if _, faults, _ := h.Record("promises", promise(most, "한다")); !strings.Contains(texts(faults), "60개까지다") {
		t.Errorf("one too many: %s", texts(faults))
	}
	if out, faults, _ := h.Record("promises", promise(3, "두 가지를 한다")); len(faults) > 0 || !out.Replaced || out.Count != most {
		t.Errorf("the same name again: %+v %s", out, texts(faults))
	}
	// Nor does what the platform itself writes make it longer.
	put := func(i int) error {
		return b.Put("promises", clone(t, r.List("documents.promises")[0], Entry{"id": fmt.Sprintf("promise-%d", i)}))
	}
	if err := put(most); err == nil || len(b.Lists()["promises"]) != most {
		t.Errorf("one too many of the platform's: %v, %d entries", err, len(b.Lists()["promises"]))
	}
	if err := put(3); err != nil {
		t.Errorf("the same name again: %v", err)
	}
}

func TestTwoDocumentReadersHaveSeparateLimits(t *testing.T) {
	p := pack(t)
	combined := p.Combined()
	r := example(t)
	stage := p.Stage("documents")
	sample := r.List("documents.promises")[0]
	entry := func(i int) Entry { return clone(t, sample, Entry{"id": fmt.Sprintf("requirement-%d", i)}) }
	b := combined.NewBook(stage, r, exampleWorld(t, r))
	h := b.Hand(nil)
	for i := range 60 {
		if _, faults, err := h.Record("promises", raw(t, entry(i))); len(faults) > 0 || err != nil {
			t.Fatal(i, faults, err)
		}
	}
	if _, faults, _ := h.Record("promises", raw(t, entry(60))); len(faults) == 0 {
		t.Error("reader limit missing")
	}
	for i := 60; i < 120; i++ {
		if err := b.Put("promises", entry(i)); err != nil {
			t.Fatal(i, err)
		}
	}
	if err := b.Put("promises", entry(120)); err == nil {
		t.Error("aggregate limit missing")
	}
	r.Stages["documents"].Lists["promises"] = b.Lists()["promises"]
	wire, err := combined.EncodeStage("documents", r.Stages["documents"])
	if err != nil {
		t.Fatal(err)
	}
	if _, err := combined.DecodeStage("documents", wire); err != nil {
		t.Fatal(err)
	}
	if _, err := p.DecodeStage("documents", wire); err == nil {
		t.Error("legacy form accepted extended list")
	}
	full, err := combined.Encode(r)
	if err != nil {
		t.Fatal(err)
	}
	var v map[string]any
	if err := json.Unmarshal(full, &v); err != nil {
		t.Fatal(err)
	}
	if v["schema_version"] != float64(2) {
		t.Fatal("unversioned aggregate")
	}
	if faults := combined.form.walk(v, combined.form.root, "", ""); len(faults) > 0 {
		t.Fatal(faults[0])
	}
	v["schema_version"] = float64(1)
	if faults := p.form.walk(v, p.form.root, "", ""); len(faults) == 0 {
		t.Fatal("limit missing from original schema")
	}
}

// TC-1756: a run of the whole suite says nothing of one checklist item: a
// check that only cites such runs is refused, in either order of recording.
func TestWholeSuiteIsNoEvidenceForOneItem(t *testing.T) {
	r := example(t)
	suite := r.List("test.suites")[0]
	whole := suite.Str("command_id")
	var check Entry
	for _, e := range r.List("test.checks") {
		if e.Str("result") == "pass" {
			check = e
			break
		}
	}
	own := check.Strs("evidence")[0]

	b, first, _ := bookAt(t, "test", nil)
	if _, faults, _ := first.Record("suites", raw(t, suite)); len(faults) > 0 {
		t.Fatal(texts(faults))
	}
	b.world.Command = passing(b.world.Command)
	// The suite belongs to an earlier conversation of the stage.
	h := b.Hand(nil)
	if _, faults, _ := h.Record(listChecks, raw(t, clone(t, check, Entry{"evidence": []any{whole}}))); !strings.Contains(texts(faults), "전체를 돌린 번호뿐이다") {
		t.Errorf("only the whole suite: %s", texts(faults))
	}
	if _, faults, _ := h.Record(listChecks, raw(t, clone(t, check, Entry{"evidence": []any{whole, own}}))); len(faults) > 0 {
		t.Errorf("a run of its own beside it: %s", texts(faults))
	}
	if _, faults, _ := h.Record("suites", raw(t, Entry{"command_id": own, "name": "x", "result": "pass"})); !strings.Contains(texts(faults), "의 근거로 적은 번호다") {
		t.Errorf("the item's own run as a suite: %s", texts(faults))
	}
}

// passing is find with every command ended by itself with 0.
func passing(find func(string) (Command, bool)) func(string) (Command, bool) {
	return func(id string) (Command, bool) {
		c, ok := find(id)
		zero := 0
		c.Finished, c.ExitCode = true, &zero
		return c, ok
	}
}

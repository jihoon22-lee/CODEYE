package stagedoc

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/worker/space"

	"github.com/jihoon22-lee/CODEYE/internal/checklist"
)

func sample() Document {
	code, end := 0, time.Date(2030, 1, 1, 0, 1, 0, 0, time.UTC)
	return Document{RunID: "r", AttemptID: "a", Snapshot: "d", TaskKey: "stage.build", Stage: "build", Title: "빌드·실행 준비", Order: 3, GuideSHA256: "g",
		Project: Project{Name: "shop", Revision: "abc"}, Result: json.RawMessage(`{"status":"partial","reason":"앱이 뜨지 않았다","steps":[{"command_id":"C1"}],"recipes":[]}`),
		Why: "stage_reported", StartedAt: end.Add(-time.Minute), EndedAt: end,
		Conversations: []Conversation{{Number: 1, StartedAt: end, EndedAt: end, Messages: 1, Tools: map[string]Calls{"run": {Count: 1}}, Records: 1, Finish: &Finish{Status: "partial", Reason: "앱이 뜨지 않았다"}}},
		Commands:      []Command{{ID: "C1", Conversation: 1, Kind: "shell", Command: "make", State: "exited", StartedAt: end, EndedAt: &end, ExitCode: &code, Output: &Output{SHA256: "x", Bytes: 3, SavedBytes: 3}}}}
}

// TC-1705: the record of a stage reads back as it was written, and one that
// contradicts itself or belongs to another task is refused.
func TestStageRecordRoundTrip(t *testing.T) {
	want := Expect{RunID: "r", AttemptID: "a", Snapshot: "d", TaskKey: "stage.build"}
	b, err := Encode(sample())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), ":null") && !strings.Contains(string(b), `"usage":null`) || strings.Contains(string(b), `"share":null`) || strings.Contains(string(b), `"connections":null`) {
		t.Errorf("a list is always there: %s", b)
	}
	d, err := Decode(b, want)
	if err != nil || d.Commands[0].ID != "C1" || d.Conversations[0].Finish.Status != "partial" {
		t.Fatalf("%v %+v", err, d)
	}
	part, err := ReadPart(d.Result)
	if err != nil || part.Status != "partial" || part.Reason == "" || len(part.Lists["steps"]) != 1 || part.Lists["recipes"] == nil || strings.Join(part.Names, " ") != "steps recipes" {
		t.Errorf("%+v %v", part, err)
	}
	if _, err := Decode(b, Expect{RunID: "r", AttemptID: "b", Snapshot: "d", TaskKey: "stage.build"}); err == nil {
		t.Error("a record of another attempt is refused")
	}
	if _, err := Decode([]byte(strings.Replace(string(b), `"title"`, `"titel"`, 1)), want); err == nil {
		t.Error("an unknown field is refused")
	}
	// What crossed to an address is there, and a record written before it was
	// counted still reads (TC-1859).
	moved := sample()
	moved.Connections = []Connection{{Host: "github.com", Port: "443", Opened: true, Requests: 2, SentBytes: 700, ReceivedBytes: 9000}}
	b, err = Encode(moved)
	if err != nil {
		t.Fatal(err)
	}
	before := strings.Replace(string(b), `,"sent_bytes":700,"received_bytes":9000`, "", 1)
	if before == string(b) {
		t.Fatalf("no bytes in %s", b)
	}
	for raw, want := range map[string]Connection{string(b): moved.Connections[0], before: {Host: "github.com", Port: "443", Opened: true, Requests: 2}} {
		if d, err := Decode([]byte(raw), Expect{RunID: "r", AttemptID: "a", Snapshot: "d", TaskKey: "stage.build"}); err != nil || len(d.Connections) != 1 || d.Connections[0] != want {
			t.Errorf("%v %+v, want %+v", err, d.Connections, want)
		}
	}
	with := func(c Change) func(*Document) { return func(d *Document) { d.Change = &c } }
	near := sample()
	near.Change = &Change{MergeBase: strings.Repeat("c", 40), DiffSHA256: strings.Repeat("d", 64), Files: 3, Told: 2, Added: 4, Near: []string{"app/store.py:4"}, Promises: []string{"p1"}}
	b, err = Encode(near)
	if err != nil {
		t.Fatal(err)
	}
	if d, err := Decode(b, want); err != nil || d.Change.Told != 2 || d.Change.Near[0] != "app/store.py:4" || d.Change.Limitations == nil {
		t.Errorf("%v %+v", err, d.Change)
	}
	for name, change := range map[string]func(*Document){
		"a change of no diff":     with(Change{Files: 1, Told: 1}),
		"a diff that is not one":  with(Change{Unavailable: "merge_base_not_found", DiffSHA256: strings.Repeat("d", 64), Files: 1, Told: 1}),
		"more files than changed": with(Change{Unavailable: "merge_base_not_found", Files: 1, Told: 2}),
		"another stage's key":     func(d *Document) { d.TaskKey = "stage.test" },
		"no status":               func(d *Document) { d.Result = json.RawMessage(`{"steps":[]}`) },
		"a list that is text":     func(d *Document) { d.Result = json.RawMessage(`{"status":"done","steps":"C1"}`) },
		"a command twice":         func(d *Document) { d.Commands = append(d.Commands, d.Commands[0]) },
		"a command of no one":     func(d *Document) { d.Commands[0].Conversation = 2 },
		"a conversation skipped":  func(d *Document) { d.Conversations[0].Number = 2 },
	} {
		d := sample()
		change(&d)
		if _, err := Encode(d); err == nil {
			t.Errorf("%s is accepted", name)
		}
	}
}

// TC-1892: the environment stage's record holds what the last analysis left,
// every list of it present; no other stage's does, and one that names no
// analysis is refused.
func TestStageRecordOfTheLastAnalysis(t *testing.T) {
	environment := func(e *Earlier) Document {
		d := sample()
		d.TaskKey, d.Stage, d.Earlier = "stage.environment", "environment", e
		return d
	}
	want := Expect{RunID: "r", AttemptID: "a", Snapshot: "d", TaskKey: "stage.environment"}
	left := checklist.Earlier{RunID: "run_last", FinishedAt: "2026-12-22T03:00:00Z", Blockers: []checklist.Blocker{{ID: "mail-server", Title: "메일", Reason: "이미지가 없다", Unblock: "준비한다"}}}
	b, err := Encode(environment(&Earlier{Earlier: left, Compared: true}))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"earlier":{"run_id":"run_last","finished_at":"2026-12-22T03:00:00Z","blockers":[{"id":"mail-server"`) || !strings.Contains(string(b), `"not_tried":[],"documents":null,"more_problems":0,"left_out":0,"problems":[],"compared":true}`) {
		t.Errorf("%s", b)
	}
	d, err := Decode(b, want)
	if err != nil || d.Earlier == nil || d.Earlier.RunID != "run_last" || !d.Earlier.Compared || len(d.Earlier.Blockers) != 1 {
		t.Errorf("%v %+v", err, d.Earlier)
	}
	if b, err := Encode(environment(nil)); err != nil || strings.Contains(string(b), `"earlier"`) {
		t.Errorf("without one: %v %s", err, b)
	}
	other := sample()
	other.Earlier = &Earlier{Earlier: left}
	for name, d := range map[string]Document{"another stage": other, "no analysis named": environment(&Earlier{Compared: true})} {
		if _, err := Encode(d); err == nil {
			t.Errorf("%s is accepted", name)
		}
	}
}

// TC-1915: the environment stage's record holds the problems of the last
// analysis that still stand, each with its last verdict, the analyses that
// found and showed it and whether its code changed. testdata holds one record
// with all of it. A problem that says less, or two things of itself, is
// refused.
func TestStageRecordOfEarlierProblems(t *testing.T) {
	raw, err := os.ReadFile("testdata/environment-earlier-problems.json")
	if err != nil {
		t.Fatal(err)
	}
	want := Expect{RunID: "0195f3a0-0000-7000-8000-000000000301", AttemptID: "0195f3a0-0000-7000-8000-000000000302", Snapshot: strings.Repeat("3", 64), TaskKey: "stage.environment"}
	read := func() Document {
		d, err := Decode(raw, want)
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	again, err := Encode(read())
	if err != nil {
		t.Fatal(err)
	}
	var a, b any
	if json.Unmarshal(again, &a) != nil || json.Unmarshal(raw, &b) != nil {
		t.Fatal("not JSON")
	}
	if x, y := mustJSON(t, a), mustJSON(t, b); x != y {
		t.Errorf("written again it is\n%s\nnot\n%s", x, y)
	}
	// What the recheck has to argue again and what it leaves as it is.
	for i, w := range []struct {
		id, state string
		again     bool
	}{
		{"review-renew-loan-reserved-book", ProblemSame, false},
		{"review-login-keeps-session-id", ProblemChanged, true},
		{"test-reminder-mail-sent-twice", ProblemGone, true},
		{"test-import-books-duplicate-untested", ProblemSame, false},
	} {
		if p := read().Earlier.Problems[i]; p.Entry["id"] != w.id || p.State != w.state || p.Again() != w.again {
			t.Errorf("%v is %s, argued again: %v", p.Entry["id"], p.State, p.Again())
		}
	}
	for name, change := range map[string]func(p *Problem){
		"a verdict that is not one of the code": func(p *Problem) { p.Verdict["verdict"] = "unconfirmed" },
		"no verdict":                            func(p *Problem) { p.Verdict = nil },
		"nobody said how often it happens":      func(p *Problem) { delete(p.Verdict, "occurs"); delete(p.Entry, "occurs") },
	} {
		d := read()
		change(&d.Earlier.Problems[0])
		if _, err := Encode(d); err != nil || !d.Earlier.Problems[0].Again() {
			t.Errorf("%s: %v, argued again: %v", name, err, d.Earlier.Problems[0].Again())
		}
	}
	for name, change := range map[string]func(e *Earlier){
		"no stage":                     func(e *Earlier) { e.Problems[0].Stage = "review" },
		"no title":                     func(e *Earlier) { delete(e.Problems[0].Entry, "title") },
		"a verdict it cannot stand on": func(e *Earlier) { e.Problems[0].Verdict["verdict"] = "wrong" },
		"a verdict without a reason":   func(e *Earlier) { delete(e.Problems[0].Verdict, "reason") },
		"evidence of another analysis": func(e *Earlier) { e.Problems[0].Entry["evidence"] = []any{"C24"} },
		"a command that is none":       func(e *Earlier) { e.Problems[0].Commands[0] = "24" },
		"no analysis that found it":    func(e *Earlier) { e.Problems[0].FoundRunID = "" },
		"no identity":                  func(e *Earlier) { e.Problems[0].FingerprintBasis = json.RawMessage("null") },
		"no state":                     func(e *Earlier) { e.Problems[0].State = "" },
		"the same with a file gone":    func(e *Earlier) { e.Problems[0].Gone = []string{"app/mail.py:1"} },
		"gone with a file there":       func(e *Earlier) { e.Problems[1].State = ProblemGone },
		"gone without a place":         func(e *Earlier) { e.Problems[2].Gone = nil },
		"changed with every file gone": func(e *Earlier) { e.Problems[2].State = ProblemChanged },
		"changed twice over":           func(e *Earlier) { e.Problems[1].Changed = true },
		"a problem twice":              func(e *Earlier) { e.Problems[1] = e.Problems[0] },
	} {
		d := read()
		change(d.Earlier)
		if _, err := Encode(d); err == nil {
			t.Errorf("%s is accepted", name)
		}
	}
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestConversationProgramsKeepOnlyKnownNames(t *testing.T) {
	want := Expect{RunID: "r", AttemptID: "a", Snapshot: "d", TaskKey: "stage.build"}
	d := sample()
	b, err := Encode(d)
	if err != nil || strings.Contains(string(b), `"programs"`) {
		t.Fatalf("absence changed: %v", err)
	}
	if old, err := Decode(b, want); err != nil || old.Conversations[0].Programs != nil {
		t.Fatal("old record acquired a result")
	}
	d.Conversations[0].Programs = &space.ProgramCheck{Found: []string{"psql"}, Missing: []string{"ffmpeg"}}
	b, err = Encode(d)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := Decode(b, want); err != nil || !got.Conversations[0].Programs.Valid() {
		t.Fatalf("space record: %v", err)
	}
	for _, bad := range []string{"psql", "/tmp/ffmpeg", "a program", ""} {
		if _, err := Decode([]byte(strings.Replace(string(b), `"ffmpeg"`, `"`+bad+`"`, 1)), want); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}

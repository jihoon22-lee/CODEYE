package stagedoc

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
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
	for name, change := range map[string]func(*Document){
		"another stage's key":    func(d *Document) { d.TaskKey = "stage.test" },
		"no status":              func(d *Document) { d.Result = json.RawMessage(`{"steps":[]}`) },
		"a list that is text":    func(d *Document) { d.Result = json.RawMessage(`{"status":"done","steps":"C1"}`) },
		"a command twice":        func(d *Document) { d.Commands = append(d.Commands, d.Commands[0]) },
		"a command of no one":    func(d *Document) { d.Commands[0].Conversation = 2 },
		"a conversation skipped": func(d *Document) { d.Conversations[0].Number = 2 },
	} {
		d := sample()
		change(&d)
		if _, err := Encode(d); err == nil {
			t.Errorf("%s is accepted", name)
		}
	}
}

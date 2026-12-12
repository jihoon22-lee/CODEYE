package nodeproto

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
)

// TC-1176: the closed set is the executor's codes plus the agent's own; a
// note is a known code with an optional task key; normalizing drops unknown
// codes, bad task keys and repeats, orders by task key then code and keeps
// at most MaxCleanupNotes.
func TestCleanupNotesClosedSet(t *testing.T) {
	agentCodes := []string{CleanupNoteSourceAcquireUnfinished, CleanupNoteSourceAcquireUncertain, CleanupNoteProcessEndNotRecorded, CleanupNoteJournalTorn, CleanupNoteNotRecorded}
	var fromExecutor []string
	for _, c := range CleanupNoteCodes() {
		if !slices.Contains(agentCodes, c) {
			fromExecutor = append(fromExecutor, c)
		}
	}
	want := executor.CleanupNoteCodes()
	slices.Sort(want)
	slices.Sort(fromExecutor)
	if !slices.Equal(want, fromExecutor) {
		t.Fatalf("executor codes %v, closed set without the agent's %v", want, fromExecutor)
	}
	for _, c := range CleanupNoteCodes() {
		if !ValidReason(c) {
			t.Fatalf("code %q is not a well-formed code", c)
		}
	}
	for _, bad := range []CleanupNote{{Code: "free text"}, {Code: ""}, {TaskKey: "Bad Key", Code: CleanupNoteJournalTorn}} {
		if bad.Valid() {
			t.Fatalf("%+v accepted", bad)
		}
	}
	in := []CleanupNote{
		{TaskKey: "review.verify.t002", Code: "output_pipe_held_open"},
		{Code: "unknown_code"},
		{TaskKey: "review.verify.t002", Code: "escaped_descendant_alive"},
		{Code: CleanupNoteJournalTorn},
		{TaskKey: "review.verify.t002", Code: "escaped_descendant_alive"},
		{TaskKey: "NOT VALID", Code: "proc_scan_failed"},
	}
	got := NormalizeCleanupNotes(in)
	wantNotes := []CleanupNote{{Code: CleanupNoteJournalTorn}, {TaskKey: "review.verify.t002", Code: "escaped_descendant_alive"}, {TaskKey: "review.verify.t002", Code: "output_pipe_held_open"}}
	if !slices.Equal(got, wantNotes) {
		t.Fatalf("normalized %+v", got)
	}
	var many []CleanupNote
	for i := range MaxCleanupNotes + 5 {
		many = append(many, CleanupNote{TaskKey: "t" + string(rune('a'+i%26)) + string(rune('a'+i/26)), Code: CleanupNoteProcessEndNotRecorded})
	}
	if n := len(NormalizeCleanupNotes(many)); n != MaxCleanupNotes {
		t.Fatalf("kept %d notes", n)
	}
	if NormalizeCleanupNotes(nil) != nil {
		t.Fatal("no notes must stay nil")
	}
}

// TC-1176: the run screen has a plain sentence for every code of the closed
// set (web/src/locales/run-progress-ko.ts, recovery.notes).
func TestEveryCleanupNoteHasScreenWording(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "web", "src", "locales", "run-progress-ko.ts"))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range CleanupNoteCodes() {
		if !strings.Contains(string(raw), "      "+c+": '") {
			t.Fatalf("no screen wording for %s", c)
		}
	}
}

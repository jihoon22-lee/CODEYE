package nodeproto

import (
	"slices"
	"strings"
)

// Codes the node agent adds when its own journal, not a process's executor
// result, makes an attempt's cleanup uncertain.
const (
	// CleanupNoteSourceAcquireUnfinished: the source acquisition started but
	// its end was never journaled.
	CleanupNoteSourceAcquireUnfinished = "source_acquire_unfinished"
	// CleanupNoteSourceAcquireUncertain: the source acquisition ended without
	// confirming that its Git processes are gone.
	CleanupNoteSourceAcquireUncertain = "source_acquire_uncertain"
	// CleanupNoteProcessEndNotRecorded: a started task process has no
	// journaled end.
	CleanupNoteProcessEndNotRecorded = "process_end_not_recorded"
	// CleanupNoteJournalTorn: the journal had a torn tail, so records of the
	// attempt may be missing.
	CleanupNoteJournalTorn = "journal_torn"
	// CleanupNoteNotRecorded: a process ended uncertain without a recorded
	// reason (a worker that predates the notes).
	CleanupNoteNotRecorded = "note_not_recorded"
)

// cleanupNoteCodes is the closed set of cleanup notes: the executor's codes
// (executor.CleanupNoteCodes, kept equal by a test) and the agent's above.
var cleanupNoteCodes = []string{
	"main_process_not_reaped", "output_pipe_held_open", "containment_query_failed",
	"termination_not_confirmed", "proc_scan_failed", "processes_remain_after_kill",
	"escaped_descendant_alive", "process_group_still_present",
	"terminate_job_failed", "job_query_failed", "job_processes_remain_after_kill",
	"job_processes_remain", "suspended_process_not_reaped",
	CleanupNoteSourceAcquireUnfinished, CleanupNoteSourceAcquireUncertain, CleanupNoteProcessEndNotRecorded,
	CleanupNoteJournalTorn, CleanupNoteNotRecorded,
}

// CleanupNoteCodes returns the closed set of cleanup notes.
func CleanupNoteCodes() []string { return slices.Clone(cleanupNoteCodes) }

// ValidCleanupNote reports whether code is in the closed set.
func ValidCleanupNote(code string) bool { return slices.Contains(cleanupNoteCodes, code) }

// MaxCleanupNotes bounds the notes of one complete request.
const MaxCleanupNotes = 32

// CleanupNote is one reason an attempt's cleanup is uncertain: a code of
// the closed set and, when one task's process caused it, that task's key.
type CleanupNote struct {
	TaskKey string `json:"task_key,omitempty"`
	Code    string `json:"code"`
}

// Valid reports whether n has a known code and a well-formed or empty task key.
func (n CleanupNote) Valid() bool {
	return ValidCleanupNote(n.Code) && (n.TaskKey == "" || ValidTaskKey(n.TaskKey))
}

// NormalizeCleanupNotes keeps the valid notes once each, ordered by task key
// then code, at most MaxCleanupNotes. Invalid notes are dropped, never
// turned into a rejection: a reason is an explanation, and losing one must
// not cost the attempt its completion.
func NormalizeCleanupNotes(in []CleanupNote) []CleanupNote {
	var out []CleanupNote
	for _, n := range in {
		if n.Valid() && !slices.Contains(out, n) {
			out = append(out, n)
		}
	}
	slices.SortFunc(out, func(a, b CleanupNote) int {
		if c := strings.Compare(a.TaskKey, b.TaskKey); c != 0 {
			return c
		}
		return strings.Compare(a.Code, b.Code)
	})
	if len(out) > MaxCleanupNotes {
		out = out[:MaxCleanupNotes]
	}
	return out
}

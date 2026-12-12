package executor

import "strings"

// Cleanup notes say why Run could not confirm cleanup. Result.CleanupNote
// joins one or more of them with commas. The set is closed: the worker, the
// node agent and the controller accept only these codes
// (nodeproto.ValidCleanupNote), so a note never carries free text.
const (
	// Linux and Windows.
	CleanupNoteMainProcessNotReaped     = "main_process_not_reaped"
	CleanupNoteOutputPipeHeldOpen       = "output_pipe_held_open"
	CleanupNoteContainmentQueryFailed   = "containment_query_failed"
	CleanupNoteTerminationNotConfirmed  = "termination_not_confirmed"
	CleanupNoteProcScanFailed           = "proc_scan_failed"
	CleanupNoteProcessesRemainAfterKill = "processes_remain_after_kill"
	CleanupNoteEscapedDescendantAlive   = "escaped_descendant_alive"
	CleanupNoteProcessGroupStillPresent = "process_group_still_present"
	// Windows Job Object.
	CleanupNoteTerminateJobFailed          = "terminate_job_failed"
	CleanupNoteJobQueryFailed              = "job_query_failed"
	CleanupNoteJobProcessesRemainAfterKill = "job_processes_remain_after_kill"
	CleanupNoteJobProcessesRemain          = "job_processes_remain"
	CleanupNoteSuspendedProcessNotReaped   = "suspended_process_not_reaped"
)

// CleanupNoteCodes lists every code Run may put in Result.CleanupNote.
func CleanupNoteCodes() []string {
	return []string{
		CleanupNoteMainProcessNotReaped, CleanupNoteOutputPipeHeldOpen, CleanupNoteContainmentQueryFailed,
		CleanupNoteTerminationNotConfirmed, CleanupNoteProcScanFailed, CleanupNoteProcessesRemainAfterKill,
		CleanupNoteEscapedDescendantAlive, CleanupNoteProcessGroupStillPresent,
		CleanupNoteTerminateJobFailed, CleanupNoteJobQueryFailed, CleanupNoteJobProcessesRemainAfterKill,
		CleanupNoteJobProcessesRemain, CleanupNoteSuspendedProcessNotReaped,
	}
}

// CleanupNotes splits Result.CleanupNote into its codes (nil when empty).
func (r Result) CleanupNotes() []string {
	if r.CleanupNote == "" {
		return nil
	}
	return strings.Split(r.CleanupNote, ",")
}

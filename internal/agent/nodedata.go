package agent

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/jihoon22-lee/CODEYE/internal/retention"
)

// What the journal says about the node data retention may remove
// (docs/OPERATIONS.md#보존-정리, decision A98). The rule: a directory that
// cannot be shown to belong to an attempt that finished with a confirmed
// cleanup stays, and the sweep counts why.

// WorkspaceRule answers, for the journal j (nil: there is none), why the
// working copy ws-<id> of an attempt stays, or "" when the attempt finished
// with a confirmed cleanup. inUse are attempts a worker holds now. The
// answer is computed from a copy, so j may change afterwards.
func WorkspaceRule(j *Journal, inUse map[string]bool) func(attemptID string) string {
	known := map[string]string{}
	if j != nil {
		for id, a := range j.Attempts {
			switch {
			case !a.Done:
				known[id] = retention.KeptInUse
			case a.KeepsWorkspace():
				known[id] = retention.KeptAwaitingOperator
			default:
				known[id] = ""
			}
		}
	}
	return func(id string) string {
		if inUse[id] {
			return retention.KeptInUse
		}
		if reason, ok := known[id]; ok {
			return reason
		}
		return retention.KeptUnknown
	}
}

// AwaitingOperator reports whether an attempt in j finished without a
// confirmed cleanup. A first attempt works inside its snapshot copy
// (acquire-*/workspace) and the journal does not name that copy, so while
// this is true the copies that cannot be tied to a confirmed snapshot stay.
func AwaitingOperator(j *Journal) bool {
	if j == nil {
		return false
	}
	for _, a := range j.Attempts {
		if a.Done && a.KeepsWorkspace() {
			return true
		}
	}
	return false
}

// RetiredRule answers why a retired agent directory stays, or "" when its
// journal shows every attempt finished with a confirmed cleanup and every
// working copy in it belongs to such an attempt. A directory without a
// journal may go only when it holds no snapshot or working copy.
func RetiredRule(dir string) string {
	j, err := ReadJournal(filepath.Join(dir, "journal.jsonl"))
	switch {
	case errors.Is(err, os.ErrNotExist):
		j = nil
	case err != nil || j.Torn:
		return retention.KeptUnreadable
	}
	if AwaitingOperator(j) {
		return retention.KeptAwaitingOperator
	}
	if j != nil {
		for _, a := range j.Attempts {
			if !a.Done {
				return retention.KeptInUse
			}
		}
		for _, p := range j.Pending {
			if p.CleanupState != "confirmed" {
				return retention.KeptAwaitingOperator
			}
		}
	}
	items, err := os.ReadDir(filepath.Join(dir, "data"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return retention.KeptUnreadable
	}
	for _, it := range items {
		name := it.Name()
		switch {
		case strings.HasPrefix(name, "ws-"):
			if j == nil || j.Attempts[strings.TrimPrefix(name, "ws-")] == nil {
				return retention.KeptUnknown
			}
		case strings.HasPrefix(name, "acquire-"):
			if j == nil {
				return retention.KeptUnknown
			}
		}
	}
	return ""
}

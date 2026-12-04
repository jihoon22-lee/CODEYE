package review

import (
	"testing"

	"github.com/jihoon22-lee/CODEYE/internal/worker/review/record"
)

// TC-840: a file withheld because the secrets analyzer did not show it
// read is not reported as a detection: its removed lines give
// not_secret_scanned and its review source source_file_not_secret_scanned;
// a detected file keeps secret_file and secret_file_withheld.
func TestUnreadFilesHaveTheirOwnReason(t *testing.T) {
	j := changedModules(t, guard, "")
	f := j.Snapshot.Change.Files[1]
	var entry = j.Snapshot.Manifest.Entries[0]
	for _, e := range j.Snapshot.Manifest.Entries {
		if e.Path == f.Path {
			entry = e
		}
	}
	for _, c := range []struct {
		unread           bool
		removed, sources string
	}{
		{true, record.RemovedWithheldNotSecretScanned, record.ScopeReasonNotSecretScanned},
		{false, record.RemovedWithheldSecretFile, record.ScopeReasonWithheld},
	} {
		s := &roleStage{j: j, screen: secretScreen{withheld: map[string]bool{f.Path: true}, unread: map[string]bool{f.Path: c.unread}}}
		if blocks, why := s.removedOf(j.Snapshot.Change, f); why != c.removed || len(blocks) != 0 {
			t.Fatalf("unread %v: removed lines %d, reason %q", c.unread, len(blocks), why)
		}
		if _, why, err := s.reviewSource(entry); err != nil || why != c.sources {
			t.Fatalf("unread %v: source reason %q %v", c.unread, why, err)
		}
		if _, why, err := s.screenedSource(entry); err != nil || why != c.sources {
			t.Fatalf("unread %v: tool read reason %q %v", c.unread, why, err)
		}
	}
}

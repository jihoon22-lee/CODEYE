//go:build linux

package agent

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/nodeproto"
)

// oldDir makes dir (with one file) and dates both 40 days back.
func oldDir(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	f := filepath.Join(dir, "f")
	if err := os.WriteFile(f, []byte("0123456789"), 0o600); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-40 * 24 * time.Hour)
	for _, p := range []string{f, dir} {
		if err := os.Chtimes(p, old, old); err != nil {
			t.Fatal(err)
		}
	}
}

// cacheSnapshot records root as the copy of digest in the agent's cache.
func cacheSnapshot(t *testing.T, state, digest, root string) {
	t.Helper()
	b, _ := json.Marshal(snapshotEntry{ManifestDigest: digest, Root: root, CreatedAt: time.Now().UTC()})
	f, err := os.OpenFile(filepath.Join(state, "snapshots.jsonl"), os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.Write(append(b, '\n')); err != nil {
		t.Fatal(err)
	}
}

// writeJournal appends recs to the journal in state (creating both).
func writeJournal(t *testing.T, state string, recs ...Record) {
	t.Helper()
	if err := os.MkdirAll(state, 0o700); err != nil {
		t.Fatal(err)
	}
	j, err := OpenJournal(filepath.Join(state, "journal.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer j.Close()
	for _, r := range recs {
		if err := j.Append(r); err != nil {
			t.Fatal(err)
		}
	}
}

// finished are the records of an attempt that finished with cleanup state.
func finished(id, state string) []Record {
	return []Record{{Kind: RecAttemptAssigned, AttemptID: id, WorkerID: domain.NewID(), RunID: domain.NewID(), Epoch: 1},
		{Kind: RecAttemptDone, AttemptID: id, Outcome: "failed", CleanupState: state}}
}

func waitSweep(t *testing.T, fc *fakeController) nodeproto.RetentionSweepReport {
	t.Helper()
	select {
	case rep := <-fc.sweepCh:
		return rep
	case <-time.After(20 * time.Second):
		t.Fatal("no retention sweep reported")
	}
	return nodeproto.RetentionSweepReport{}
}

// TC-507 (node part): the default report mode counts old snapshot copies,
// workspaces and retired agent directories and removes nothing; apply
// removes them except a snapshot copy the controller says a run still
// needs, forgets the removed copies in the snapshot cache, and reports the
// counts.
func TestNodeRetentionSweep(t *testing.T) {
	for _, mode := range []string{RetentionReport, RetentionApply} {
		t.Run(mode, func(t *testing.T) {
			h := newHarness(t, "succeed")
			data := filepath.Join(h.state, "data")
			released, needed, orphan := filepath.Join(data, "acquire-released"), filepath.Join(data, "acquire-needed"), filepath.Join(data, "acquire-orphan")
			wsID := domain.NewID()
			ws := filepath.Join(data, "ws-"+wsID)
			writeJournal(t, h.state, finished(wsID, "confirmed")...)
			fresh := filepath.Join(data, "ws-"+domain.NewID())
			retired := h.state + ".retired-20300101"
			for _, d := range []string{released, needed, orphan, ws, retired} {
				oldDir(t, d)
			}
			if err := os.MkdirAll(fresh, 0o700); err != nil {
				t.Fatal(err)
			}
			dReleased, dNeeded := strings.Repeat("a", 64), strings.Repeat("b", 64)
			cacheSnapshot(t, h.state, dReleased, released)
			cacheSnapshot(t, h.state, dNeeded, needed)
			h.fc.keepSnapshots[dNeeded] = true

			cfg := testConfig(h.fc.srv.URL, h.state, h.token, h.rootID, h.src, "worker-none")
			cfg.RetentionMode, cfg.RetentionFirst = mode, 100*time.Millisecond
			startAgent(t, cfg)
			rep := waitSweep(t, h.fc)
			exists := func(p string) bool { _, err := os.Stat(p); return err == nil }
			if rep.Mode != mode || rep.Outcome != nodeproto.SweepSucceeded || rep.OlderThanSeconds != int64(DefaultRetentionOlderThan/time.Second) {
				t.Fatalf("report %+v", rep)
			}
			if !exists(fresh) {
				t.Fatal("a recent workspace was removed")
			}
			if mode == RetentionReport {
				if rep.Candidates != 5 || rep.Removed != 0 || len(h.fc.released) != 0 {
					t.Fatalf("report mode %+v released %v", rep, h.fc.released)
				}
				for _, d := range []string{released, needed, orphan, ws, retired} {
					if !exists(d) {
						t.Fatalf("report mode removed %s", d)
					}
				}
				return
			}
			if rep.Candidates != 4 || rep.Removed != 4 || rep.Detail["snapshots_kept_needed"] != 1 || rep.RemovedBytes != 40 {
				t.Fatalf("apply %+v", rep)
			}
			for _, d := range []string{released, orphan, ws, retired} {
				if exists(d) {
					t.Fatalf("%s not removed", d)
				}
			}
			if !exists(needed) {
				t.Fatal("the snapshot copy a run needs was removed")
			}
			c, err := openSnapshotCache(filepath.Join(h.state, "snapshots.jsonl"))
			if err != nil || c.get(dReleased) != "" || c.get(dNeeded) != needed {
				t.Fatalf("cache after the sweep: %v %q %q", err, c.get(dReleased), c.get(dNeeded))
			}
		})
	}
	if _, err := New(Config{ControllerURL: "http://127.0.0.1:1", StateDir: t.TempDir(), RetentionMode: "sometimes"}); err == nil {
		t.Fatal("an unknown retention mode was accepted")
	}
	if _, err := New(Config{ControllerURL: "http://127.0.0.1:1", StateDir: t.TempDir(), RetentionOlderThan: time.Minute}); err == nil {
		t.Fatal("an age under an hour was accepted")
	}
	if _, err := New(Config{ControllerURL: "http://127.0.0.1:1", StateDir: t.TempDir(), RetentionOlderThan: nodeproto.MaxRetentionAge + time.Hour}); err == nil {
		t.Fatal("an age over 36500 days was accepted")
	}
	if _, err := New(Config{ControllerURL: "http://127.0.0.1:1", StateDir: t.TempDir(), RetentionEvery: nodeproto.MaxRetentionEvery + time.Hour}); err == nil {
		t.Fatal("a period over 720h was accepted")
	}
}

// TC-507 (node part): a working copy whose attempt finished without a
// confirmed cleanup (its run waits for the operator) is never removed, also
// after the journal was compacted; one whose cleanup was confirmed goes and
// stays recorded by compaction while its copy is there. While an attempt
// awaits the operator, a snapshot copy without a digest (where a first
// attempt worked) is kept too. A working copy the journal does not know is
// kept. A retired agent directory whose journal shows an attempt awaiting
// the operator, or that has no journal but holds copies, is kept; one whose
// journal shows every attempt confirmed goes. Every kept one is counted.
func TestSweepKeepsWhatItCannotProveConfirmed(t *testing.T) {
	h := newHarness(t, "succeed")
	data := filepath.Join(h.state, "data")
	waiting, confirmed, unknown := domain.NewID(), domain.NewID(), domain.NewID()
	for _, id := range []string{waiting, confirmed, unknown} {
		oldDir(t, filepath.Join(data, "ws-"+id))
	}
	oldDir(t, filepath.Join(data, "acquire-undigested"))
	writeJournal(t, h.state, append(finished(waiting, "uncertain"), finished(confirmed, "confirmed")...)...)
	j, err := OpenJournal(filepath.Join(h.state, "journal.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if err := j.Compact(); err != nil {
		t.Fatal(err)
	}
	if err := j.Close(); err != nil {
		t.Fatal(err)
	}
	read, err := ReadJournal(filepath.Join(h.state, "journal.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if a := read.Attempts[waiting]; a == nil || !a.KeepsWorkspace() {
		t.Fatalf("compaction dropped the attempt awaiting the operator: %+v", a)
	}
	if a := read.Attempts[confirmed]; a == nil || a.KeepsWorkspace() {
		t.Fatalf("compaction dropped the confirmed attempt whose copy is there: %+v", a)
	}

	// Retired directories: one awaiting the operator, one confirmed, one
	// without a journal but with a working copy, one without either.
	retiredWaiting, retiredDone := h.state+".retired-1", h.state+".retired-2"
	retiredBare, retiredEmpty := h.state+".retired-3", h.state+".retired-4"
	rw, rd := domain.NewID(), domain.NewID()
	writeJournal(t, retiredWaiting, finished(rw, "uncertain")...)
	writeJournal(t, retiredDone, finished(rd, "confirmed")...)
	oldDir(t, filepath.Join(retiredWaiting, "data", "ws-"+rw))
	oldDir(t, filepath.Join(retiredDone, "data", "ws-"+rd))
	oldDir(t, filepath.Join(retiredBare, "data", "ws-"+domain.NewID()))
	oldDir(t, retiredEmpty)
	for _, d := range []string{retiredWaiting, retiredDone, retiredBare} {
		old := time.Now().Add(-40 * 24 * time.Hour)
		for _, p := range []string{filepath.Join(d, "journal.jsonl"), filepath.Join(d, "data"), d} {
			_ = os.Chtimes(p, old, old)
		}
	}

	cfg := testConfig(h.fc.srv.URL, h.state, h.token, h.rootID, h.src, "worker-none")
	cfg.RetentionMode, cfg.RetentionFirst = RetentionApply, 100*time.Millisecond
	startAgent(t, cfg)
	rep := waitSweep(t, h.fc)
	if rep.Removed != 3 || rep.Detail["workspace_kept_awaiting_operator"] != 1 || rep.Detail["workspace_kept_unknown"] != 1 ||
		rep.Detail["snapshot_kept_awaiting_operator"] != 1 || rep.Detail["retired_agent_kept_awaiting_operator"] != 1 ||
		rep.Detail["retired_agent_kept_unknown"] != 1 {
		t.Fatalf("sweep %+v", rep)
	}
	exists := func(p string) bool { _, err := os.Stat(p); return err == nil }
	for _, p := range []string{filepath.Join(data, "ws-"+waiting), filepath.Join(data, "ws-"+unknown), filepath.Join(data, "acquire-undigested"), retiredWaiting, retiredBare} {
		if !exists(p) {
			t.Fatalf("%s was removed", p)
		}
	}
	for _, p := range []string{filepath.Join(data, "ws-"+confirmed), retiredDone, retiredEmpty} {
		if exists(p) {
			t.Fatalf("%s was kept", p)
		}
	}
}

// TC-507 (node part): a sweep whose scan reaches its bound reports that it
// was cut short (more, detail scan_cut_short) instead of presenting partial
// counts as the whole. Report removes nothing; apply removes only what the
// scan fully looked at. Only an apply sweep that removed something is
// followed up a minute later; one that was cut short without progress waits
// the period (claims are not paused every minute for nothing).
func TestSweepReportsAScanCutShort(t *testing.T) {
	saved := retentionScanFiles
	t.Cleanup(func() { retentionScanFiles = saved })
	// Each old directory costs two entries to list (itself and its file):
	// the budget lists the first two and stops at the third.
	retentionScanFiles = 4
	for _, mode := range []string{RetentionReport, RetentionApply} {
		t.Run(mode, func(t *testing.T) {
			h := newHarness(t, "succeed")
			data := filepath.Join(h.state, "data")
			names := []string{"acquire-a", "acquire-b", "acquire-c"}
			for _, d := range names {
				oldDir(t, filepath.Join(data, d))
			}
			cfg := testConfig(h.fc.srv.URL, h.state, h.token, h.rootID, h.src, "worker-none")
			cfg.RetentionMode, cfg.RetentionFirst = mode, 100*time.Millisecond
			startAgent(t, cfg)
			rep := waitSweep(t, h.fc)
			if !rep.More || rep.Detail["scan_cut_short"] != 1 || rep.Candidates != 2 {
				t.Fatalf("sweep %+v", rep)
			}
			exists := func(d string) bool { _, err := os.Stat(filepath.Join(data, d)); return err == nil }
			if mode == RetentionReport {
				if rep.Removed != 0 || !exists("acquire-a") || !exists("acquire-b") || !exists("acquire-c") {
					t.Fatalf("report mode removed data: %+v", rep)
				}
				return
			}
			if rep.Removed != 2 || exists("acquire-a") || exists("acquire-b") || !exists("acquire-c") {
				t.Fatalf("apply after a cut scan: %+v", rep)
			}
		})
	}
	day := 24 * time.Hour
	for _, c := range []struct {
		rep  nodeproto.RetentionSweepReport
		want time.Duration
	}{
		{nodeproto.RetentionSweepReport{Mode: RetentionApply, More: true, Removed: 2}, retentionFollowUp},
		{nodeproto.RetentionSweepReport{Mode: RetentionApply, More: true}, day},
		{nodeproto.RetentionSweepReport{Mode: RetentionReport, More: true}, day},
		{nodeproto.RetentionSweepReport{Mode: RetentionApply, Removed: 2}, day},
	} {
		if got := nextSweep(c.rep, day); got != c.want {
			t.Errorf("next sweep after %+v: %v, want %v", c.rep, got, c.want)
		}
	}
}

//go:build !windows

package gitleaks

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/anypack"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/anypack/anypacktest"
	"github.com/jihoon22-lee/CODEYE/internal/worker/analysis/pack/packtest"
	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
)

// hangingRead is a fake gitleaks whose ordinary scan is clean and whose
// read check scan ignores its --timeout and hangs.
const hangingRead = `case "$*" in
*--timeout*) sleep 30; exit 0;;
esac
printf '{"codeye_end":true,"findings":0}\n'
printf '10:11PM INF scanned ~1 bytes (1 bytes) in 1ms\n10:11PM INF no leaks found\n' >&2
exit 0
`

// TC-829: a read check scan that does not stop at gitleaks' own budget is
// stopped by the executor past readGrace: its process group is ended and
// found empty, the task is timed_out like a scan past its limit (the
// review then screens nothing, recorded), and the copy is removed. The
// read check's clock stands still, so however slow the runner the scan
// starts with its whole budget and the executor's limit decides.
func TestReadCheckPastItsGraceIsAStoppedTask(t *testing.T) {
	savedGrace, savedClock := readGrace, readClock
	start := time.Now()
	readGrace, readClock = time.Second, func() time.Time { return start }
	t.Cleanup(func() { readGrace, readClock = savedGrace, savedClock })
	a, err := New(Settings{Executable: fakeGitleaks(t, "v8.30.1", hangingRead), Timeout: 3 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	fx := anypacktest.New(t, "", cleanFiles(), domain.Scope{})
	rr := &resultRunner{}
	started := time.Now()
	res := packtest.RunTask(t, a, fx.Job, Name, rr)
	if took := time.Since(started); took > 25*time.Second {
		t.Fatalf("took %s", took)
	}
	if res.Status != domain.TaskTimedOut || res.Reason != anypack.ReasonTimeout {
		t.Fatalf("%s/%s", res.Status, res.Reason)
	}
	last := rr.results[len(rr.results)-1]
	if last.Status != executor.StatusTimedOut || last.Cleanup != executor.CleanupConfirmed || !isReadScan(rr.specs[len(rr.specs)-1]) {
		t.Fatalf("read check run %+v", last)
	}
	if _, err := os.Stat(filepath.Join(fx.Job.Scratch, "analyzers", Name, "read")); !os.IsNotExist(err) {
		t.Fatalf("the read copy stayed: %v", err)
	}
}

//go:build codeye_measure && linux

package main

import (
	"encoding/json"
	"fmt"
	"os"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestMeasureVerifyDB(t *testing.T) {
	pool, _ := isolatedStore(t)
	_, insert := reportInserter(t, pool)
	// Run each size in its own process so ru_maxrss includes only this case.
	size := 20
	if os.Getenv("CODEYE_TEST_REVISION_MIB") == "4" {
		size = 4
	}
	count := 500 / size
	var m map[string]any
	if err := json.Unmarshal(pinnedBody(t, "31", "report.json"), &m); err != nil {
		t.Fatal(err)
	}
	f := m["findings"].([]any)[0].(map[string]any)
	f["impact"] = ""
	empty, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < count; i++ {
		f["impact"] = fmt.Sprintf("%03d", i) + strings.Repeat("x", (size<<20)-len(empty)-3)
		raw, err := json.Marshal(m)
		if err != nil || len(raw) != size<<20 {
			t.Fatal(err, len(raw))
		}

		insert("31", raw)
	}
	before := auditRows(t, pool)
	var a, b runtime.MemStats
	var u, v syscall.Rusage
	runtime.GC()
	runtime.ReadMemStats(&a)
	syscall.Getrusage(syscall.RUSAGE_SELF, &u)
	start := time.Now()
	code, out, _ := cli(t, "report", "verify", "--format", "json")
	d := time.Since(start)
	syscall.Getrusage(syscall.RUSAGE_SELF, &v)
	runtime.ReadMemStats(&b)
	var res verifyResult
	if err := json.Unmarshal([]byte(out), &res); err != nil || code != verifyAllOpened || res.Opened != count || !res.Complete || res.Failed != 0 || res.PolicyRefused != 0 || before != auditRows(t, pool) {
		t.Fatal(err, code, res.Opened, res.Complete, res.Failed)
	}
	z, _ := json.Marshal(map[string]any{"name": "verifydb", "ms": float64(d) / 1e6, "cpu": float64(v.Utime.Nano()+v.Stime.Nano()-u.Utime.Nano()-u.Stime.Nano()) / 1e6, "mib": float64(b.TotalAlloc-a.TotalAlloc) / (1 << 20), "peakMiB": float64(v.Maxrss) / 1024, "opened": res.Opened, "failed": res.Failed, "refused": res.PolicyRefused, "bytes": 500 << 20})
	fmt.Println("MEASURE", string(z))
}

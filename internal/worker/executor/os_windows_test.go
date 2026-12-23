//go:build windows

package executor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

func platformHelper(mode string, args []string) bool {
	switch mode {
	case "hold-worker-job":
		self, _ := os.Executable()
		child := exec.Command(self, helperArg, "tree", "2", "wait")
		release, err := StartWorkerJob(child)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(3)
		}
		defer release()
		_ = child.Wait()
	case "breakaway":
		// A child asking to leave the job must be refused (no BREAKAWAY_OK).
		self, _ := os.Executable()
		c := exec.Command(self, helperArg, "sleep")
		c.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_BREAKAWAY_FROM_JOB}
		if err := c.Start(); err != nil {
			fmt.Print("breakaway_denied")
			return true
		}
		_ = c.Process.Kill()
		fmt.Print("breakaway_allowed")
	case "handoff":
		// The main process starts an intermediate and exits once it is ready;
		// the intermediate starts a sleeping child only after the main
		// process has exited, so that member appears during the settle.
		self, _ := os.Executable()
		c := exec.Command(self, helperArg, "handoff-child")
		if err := c.Start(); err != nil || !waitForFile("handoff-ready", 60*time.Second) {
			os.Exit(3)
		}
		fmt.Print("main exiting")
	case "handoff-child":
		parent, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(os.Getppid()))
		if err != nil {
			os.Exit(3)
		}
		writePid("handoff-ready")
		_, _ = windows.WaitForSingleObject(parent, 60000)
		self, _ := os.Executable()
		c := exec.Command(self, helperArg, "sleep")
		if err := c.Start(); err != nil {
			os.Exit(3)
		}
		_ = os.WriteFile("grandchild.tmp", []byte(strconv.Itoa(c.Process.Pid)), 0o600)
		_ = os.Rename("grandchild.tmp", "grandchild")
	case "has-console":
		if _, err := windows.GetConsoleCP(); err == nil {
			fmt.Print("console")
		} else {
			fmt.Print("none")
		}
	case "fresh-console":
		// Started with DETACHED_PROCESS by the test, so every console tool
		// this process starts gets a console (and console host) of its own.
		freshConsoleReport()
	default:
		return false
	}
	return true
}

// observePlainExits starts a helper that only exits, n times, in a Job like
// Run does, and reads the Job from the moment the main handle is signalled
// until a reading is empty, pausing pollInterval between readings as the
// executor does (reading without a pause measured a slower console host
// teardown on a loaded runner than the executor ever sees). A member other
// than the main process is recorded by image base name and sorted by
// classifyMember; it gives up after membershipGiveUp.
func observePlainExits(n int, pipes bool) membershipSummary {
	s := membershipSummary{Shapes: map[string]int{}, OtherImages: map[string]int{}, ToolImages: map[string]int{}}
	self, err := os.Executable()
	if err != nil {
		s.Errors = append(s.Errors, "executable unknown")
		return s
	}
	for range n {
		cmd := exec.Command(self, helperArg, "exit", "7")
		var r, w *os.File
		if pipes {
			if r, w, err = os.Pipe(); err != nil {
				s.Errors = append(s.Errors, "pipe failed")
				return s
			}
			cmd.Stdout, cmd.Stderr = w, w
			go func() { _, _ = io.Copy(io.Discard, r) }()
		}
		pp, fail := startContained(cmd)
		closeAll(w)
		if fail != nil {
			closeAll(r)
			s.Errors = append(s.Errors, "start: "+fail.code)
			continue
		}
		p := pp.(*winProc)
		s.Runs++
		<-p.exited()
		begin := time.Now()
		counted := map[uintptr]bool{}
		noTool, hostPast := false, false
		for first := true; ; first = false {
			rd, err := p.readJob()
			if err != nil {
				s.Errors = append(s.Errors, "read: "+err.Error())
				break
			}
			elapsed := time.Since(begin)
			v := classifyJob(rd, p.pid)
			// A list that did not fit holds at least one member that is not
			// the main process and cannot be named.
			tool, host := rd.moreData, false
			mainListed, others := false, 0
			if v != jobEmpty {
				for _, id := range rd.ids {
					if int(id) == p.pid {
						mainListed = true
						continue
					}
					others++
					image, terminated := memberImage(uint32(id))
					switch classifyMember(image, terminated) {
					case memberHost:
						host = true
					case memberTool:
						tool = true
					}
					if !counted[id] {
						counted[id] = true
						s.OtherImages[image]++
						if classifyMember(image, terminated) == memberTool {
							s.ToolImages[image]++
						}
					}
				}
			}
			if !tool && !noTool {
				noTool = true
				if !first {
					s.MaxToNoTool = max(s.MaxToNoTool, elapsed)
				}
			}
			if host && elapsed > jobSettle && !hostPast {
				hostPast = true
				s.HostPastSettle++
			}
			if v == jobEmpty {
				// Timed only when a reading was not empty; otherwise the
				// time is just this goroutine's scheduling.
				if !first {
					s.MaxToEmpty = max(s.MaxToEmpty, elapsed)
				}
				break
			}
			if first {
				s.NotEmptyFirst++
			}
			s.Shapes[fmt.Sprintf("%s active=%d assigned=%d listed=%d main_listed=%v others=%d more_data=%v",
				v, rd.active, rd.assigned, len(rd.ids), mainListed, others, rd.moreData)]++
			if elapsed > membershipGiveUp {
				s.NeverEmpty++
				break
			}
			time.Sleep(pollInterval)
		}
		_ = cmd.Wait()
		p.release()
		closeAll(r)
	}
	return s
}

// memberImage names the image of a Job member by its base name and reports
// whether its process had already terminated. A name that cannot be read is
// "(no image name)" or "(cannot open)".
func memberImage(pid uint32) (image string, terminated bool) {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION|windows.SYNCHRONIZE, false, pid)
	if err != nil {
		// No process with that PID any more: the Job still counted it.
		return "(cannot open)", errors.Is(err, windows.ERROR_INVALID_PARAMETER)
	}
	defer windows.CloseHandle(h)
	if ev, err := windows.WaitForSingleObject(h, 0); err == nil && ev == windows.WAIT_OBJECT_0 {
		terminated = true
	}
	buf := make([]uint16, windows.MAX_LONG_PATH)
	n := uint32(len(buf))
	if err := windows.QueryFullProcessImageName(h, 0, &buf[0], &n); err != nil {
		return "(no image name)", terminated
	}
	return filepath.Base(windows.UTF16ToString(buf[:n])), terminated
}

type freshConsoleResult struct {
	OwnConsole   bool     `json:"own_console"`
	ChildConsole string   `json:"child_console"`
	Runs         int      `json:"runs"`
	Leftovers    int      `json:"leftovers"`
	NotConfirmed []string `json:"not_confirmed"`
	// LeftoverReadings holds the Detail of each run reported as a leftover:
	// the Job reading that ended the settle.
	LeftoverReadings []string          `json:"leftover_readings"`
	Membership       membershipSummary `json:"membership"`
}

func freshConsoleReport() {
	var out freshConsoleResult
	_, err := windows.GetConsoleCP()
	out.OwnConsole = err == nil
	self, _ := os.Executable()
	wd, _ := os.Getwd()
	tmp, err := os.MkdirTemp("", "codeye-fresh-console-")
	if err != nil {
		os.Exit(3)
	}
	defer os.RemoveAll(tmp)
	spec := func(mode string, args ...string) Spec {
		return Spec{TaskID: "task-1", AttemptEpoch: 1, Executable: self, Args: append([]string{helperArg, mode}, args...),
			WorkspaceRoot: wd, Dir: wd, TempParent: tmp, Timeout: 60 * time.Second}
	}
	var e Executor
	out.ChildConsole = string(e.Run(context.Background(), spec("has-console")).Stdout.Data)
	for i := range 15 {
		res := e.Run(context.Background(), spec("exit", "7"))
		out.Runs++
		if res.LeftoverKilled {
			out.Leftovers++
			out.LeftoverReadings = append(out.LeftoverReadings, res.Detail)
		}
		if res.Status != StatusExited || res.Cleanup != CleanupConfirmed {
			out.NotConfirmed = append(out.NotConfirmed, fmt.Sprintf("run %d: %s/%s %s", i, res.Status, res.Cleanup, res.CleanupNote))
		}
	}
	out.Membership = observePlainExits(15, true)
	_ = json.NewEncoder(os.Stdout).Encode(out)
}

// processAlive reports whether pid is a running instance of this test
// binary; Windows reuses PIDs quickly, so the image path is compared too.
func processAlive(pid int) bool {
	h, err := windows.OpenProcess(windows.SYNCHRONIZE|windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return false
	}
	defer windows.CloseHandle(h)
	ev, err := windows.WaitForSingleObject(h, 0)
	if err != nil || ev != uint32(windows.WAIT_TIMEOUT) {
		return false
	}
	buf := make([]uint16, windows.MAX_LONG_PATH)
	n := uint32(len(buf))
	if err := windows.QueryFullProcessImageName(h, 0, &buf[0], &n); err != nil {
		return true // running but unidentifiable: treat as alive (conservative)
	}
	self, err := os.Executable()
	if err != nil {
		return true
	}
	a, errA := filepath.EvalSymlinks(windows.UTF16ToString(buf[:n]))
	b, errB := filepath.EvalSymlinks(self)
	if errA != nil || errB != nil {
		return true
	}
	return strings.EqualFold(a, b)
}

func TestJobBreakawayDenied(t *testing.T) {
	res := run(t, helperSpec(t, newWorkspace(t), "breakaway"))
	requireClean(t, res, StatusExited)
	if string(res.Stdout.Data) != "breakaway_denied" {
		t.Fatalf("stdout = %q", res.Stdout.Data)
	}
	if res.Resources.CPUScope != "job" || res.Resources.PeakMemoryScope != "job" {
		t.Fatalf("job accounting = %+v", res.Resources)
	}
	t.Logf("job peak memory bytes = %d", res.Resources.PeakMemoryBytes)
}

// A process that simply exits must never be reported as a leftover: for a
// moment after its handle is signalled the Job can still count the exited
// main process, listed under its PID or not listed at all.
func TestPlainExitNeverReportsLeftover(t *testing.T) {
	ws := newWorkspace(t)
	for i := range 150 {
		var e Executor
		res := e.Run(context.Background(), helperSpec(t, ws, "exit", "7"))
		if res.LeftoverKilled || res.Status != StatusExited || res.Cleanup != CleanupConfirmed {
			t.Fatalf("run %d: status=%s cleanup=%s note=%s leftover=%v", i, res.Status, res.Cleanup, res.CleanupNote, res.LeftoverKilled)
		}
	}
}

// Reads the Job directly in the window after a plain exit, with the helper's
// output on pipes (as Run does) and on the null device. The logged summary
// shows which readings occur and how long the Job takes to look empty; a
// member other than the main process is named by its image base name.
func TestJobMembershipAfterPlainExit(t *testing.T) {
	observePlainExits(60, true).check(t, "pipes")
	observePlainExits(60, false).check(t, "null device")
}

// The same plain exit when the executor runs without a console, so each tool
// gets a console host of its own instead of sharing the test runner's.
func TestPlainExitInFreshConsoleNeverReportsLeftover(t *testing.T) {
	cmd := exec.Command(helperExe(t), helperArg, "fresh-console")
	cmd.Dir = newWorkspace(t)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.DETACHED_PROCESS}
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("fresh-console helper: %v", err)
	}
	var r freshConsoleResult
	if err := json.Unmarshal(out, &r); err != nil {
		t.Fatalf("fresh-console output %q: %v", out, err)
	}
	t.Logf("own_console=%v child_console=%s runs=%d leftovers=%d not_confirmed=%v leftover_readings=%q", r.OwnConsole, r.ChildConsole, r.Runs, r.Leftovers, r.NotConfirmed, r.LeftoverReadings)
	if r.Leftovers > 0 || len(r.NotConfirmed) > 0 {
		t.Errorf("plain exit reported a leftover or unconfirmed cleanup")
	}
	r.Membership.check(t, "fresh console")
	if r.OwnConsole || r.ChildConsole != "console" {
		t.Skipf("the tools did not get a console of their own (executor console=%v, tool=%q)", r.OwnConsole, r.ChildConsole)
	}
}

// A descendant created only after the main process has exited, while the
// executor is still settling, is still reported as a leftover and killed.
func TestLeftoverStartedAfterMainExitIsKilled(t *testing.T) {
	for attempt := range 3 {
		ws := newWorkspace(t)
		res := run(t, helperSpec(t, ws, "handoff"))
		requireClean(t, res, StatusExited)
		if res.ExitCode == nil || *res.ExitCode != 0 || !res.LeftoverKilled {
			t.Fatalf("exit=%v leftover=%v", derefInt(res.ExitCode), res.LeftoverKilled)
		}
		path := filepath.Join(ws, "grandchild")
		if _, err := os.Stat(path); err != nil {
			t.Logf("attempt %d: the intermediate was killed before it started its child", attempt)
			continue
		}
		assertDead(t, readPidFile(t, path))
		return
	}
	t.Skip("the child created after the main process exited was never started within the settle bound")
}

func TestJobProcessIDsLayout(t *testing.T) {
	var l jobProcessIDs
	if unsafe.Offsetof(l.ids) != 8 || unsafe.Sizeof(l) != 8+8*unsafe.Sizeof(uintptr(0)) {
		t.Fatalf("ids offset=%d size=%d", unsafe.Offsetof(l.ids), unsafe.Sizeof(l))
	}
}

func TestBatchScriptRejected(t *testing.T) {
	ws := newWorkspace(t)
	f := filepath.Join(ws, "tool.CMD")
	if err := os.WriteFile(f, []byte("@echo off\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	spec := helperSpec(t, ws, "cwd")
	spec.Executable = f
	if res := run(t, spec); res.Reason != "batch_script_unsupported" {
		t.Fatalf("reason = %s", res.Reason)
	}
}

func TestWindowsTimeoutHasNoGracefulPhase(t *testing.T) {
	ws := newWorkspace(t)
	spec := helperSpec(t, ws, "sleep")
	spec.Timeout = 10 * time.Second
	res := run(t, spec)
	requireClean(t, res, StatusTimedOut)
	if res.Resources.GracefulStopUsed || res.ExitCode == nil || *res.ExitCode != 1 {
		t.Fatalf("graceful=%v exit=%v", res.Resources.GracefulStopUsed, derefInt(res.ExitCode))
	}
	assertDead(t, readPidFile(t, filepath.Join(ws, "sleep")))
}

// The owner is a separate OS process so the kernel, not a Go defer, closes
// its Job handle. Held process handles identify exactly the original tree.
func TestAgentDeathClosesWorkerJob(t *testing.T) {
	dir := newWorkspace(t)
	owner := exec.Command(helperExe(t), helperArg, "hold-worker-job")
	owner.Dir = dir
	if err := owner.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = owner.Process.Kill(); _ = owner.Wait() })
	var handles []windows.Handle
	for i := 0; i <= 2; i++ {
		pid := readPidFile(t, filepath.Join(dir, fmt.Sprintf("pid-%d", i)))
		h, err := windows.OpenProcess(windows.SYNCHRONIZE|windows.PROCESS_TERMINATE, false, uint32(pid))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = windows.TerminateProcess(h, 1); _ = windows.CloseHandle(h) })
		if state, err := windows.WaitForSingleObject(h, 0); err != nil || state != uint32(windows.WAIT_TIMEOUT) {
			t.Fatal("worker tree was not running")
		}
		handles = append(handles, h)
	}
	if err := owner.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	for _, h := range handles {
		if state, err := windows.WaitForSingleObject(h, 10000); err != nil || state != windows.WAIT_OBJECT_0 {
			t.Fatal("worker tree survived agent shutdown")
		}
	}
}

// Reads the Job without a pause while a child and a grandchild outlive the
// main process, and logs every reading that classifyJob calls empty.
func TestLeftoverTreeReadings(t *testing.T) {
	shapes, empties := map[string]int{}, map[string]int{}
	runs, reads := 0, 0
	for i := range 80 {
		ws := newWorkspace(t)
		cmd := exec.Command(helperExe(t), helperArg, "tree", "2", "exit")
		cmd.Dir = ws
		pp, fail := startContained(cmd)
		if fail != nil {
			t.Fatalf("start: %+v", fail)
		}
		p := pp.(*winProc)
		<-p.exited()
		runs++
		begin := time.Now()
		window := 400 * time.Millisecond
		if i%4 == 3 {
			window = 2500 * time.Millisecond
		}
		for n := 0; time.Since(begin) < window; n++ {
			rd, err := p.readJob()
			if err != nil {
				t.Errorf("read: %v", err)
				break
			}
			reads++
			main := 0
			for _, id := range rd.ids {
				if int(id) == p.pid {
					main++
				}
			}
			v := classifyJob(rd, p.pid)
			shape := fmt.Sprintf("%s active=%d assigned=%d listed=%d main_listed=%d more_data=%v", v, rd.active, rd.assigned, len(rd.ids), main, rd.moreData)
			shapes[shape]++
			if v == jobEmpty {
				empties[fmt.Sprintf("run %d read %d at %s: %s", i, n, time.Since(begin).Round(time.Microsecond), shape)]++
			}
			if n > 200 {
				time.Sleep(time.Millisecond)
			}
		}
		_ = windows.TerminateJobObject(p.job, 1)
		_ = cmd.Wait()
		p.release()
	}
	t.Logf("runs=%d reads=%d", runs, reads)
	for k, n := range shapes {
		t.Logf("shape %6d  %s", n, k)
	}
	for k := range empties {
		t.Logf("EMPTY %s", k)
	}
}

package space

import (
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
	"github.com/jihoon22-lee/CODEYE/internal/worker/source"
)

// The test binary stands in for the codeye executable: it answers the two
// hidden subcommands a space starts.
func TestMain(m *testing.M) {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case InitCommand:
			os.Exit(InitMain(os.Args[2:]))
		case LoadCommand:
			os.Exit(LoadMain(context.Background(), os.Stdin, os.Stdout, os.Stderr))
		}
	}
	os.Exit(m.Run())
}

func self(t *testing.T) string {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return exe
}

var probed = sync.OnceValue(func() Availability {
	exe, err := os.Executable()
	if err != nil {
		return Availability{Detail: err.Error()}
	}
	return Probe(context.Background(), exe)
})

// needSpace skips where the node cannot open a space (a CI runner without
// unprivileged user namespaces): the reason is the product's own.
func needSpace(t *testing.T) {
	t.Helper()
	switch a := probed(); {
	case a.Available:
	case a.Reason == ReasonNamespaceDenied || a.Reason == ReasonMountDenied || a.Reason == ReasonProcDenied:
		t.Skipf("no isolated space on this host: %s (%s)", a.Reason, a.Detail)
	default:
		t.Fatalf("the probe failed: %s (%s)", a.Reason, a.Detail)
	}
}

// scripts/test_postgres.py asks this one whether the tests that need a space
// ran on this host.
func TestThisHostOpensASpace(t *testing.T) {
	needSpace(t)
}

// bench is one attempt of a test.
type bench struct {
	*Attempt
	t    *testing.T
	work string
	cfg  Config
}

func newBench(t *testing.T, change func(*Config)) bench {
	t.Helper()
	needSpace(t)
	dir := t.TempDir()
	cfg := Config{Self: self(t), Workspace: filepath.Join(dir, "work"), Dir: filepath.Join(dir, "state", "attempt"), TempParent: filepath.Join(dir, "tmp")}
	for _, d := range []string{cfg.Workspace, cfg.TempParent} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if change != nil {
		change(&cfg)
	}
	a, err := NewAttempt(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = source.Remove(cfg.Dir) })
	return bench{a, t, cfg.Workspace, cfg}
}

func (b bench) open(stage Stage) *Space {
	b.t.Helper()
	if stage.ID == "" {
		stage.ID = "test"
	}
	s, err := b.Open(b.t.Context(), &executor.Executor{}, stage)
	if err != nil {
		b.t.Fatal(err)
	}
	b.t.Cleanup(func() { s.Close() })
	return s
}

// run runs a command to its end and returns its exit code and output.
func run(t *testing.T, s *Space, command string) (int, string) {
	t.Helper()
	r, err := s.Run(t.Context(), command, "test")
	if err != nil {
		t.Fatalf("%s: %v", command, err)
	}
	if r.Command.ExitCode == nil {
		t.Fatalf("%s: %+v\n%s", command, r.Command, r.Output)
	}
	return *r.Command.ExitCode, r.Output
}

func sh(t *testing.T, s *Space, command string) string {
	t.Helper()
	code, out := run(t, s, command)
	if code != 0 {
		t.Fatalf("%s: exit %d\n%s", command, code, out)
	}
	return out
}

// marked are the processes of this computer whose environment holds mark.
func marked(mark string) []int {
	var out []int
	entries, _ := os.ReadDir("/proc")
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		if b, err := os.ReadFile("/proc/" + e.Name() + "/environ"); err == nil && strings.Contains(string(b), mark) {
			out = append(out, pid)
		}
	}
	return out
}

// A node that cannot open a space says why, before any command (TC-1664).
func TestProbeSaysWhatIsMissing(t *testing.T) {
	a := Probe(t.Context(), "/usr/bin/true")
	if a.Available || a.Reason != ReasonInitFailed || a.Detail == "" {
		t.Errorf("an executable without the init: %+v", a)
	}
	if a := probed(); !a.Available && a.Reason == "" {
		t.Errorf("no reason: %+v", a)
	}
}

// Commands see the system, the working copy and their own home, and nothing
// else of the node; they write only the copy, the home and /tmp (TC-1660).
func TestCommandsSeeOnlyWhatTheSpaceShows(t *testing.T) {
	var private, other, shared string
	b := newBench(t, func(c *Config) {
		root := filepath.Dir(c.Workspace)
		private, other, shared = filepath.Join(root, "private"), filepath.Join(root, "other"), filepath.Join(root, "tools", "app")
		for _, p := range []string{private + "/config", other + "/source.go", shared + "/bin/tool", shared + "/state/key"} {
			if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte("#!/bin/sh\necho tool ran\n"), 0o700); err != nil {
				t.Fatal(err)
			}
		}
		c.Tools, c.Hidden = []string{shared + "/bin/tool"}, []string{shared + "/state", private}
	})
	if err := os.WriteFile(filepath.Join(b.work, "in.txt"), []byte("copy\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	s := b.open(Stage{})
	home, _ := os.UserHomeDir()

	if got, want := sh(t, s, "id -u; id -g; pwd; echo $HOME; cat in.txt; tool"), fmt.Sprintf("%d\n%d\n/work\n/home/user\ncopy\ntool ran\n", os.Getuid(), os.Getgid()); got != want {
		t.Errorf("%q, want %q", got, want)
	}
	sh(t, s, "echo made > /work/out.txt && echo kept > ~/kept.txt && echo t > /tmp/t && test -f /var/tmp/t")
	if got, _ := os.ReadFile(filepath.Join(b.work, "out.txt")); string(got) != "made\n" {
		t.Errorf("the working copy got %q", got)
	}
	for _, p := range []string{private, other, b.cfg.Dir, home + "/.ssh", home + "/.bashrc", "/root", "/etc/shadow", "/etc/sudoers", "/etc/ssl/private", "/etc/maven/settings.xml", "/sys/kernel", "/run/systemd", "/var/lib"} {
		if code, out := run(t, s, "ls -d "+p); code == 0 {
			t.Errorf("%s is visible: %s", p, out)
		}
	}
	// The tool's directory holds a hidden one, so only the tool is there.
	if got := sh(t, s, "find "+shared+" -type f"); got != shared+"/bin/tool\n" {
		t.Errorf("of the tool's installation %q", got)
	}
	for _, c := range []string{"touch /usr/x", "touch /etc/x", "touch /x", "mkdir /opt/x", "echo > " + shared + "/bin/tool", "echo > /opt/codeye/bin/codeye", "touch /run/codeye/commands/x", "touch /proc/sys/kernel/hostname", "echo x > /etc/hosts"} {
		if code, out := run(t, s, c); code == 0 {
			t.Errorf("%s worked: %s", c, out)
		}
	}
	if got := sh(t, s, "ls / | tr '\\n' ' '; ls /home | tr '\\n' ' '"); strings.Contains(got, "mnt/") || !strings.HasSuffix(got, "user ") {
		t.Errorf("the root holds %s", got)
	}
}

// A hidden path in a system tree, which is shown whole, is covered (TC-1660).
func TestAHiddenPathOfTheSystemIsCovered(t *testing.T) {
	var dir, file string
	entries, _ := filepath.Glob("/usr/share/*/*")
	for _, p := range entries {
		st, err := os.Lstat(p)
		switch {
		case err != nil:
		case st.Mode().IsRegular() && st.Size() > 0:
			file = p
		case st.IsDir():
			if in, _ := os.ReadDir(p); len(in) > 0 {
				dir = p
			}
		}
	}
	if dir == "" || file == "" || filepath.Dir(file) == dir {
		t.Skip("nothing in /usr/share to hide")
	}
	s := newBench(t, func(c *Config) { c.Hidden = []string{dir, file} }).open(Stage{})
	if got := sh(t, s, "ls -A '"+dir+"' | wc -l; wc -c < '"+file+"'"); got != "0\n0\n" {
		t.Errorf("%s and %s hold %q", dir, file, got)
	}
}

// A command has no privilege over the namespaces it runs in, no way to gain
// one, and no hold on the init (TC-1660).
func TestCommandsHoldNoPrivilege(t *testing.T) {
	s := newBench(t, nil).open(Stage{})
	status := sh(t, s, "grep -E '^(Cap(Inh|Prm|Eff|Bnd|Amb)|NoNewPrivs)' /proc/self/status")
	for _, name := range []string{"CapInh", "CapPrm", "CapEff", "CapBnd", "CapAmb"} {
		if !strings.Contains(status, name+":\t0000000000000000\n") {
			t.Errorf("%s in\n%s", name, status)
		}
	}
	if !strings.Contains(status, "NoNewPrivs:\t1\n") {
		t.Errorf("no NoNewPrivs in\n%s", status)
	}
	for _, c := range []string{"mount -t tmpfs none /mnt", "umount /proc", "mount -o remount,rw /usr", "hostname other", "kill -9 1 && sleep 0.2 && ! kill -0 1", "ls /proc/1/fd/", "cat /proc/1/environ"} {
		if code, out := run(t, s, c); code == 0 {
			t.Errorf("%s worked: %s", c, out)
		}
	}
	// The init outlives a request to end from inside.
	run(t, s, "kill -TERM 1; kill -INT 1; kill -QUIT 1")
	if got := sh(t, s, "echo still here"); got != "still here\n" {
		t.Errorf("%q", got)
	}
}

// The network is an empty loopback: neither this computer's services nor an
// outside address answer, and the space's own servers do (TC-1660).
func TestCommandsReachOnlyTheInnerLoopback(t *testing.T) {
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	s := newBench(t, nil).open(Stage{})
	for _, addr := range []string{l.Addr().String(), "1.1.1.1:443", "192.168.0.1:80"} {
		host, port, _ := net.SplitHostPort(addr)
		if code, out := run(t, s, fmt.Sprintf("timeout 5 bash -c 'echo > /dev/tcp/%s/%s'", host, port)); code == 0 {
			t.Errorf("%s answered: %s", addr, out)
		}
	}
	if got := sh(t, s, "cat /proc/net/dev | tail -n +3 | cut -d: -f1 | tr -d ' \\n'"); got != "lo" {
		t.Errorf("interfaces %q", got)
	}
	env := sh(t, s, "env")
	if strings.Contains(env, "PROXY=http") || strings.Contains(env, "_proxy=http") {
		t.Errorf("a proxy without a gateway:\n%s", env)
	}
}

// Nothing of the worker's own environment reaches a command (TC-1663).
func TestCommandsGetTheirOwnEnvironment(t *testing.T) {
	t.Setenv("CODEYE_TEST_LEAK", "leaked")
	b := newBench(t, func(c *Config) {
		c.Registries = Registries{NpmRegistry: "https://npm.corp.example/", PipIndexURL: "https://pip.corp.example/simple", GoProxy: "https://go.corp.example", MavenRepositoryURL: "https://maven.corp.example/a?b&c"}
	})
	s := b.open(Stage{Packages: true})
	if o := s.Offers(); !o.Packages || !o.Public {
		t.Errorf("offers %+v", o)
	}
	env := sh(t, s, "env")
	for _, want := range []string{"HTTPS_PROXY=http://127.0.0.1:61808\n", "npm_config_registry=https://npm.corp.example/\n", "PIP_INDEX_URL=https://pip.corp.example/simple\n", "UV_DEFAULT_INDEX=https://pip.corp.example/simple\n", "GOPROXY=https://go.corp.example\n", "HOME=/home/user\n"} {
		if !strings.Contains(env, want) {
			t.Errorf("no %q", want)
		}
	}
	if strings.Contains(env, "leaked") || strings.Contains(env, "npm_config_offline") {
		t.Errorf("environment:\n%s", env)
	}
	if got := sh(t, s, "cat ~/.m2/settings.xml ~/.gradle/gradle.properties"); !strings.Contains(got, "https://maven.corp.example/a?b&amp;c") || !strings.Contains(got, "<port>61808</port>") || !strings.Contains(got, "systemProp.https.proxyPort=61808") {
		t.Errorf("%s", got)
	}
	s.Close()
	s = b.open(Stage{})
	if env := sh(t, s, "env; cat ~/.m2/settings.xml"); strings.Contains(env, "61808") || !strings.Contains(env, "npm_config_offline=true\n") || !strings.Contains(env, "GOPROXY=off\n") || !strings.Contains(env, "<offline>true") {
		t.Errorf("without packages:\n%s", env)
	}
}

// Programs tell computers apart by /etc/machine-id. An analysis has one of its
// own, the same in all its stages (TC-1858).
func TestTheMachineIDIsTheAnalysisOwn(t *testing.T) {
	t.Parallel()
	b := newBench(t, nil)
	read := func(b bench, stage string) string {
		s := b.open(Stage{ID: stage})
		defer s.Close()
		return sh(t, s, "cat /etc/machine-id")
	}
	id := read(b, "build")
	if !regexp.MustCompile("^[0-9a-f]{32}\n$").MatchString(id) {
		t.Errorf("%q", id)
	}
	if got := read(b, "test"); got != id {
		t.Errorf("the next stage has %q, not %q", got, id)
	}
	if got := read(newBench(t, nil), "build"); got == id {
		t.Errorf("another analysis has the same: %q", got)
	}
	if node, _ := os.ReadFile("/etc/machine-id"); string(node) == id {
		t.Error("it is the node's")
	}
}

// The stages share one count, the working copy and the home; the processes
// and /tmp are each stage's own (TC-1676).
func TestStagesShareTheCopyTheHomeAndTheCount(t *testing.T) {
	t.Parallel()
	b := newBench(t, nil)
	one := b.open(Stage{ID: "build"})
	sh(t, one, "echo a > ~/a; echo b > b; echo c > /tmp/c")
	if r := one.Close(); r.Status != executor.StatusExited || r.ExitCode == nil || *r.ExitCode != 0 || r.Cleanup != executor.CleanupConfirmed {
		t.Errorf("close: %+v", r)
	}
	if _, err := one.Run(t.Context(), "true", ""); RefusalCode(err) != RefuseEnded {
		t.Errorf("a command after the close: %v", err)
	}
	two := b.open(Stage{ID: "test"})
	if got := sh(t, two, "cat ~/a b; ls /tmp"); got != "a\nb\n" {
		t.Errorf("the second stage sees %q", got)
	}
	if _, err := two.Output(t.Context(), "C1", 0); RefusalCode(err) != RefuseNoCommand || !strings.Contains(err.Error(), "build") {
		t.Errorf("a command of the stage before: %v", err)
	}
	if got := sh(t, two, "cat /run/codeye/commands/C1.log; echo done"); got != "done\n" {
		t.Errorf("%q", got)
	}
	two.Close()
	var got []string
	for _, c := range b.Commands() {
		got = append(got, c.ID+" "+c.Stage+" "+string(c.State))
	}
	if want := "C1 build exited, C2 test exited, C3 test exited"; strings.Join(got, ", ") != want {
		t.Errorf("records %v, want %s", got, want)
	}
	if left, _ := os.ReadDir(filepath.Join(b.cfg.Dir, "spaces")); len(left) != 0 {
		t.Errorf("%d space directories are left", len(left))
	}
}

// Every command leaves what it was, how it ended and its whole output
// (TC-1663).
func TestCommandRecords(t *testing.T) {
	t.Parallel()
	found := "found-" + strings.Repeat("9", 10)
	b := newBench(t, func(c *Config) { c.Secrets = []string{found} })
	b.fileLimit = 1 << 20
	s := b.open(Stage{ID: "test"})
	run(t, s, "echo out; echo err >&2; exit 3")
	r, err := s.Run(t.Context(), "kill -SEGV $$", "a crash")
	if err != nil || r.Command.Signal != "SIGSEGV" || r.Command.ExitCode != nil || r.Command.State != StateExited {
		t.Errorf("a crash: %+v %v", r.Command, err)
	}
	r, err = s.Run(t.Context(), "echo "+found, "use "+found)
	if err != nil || r.Output != "[REDACTED]\n" || r.Command.Command != "echo [REDACTED]" || r.Command.Purpose != "use [REDACTED]" {
		t.Errorf("a found value: %q %+v %v", r.Output, r.Command, err)
	}
	r, err = s.Run(t.Context(), "head -c 3000000 /dev/zero | tr '\\0' 'x'; echo; echo end", "")
	if err != nil || r.Command.OutputDropped == 0 || !strings.HasSuffix(r.Output, "end\n") || !strings.Contains(r.Output, "cut here") || len(r.Output) > maxOutputView+200 {
		t.Errorf("a long output: %d characters, %+v %v", len(r.Output), r.Command, err)
	}
	s.Close()
	all := b.Commands()
	c := all[0]
	if c.ID != "C1" || c.Kind != KindShell || c.Command != "echo out; echo err >&2; exit 3" || c.Purpose != "test" || c.ExitCode == nil || *c.ExitCode != 3 ||
		c.EndedAt == nil || c.EndedAt.Before(c.StartedAt) || c.OutputBytes != 8 || len(c.OutputSHA256) != 64 || !c.Finished() {
		t.Errorf("%+v", c)
	}
	if got, err := os.ReadFile(filepath.Join(b.OutputDir(), c.Output)); err != nil || string(got) != "out\nerr\n" {
		t.Errorf("the kept output %q %v", got, err)
	}
	for _, bad := range []string{"", "  \n", "echo \x00", strings.Repeat("x", maxCommandBytes+1)} {
		s2 := b.open(Stage{})
		if _, err := s2.Run(t.Context(), bad, ""); RefusalCode(err) != RefuseCommand {
			t.Errorf("%.10q: %v", bad, err)
		}
		s2.Close()
	}
	if len(b.Commands()) != len(all) {
		t.Error("a refused command took a number")
	}
}

// A command that is not done in time goes on under its number, is read on
// and stopped by it, with what it started in the background (TC-1663).
func TestACommandGoesOnUnderItsNumber(t *testing.T) {
	t.Parallel()
	s := newBench(t, nil).open(Stage{})
	ctx, cancel := context.WithTimeout(t.Context(), 700*time.Millisecond)
	defer cancel()
	r, err := s.Run(ctx, "echo first; sleep 1; echo second; (setsid sleep 300 >/dev/null 2>&1 &); sleep 300", "")
	if err != nil || r.Command.State != StateRunning || r.Output != "first\n" {
		t.Fatalf("%+v %q %v", r.Command, r.Output, err)
	}
	begin := time.Now()
	for r.Output != "second\n" && time.Since(begin) < 10*time.Second {
		if r, err = s.Output(t.Context(), "c1", 200*time.Millisecond); err != nil || r.Command.State != StateRunning {
			t.Fatalf("%+v %q %v", r.Command, r.Output, err)
		}
	}
	if got := sh(t, s, "pgrep -c sleep"); got != "2\n" {
		t.Errorf("%s sleeps", got)
	}
	r, err = s.Stop(t.Context(), "C1")
	if err != nil || r.Command.State != StateStopped || r.Command.Signal != "SIGTERM" {
		t.Errorf("stopped: %+v %v", r.Command, err)
	}
	if code, out := run(t, s, "pgrep -c sleep"); code == 0 {
		t.Errorf("%s sleeps after the stop", out)
	}
	if _, err := s.Stop(t.Context(), "C77"); RefusalCode(err) != RefuseNoCommand {
		t.Errorf("%v", err)
	}
	// A program that ignores the request is ended all the same.
	ctx, cancel = context.WithTimeout(t.Context(), 300*time.Millisecond)
	defer cancel()
	r, _ = s.Run(ctx, "trap '' TERM; while :; do sleep 1; done", "")
	if r, err = s.Stop(t.Context(), r.Command.ID); err != nil || r.Command.Signal != "SIGKILL" {
		t.Errorf("a stubborn one: %+v %v", r.Command, err)
	}
	// What a finished command left behind is told and can be stopped.
	r, err = s.Run(t.Context(), "sleep 300 & echo started", "")
	if err != nil || r.Command.State != StateExited || r.Left != 1 || r.Output != "started\n" {
		t.Errorf("%+v left %d %q %v", r.Command, r.Left, r.Output, err)
	}
	if r, err = s.Stop(t.Context(), r.Command.ID); err != nil || r.Command.State != StateExited || r.Left != 0 {
		t.Errorf("%+v left %d %v", r.Command, r.Left, err)
	}
}

// However a stage ends, everything it started is gone and the executor has
// confirmed it (TC-1662).
func TestTheEndOfASpaceEndsEverythingInIt(t *testing.T) {
	const stubborn = "trap '' TERM HUP; (setsid sh -c 'trap \"\" TERM; while :; do sleep 1; done' &) ; while :; do sleep 1; done"
	for name, c := range map[string]struct {
		end     func(t *testing.T, s *Space, cancel func(), launcher int)
		timeout time.Duration
		status  executor.Status
	}{
		"closed":    {end: func(_ *testing.T, s *Space, _ func(), _ int) { s.Close() }, status: executor.StatusExited},
		"cancelled": {end: func(_ *testing.T, _ *Space, cancel func(), _ int) { cancel() }, status: executor.StatusCancelled},
		"timed out": {end: func(_ *testing.T, s *Space, _ func(), _ int) { <-s.ended }, timeout: 5 * time.Second, status: executor.StatusTimedOut},
		"launcher killed": {end: func(t *testing.T, _ *Space, _ func(), launcher int) {
			if err := syscall.Kill(launcher, syscall.SIGKILL); err != nil {
				t.Error(err)
			}
		}, status: executor.StatusExited},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			b := newBench(t, nil)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			started := make(chan int, 1)
			s, err := b.Open(ctx, startedRunner{started}, Stage{ID: "app", Timeout: c.timeout})
			if err != nil {
				t.Fatal(err)
			}
			mark := "SPACE_TEST=" + strings.ReplaceAll(name, " ", "-") + strconv.Itoa(os.Getpid())
			short, stop := context.WithTimeout(t.Context(), time.Second)
			defer stop()
			if _, err := s.Run(short, "export "+mark+"; "+stubborn, ""); err != nil {
				t.Fatal(err)
			}
			run := len(marked(mark))
			for end := time.Now().Add(3 * time.Second); run < 2 && time.Now().Before(end); run = len(marked(mark)) {
				time.Sleep(50 * time.Millisecond)
			}
			if run < 2 {
				t.Fatalf("%d processes run", run)
			}
			c.end(t, s, cancel, <-started)
			res := s.Close()
			if left := marked(mark); len(left) != 0 {
				t.Errorf("%d processes are left", len(left))
			}
			if res.Status != c.status || res.Cleanup != executor.CleanupConfirmed || res.RecoveryRequired() {
				t.Errorf("status %s, cleanup %s (%s)", res.Status, res.Cleanup, res.CleanupNote)
			}
			if got := b.Commands()[0]; got.State != StateSpaceEnded || got.EndedAt == nil || got.Finished() {
				t.Errorf("%+v", got)
			}
			if _, err := s.Run(t.Context(), "true", ""); RefusalCode(err) != RefuseEnded {
				t.Errorf("after the end: %v", err)
			}
		})
	}
}

// startedRunner tells the process id of the run it starts.
type startedRunner struct{ pid chan int }

func (r startedRunner) Run(ctx context.Context, spec executor.Spec) executor.Result {
	spec.OnStarted = func(_ context.Context, p executor.ProcessIdentity) error { r.pid <- p.PID; return nil }
	return (&executor.Executor{}).Run(ctx, spec)
}

// A kernel before 5.12 makes the mounts read-only one by one.
func TestTheOlderWayToMakeMountsReadOnly(t *testing.T) {
	needSpace(t)
	got := mountsBelow("1 0 8:1 / / rw,relatime - ext4 x rw\n2 1 8:1 /a /with\\040blank rw,nosuid,noatime - ext4 x rw\n3 2 8:1 / /with\\040blank/in ro,nodev,noexec - ext4 x rw\n4 1 8:1 / /with\\040blankets rw - ext4 x rw\n", "/with blank")
	if len(got) != 2 || got[0].path != "/with blank" || got[0].flags != syscall.MS_NOSUID|syscall.MS_NOATIME || got[1].flags != syscall.MS_RDONLY|syscall.MS_NODEV|syscall.MS_NOEXEC {
		t.Errorf("%+v", got)
	}
	oldMounts = true
	t.Cleanup(func() { oldMounts = false })
	s := newBench(t, nil).open(Stage{})
	if code, out := run(t, s, "touch /usr/x"); code == 0 {
		t.Errorf("/usr is writable: %s", out)
	}
	sh(t, s, "touch /work/x ~/x /tmp/x")
	if out := sh(t, s, "awk '$5 ~ /^\\/usr/ && $6 !~ /ro,nosuid,nodev/' /proc/self/mountinfo"); out != "" {
		t.Errorf("mounts without the flags:\n%s", out)
	}
}

// An app is ready when its address answers, and an app that ends before
// that says how it ended (TC-1679).
func TestStartAppWaitsForTheAppsAnswer(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("no python3")
	}
	s := newBench(t, nil).open(Stage{})
	const app = "sleep 0.5; exec python3 -m http.server --bind 127.0.0.1 8000"
	r, err := s.StartApp(t.Context(), app, "http://localhost:8000/")
	if err != nil || !r.Command.Ready || r.Command.State != StateRunning || r.Command.ReadyURL != "http://localhost:8000/" || r.Command.Kind != KindApp || !strings.Contains(r.Note, "HTTP 200") {
		t.Fatalf("%+v %q %v", r.Command, r.Note, err)
	}
	if _, err := s.StartApp(t.Context(), app, "http://127.0.0.1:8000/"); RefusalCode(err) != RefuseAddress || !strings.Contains(err.Error(), "already answers") {
		t.Errorf("a second app at the same address: %v", err)
	}
	for _, u := range []string{"https://example.com/", "http://10.0.0.1:80/", "file:///etc/passwd", "127.0.0.1:8000", ""} {
		if _, err := s.StartApp(t.Context(), app, u); RefusalCode(err) != RefuseAddress {
			t.Errorf("%s: %v", u, err)
		}
	}
	load, err := s.Load(t.Context(), LoadRequest{URL: "http://127.0.0.1:8000/", Concurrency: 2, Requests: 20})
	if err != nil || !strings.Contains(load.Output, `"requests":20,"failures":0,"by_status":{"200":20}`) || load.Command.Kind != KindLoad {
		t.Errorf("%q %+v %v", load.Output, load.Command, err)
	}
	if r, err = s.Stop(t.Context(), r.Command.ID); err != nil || r.Command.State != StateStopped {
		t.Errorf("%+v %v", r.Command, err)
	}
	r, err = s.StartApp(t.Context(), "echo no config; exit 4", "http://127.0.0.1:8001/")
	if err != nil || r.Command.Ready || *r.Command.ExitCode != 4 || r.Output != "no config\n" || !strings.Contains(r.Note, "ended before it answered") {
		t.Errorf("%+v %q %q %v", r.Command, r.Output, r.Note, err)
	}
}

// The pack's PostgreSQL answers inside, and nothing of it is left after the
// stage (TC-1679).
func TestStartDatabaseGivesAnEmptyPostgres(t *testing.T) {
	t.Parallel()
	dir := os.Getenv("CODEYE_TEST_POSTGRES_DIR")
	if dir == "" {
		t.Skip("CODEYE_TEST_POSTGRES_DIR names no PostgreSQL")
	}
	b := newBench(t, func(c *Config) { c.PostgresDir = dir })
	s := b.open(Stage{})
	if !s.Offers().Database {
		t.Fatal("not offered")
	}
	r, err := s.StartDatabase(t.Context())
	if err != nil || !r.Command.Ready || r.Command.ReadyURL != "postgresql://postgres@127.0.0.1:5432/app" {
		t.Fatalf("%+v %q %q %v", r.Command, r.Note, r.Output, err)
	}
	if got := sh(t, s, "psql -At "+r.Command.ReadyURL+" -c 'create table t(a int); insert into t values (7); select a from t' | tail -1"); got != "7\n" {
		t.Errorf("%q", got)
	}
	two, err := s.StartDatabase(t.Context())
	if err != nil || two.Command.ReadyURL != "postgresql://postgres@127.0.0.1:5433/app" {
		t.Errorf("%+v %v", two.Command, err)
	}
	if r, err = s.Stop(t.Context(), r.Command.ID); err != nil || r.Command.State != StateStopped {
		t.Errorf("%+v %v", r.Command, err)
	}
	s.Close()
	if s := newBench(t, nil).open(Stage{}); s.Offers().Database {
		t.Error("offered without a PostgreSQL")
	} else if _, err := s.StartDatabase(t.Context()); RefusalCode(err) != RefuseNoDatabase {
		t.Errorf("%v", err)
	}
}

// What a stage's PostgreSQL holds is there for the stage's next
// conversation, also when the space was closed with the database running. A
// second one beside it is empty, and so is the next stage's (TC-1819).
func TestDatabaseGoesOnWithinAStage(t *testing.T) {
	t.Parallel()
	dir := os.Getenv("CODEYE_TEST_POSTGRES_DIR")
	if dir == "" {
		t.Skip("CODEYE_TEST_POSTGRES_DIR names no PostgreSQL")
	}
	b := newBench(t, func(c *Config) { c.PostgresDir = dir })
	keeps := Stage{KeepDatabase: true}
	start := func(s *Space, note string) string {
		t.Helper()
		r, err := s.StartDatabase(t.Context())
		if err != nil || !r.Command.Ready || !strings.Contains(r.Note, note) {
			t.Fatalf("%+v %q %q %v", r.Command, r.Note, r.Output, err)
		}
		return r.Command.ID
	}
	const at = "psql -At postgresql://postgres@127.0.0.1:%d/app -c '%s'"
	tables := fmt.Sprintf(at, 5432, "select count(*) from pg_tables where schemaname=$$public$$")

	s := b.open(keeps)
	id := start(s, "it is empty, and the next conversation")
	if got := sh(t, s, fmt.Sprintf(at, 5432, "create table members(name text); insert into members values ($$first$$)")); !strings.Contains(got, "INSERT 0 1") {
		t.Fatalf("%q", got)
	}
	start(s, "it is empty")
	if got := sh(t, s, fmt.Sprintf(at, 5433, "select count(*) from pg_tables where schemaname=$$public$$")); got != "0\n" {
		t.Errorf("the one beside it: %q", got)
	}
	// Stopped and started again in one conversation, it goes on as well.
	if _, err := s.Stop(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	start(s, "the data it held before")
	if got := sh(t, s, fmt.Sprintf(at, 5432, "insert into members values ($$second$$)")); !strings.Contains(got, "INSERT 0 1") {
		t.Fatalf("%q", got)
	}
	s.Close()

	s = b.open(keeps)
	start(s, "the data it held before")
	if got := sh(t, s, fmt.Sprintf(at, 5432, "select name from members order by 1")); got != "first\nsecond\n" {
		t.Errorf("%q", got)
	}
	s.Close()

	s = b.open(Stage{})
	start(s, "it is empty")
	if got := sh(t, s, tables); got != "0\n" {
		t.Errorf("the next stage: %q", got)
	}
	s.Close()
	s = b.open(keeps)
	start(s, "it is empty")
	if got := sh(t, s, tables); got != "0\n" {
		t.Errorf("a stage after that: %q", got)
	}
	s.Close()

	// Data no server can start on is given up, and the next start is empty.
	if err := os.Truncate(filepath.Join(b.databaseDir(), "files", "global", "pg_control"), 0); err != nil {
		t.Fatal(err)
	}
	s = b.open(keeps)
	if r, err := s.StartDatabase(t.Context()); err != nil || r.Command.Ready || !strings.Contains(r.Note, "start it again for an empty one") {
		t.Errorf("%+v %q %v", r.Command, r.Note, err)
	}
	start(s, "it is empty")
}

// Packages come through the gateway while the stage has it, and only from
// the listed registries; every address asked for is recorded (TC-1661).
func TestPackagesComeThroughTheGateway(t *testing.T) {
	t.Parallel()
	up := newTLSRegistry(t)
	b := newBench(t, func(c *Config) {
		c.Registries, c.CABundle = Registries{Offline: true, NpmRegistry: up.url}, up.ca
	})
	if _, err := exec.LookPath("curl"); err != nil {
		t.Skip("no curl")
	}
	s := b.open(Stage{ID: "build", Packages: true})
	if o := s.Offers(); !o.Packages || o.Public {
		t.Fatalf("offers %+v", o)
	}
	if got := sh(t, s, "curl --noproxy '' -sS "+up.url+"/pkg"); got != "package /pkg" {
		t.Errorf("%q", got)
	}
	if code, out := run(t, s, "curl -sS https://pypi.org/simple/"); code == 0 || !strings.Contains(out, "403") {
		t.Errorf("pypi offline: %d %s", code, out)
	}
	sh(t, s, "mkdir -p ~/.cache/browser && printf '#!/bin/sh\necho \"%s\"\n' \"$(curl --noproxy '' -sS "+up.url+"/chrome)\" > ~/.cache/browser/run && chmod +x ~/.cache/browser/run")
	const upload = 300_000
	sh(t, s, fmt.Sprintf("head -c %d /dev/zero | curl --noproxy '' -sS --data-binary @- %s/upload", upload, up.url))
	// This one is still open when the stage ends.
	sh(t, s, fmt.Sprintf("curl --noproxy '' -sSN %s/hold > held 2>/dev/null & until [ $(stat -c %%s held) -ge %d ]; do sleep 0.1; done", up.url, heldBytes))
	s.Close()
	s = b.open(Stage{ID: "test"})
	// What was downloaded runs without the way out (TC-1856).
	if got := sh(t, s, "~/.cache/browser/run"); got != "package /chrome\n" {
		t.Errorf("%q", got)
	}
	if o := s.Offers(); o.Packages || o.Public {
		t.Errorf("the next stage offers %+v", o)
	}
	if code, _ := run(t, s, "curl --noproxy '' -sS -m 5 "+up.url+"/pkg"); code == 0 {
		t.Error("the registry answers without the gateway")
	}
	if code, _ := run(t, s, "curl -sS -m 5 -x http://127.0.0.1:61808 "+up.url+"/pkg"); code == 0 {
		t.Error("the gateway's port answers in the next stage")
	}
	got := map[string]Connection{}
	for _, c := range b.Connections() {
		got[c.Host] = c
	}
	registry, refused := got["127.0.0.1"], got["pypi.org"]
	if len(got) != 2 || !registry.Allowed || registry.Count != 4 || refused.Allowed || refused.Count != 1 {
		t.Errorf("connections %+v", b.Connections())
	}
	// The record has how much crossed, with the little TLS adds (TC-1859).
	const added = 64 << 10
	if registry.SentBytes < upload || registry.SentBytes > upload+added || registry.ReceivedBytes < heldBytes || registry.ReceivedBytes > heldBytes+added || refused.SentBytes != 0 || refused.ReceivedBytes != 0 {
		t.Errorf("connections %+v", b.Connections())
	}
	// Offline without a registry of the operator's own there is no gateway.
	none := newBench(t, func(c *Config) { c.Registries.Offline = true }).open(Stage{Packages: true})
	if none.Offers().Packages {
		t.Error("an offline node without a registry has a gateway")
	}
}

// A new file is made in the copy only, and no file of the project is
// replaced (TC-1680).
func TestWriteFileMakesNewFilesOnly(t *testing.T) {
	b := newBench(t, func(c *Config) { c.Original = func(p string) bool { return p == "src/app.py" || p == "README.md" } })
	outside := filepath.Join(filepath.Dir(b.work), "outside")
	for p, body := range map[string]string{b.work + "/src/app.py": "x = 1\n", b.work + "/README.md": "# a\n", outside + "/f": "outside\n"} {
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	s := b.open(Stage{})
	write := func(p, body string) string { return RefusalCode(s.WriteFile(t.Context(), p, body)) }
	for p, want := range map[string]string{
		"tests/new/test_a.py": "", "/work/tests/run.sh": "", "src/app.py": RefuseOriginal, "./src/../src/app.py": RefuseOriginal, "README.md": RefuseOriginal,
		"../x": RefusePath, "/etc/x": RefusePath, "a/../../x": RefusePath, "": RefusePath, "src": RefusePath, "src/": RefusePath, "src/app.py/x": RefusePath, ".git/hooks/pre-commit": RefusePath, "a\\b": RefusePath,
	} {
		if got := write(p, "#!/bin/sh\necho ran\n"); got != want {
			t.Errorf("%s: %q, want %q", p, got, want)
		}
	}
	if got := sh(t, s, "tests/run.sh"); got != "ran\n" {
		t.Errorf("%q", got)
	}
	if got := write("tests/run.sh", "#!/bin/sh\necho again\n"); got != "" || sh(t, s, "tests/run.sh") != "again\n" {
		t.Errorf("a replaced file: %q", got)
	}
	if got := write("big", strings.Repeat("x", MaxWriteBytes+1)); got != RefuseContent {
		t.Errorf("%q", got)
	}
	// A link a command left does not lead a write anywhere else.
	sh(t, s, "ln -s src/app.py l1; ln -s "+outside+" l2; ln -s src l3")
	if got := write("l1", "new\n"); got != "" || sh(t, s, "cat l1 src/app.py") != "new\nx = 1\n" {
		t.Errorf("through a link to a file: %q", got)
	}
	for _, p := range []string{"l2/f", "l3/app.py", "l3/new.py"} {
		if got := write(p, "bad\n"); got != RefusePath {
			t.Errorf("%s: %q", p, got)
		}
	}
	if got, _ := os.ReadFile(outside + "/f"); string(got) != "outside\n" {
		t.Errorf("the file outside holds %q", got)
	}
}

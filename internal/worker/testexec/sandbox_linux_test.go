package testexec

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
)

// TC-1489: inside the sandbox a test sees the platform account's uid and gid
// and the file permissions that go with them, while it keeps the isolation
// of the namespace root mode: its own network namespace with only the
// loopback up, which it cannot change, and its own PID namespace whose
// process 1 is the launcher, not the test. USER names the account. As the
// namespace root the same test reads a file its mode denies, which is why
// permission tests failed there.
func TestSandboxRunsTestsAsThePlatformAccount(t *testing.T) {
	h := New(nil, Config{})
	box, ok := h.sandbox()
	if !ok {
		t.Skip("namespace tools unavailable")
	}
	dirs := h.toolPath()
	for _, tool := range []string{"id", "cat", "grep", "readlink"} {
		if findTool(dirs, tool) == "" {
			t.Skipf("%s unavailable", tool)
		}
	}
	work := t.TempDir()
	locked := filepath.Join(work, "locked")
	if err := os.WriteFile(locked, []byte("x"), 0o000); err != nil {
		t.Fatal(err)
	}
	host, err := os.Readlink("/proc/self/ns/net")
	if err != nil {
		t.Skip("no network namespace link")
	}
	hostPID, err := os.Readlink("/proc/self/ns/pid")
	if err != nil {
		t.Skip("no PID namespace link")
	}
	name := platformUserName()
	if name == "" {
		t.Skip("the platform account has no name")
	}
	user := platformAccount()
	// Each check exits with its own code so a failure names the property.
	script := `[ "$(id -u)" = "$1" ] || exit 11
[ "$(id -g)" = "$2" ] || exit 12
[ "$$" != 1 ] && grep -aq codeye-test /proc/1/cmdline || exit 13
[ "$(readlink /proc/self/ns/net)" != "$3" ] || exit 14
[ "$(readlink /proc/self/ns/pid)" != "$5" ] || exit 19
[ "$USER" = "$6" ] || exit 20
[ "$(ip -o link show | grep -c .)" = 1 ] || exit 15
ip -o link show dev lo | grep -q '[<,]UP[,>]' || exit 16
ip link set dev lo down 2>/dev/null && exit 17
cat "$4" >/dev/null 2>&1 && exit 18
exit 0`
	if os.Getuid() == 0 {
		// The platform account is root: the namespace root is that account.
		script = `[ "$(id -u)" = "$1" ] || exit 11
exit 0`
	}
	env := nativeEnv(joinPath(nil, append(dirs, "/usr/sbin", "/sbin")))
	withAccount(env)
	spec := executor.Spec{Executable: findTool(dirs, "sh"), WorkspaceRoot: work, Dir: work, TempParent: work,
		Env: env, Timeout: 30 * time.Second,
		Args: []string{"-c", script, "check", strconv.Itoa(user.uid), strconv.Itoa(user.gid), host, locked, hostPID, name}}
	runner := &executor.Executor{}
	if res := runner.Run(context.Background(), box.loopbackProbe(spec)); res.ExitCode == nil || *res.ExitCode != 0 {
		t.Skipf("namespace unavailable: %s", res.Stderr.Data)
	}
	if res := runner.Run(context.Background(), box.accountProbe(spec, user)); res.ExitCode == nil || *res.ExitCode != 0 {
		t.Skipf("nested user namespace unavailable: %s", res.Stderr.Data)
	}
	// bash and zsh exec the last command of -c in place of the shell, which
	// would make the test process 1 again. Every launcher shell on the node
	// is checked, as the node's sh may be any of them.
	shells := map[string]string{}
	for _, name := range []string{"sh", "dash", "bash", "zsh"} {
		if p := findTool(dirs, name); p != "" {
			resolved, err := filepath.EvalSymlinks(p)
			if err != nil {
				resolved = p
			}
			if _, seen := shells[resolved]; !seen {
				shells[resolved] = name
			}
		}
	}
	for shell, name := range shells {
		t.Run(name, func(t *testing.T) {
			b := box
			b.shell = shell
			res := runner.Run(context.Background(), b.command(spec, filepath.Join(t.TempDir(), "started"), user))
			if res.Status != executor.StatusExited || res.ExitCode == nil || *res.ExitCode != 0 || res.Cleanup != executor.CleanupConfirmed {
				t.Fatalf("account sandbox check failed (exit %s): %s%s", exitText(res), res.Stdout.Data, res.Stderr.Data)
			}
			// The test's exit code passes through the launcher; a test a
			// signal ends leaves 128 plus the signal number.
			for _, mode := range []*account{user, nil} {
				for _, tc := range []struct {
					script string
					want   int
				}{{"exit 7", 7}, {"kill -KILL $$", 137}, {"kill -SEGV $$", 139}} {
					exit := spec
					exit.Args = []string{"-c", tc.script}
					res := runner.Run(context.Background(), b.command(exit, filepath.Join(t.TempDir(), "started"), mode))
					if res.Status != executor.StatusExited || res.ExitCode == nil || *res.ExitCode != tc.want || res.Cleanup != executor.CleanupConfirmed {
						t.Fatalf("mapped=%v %q: status %s exit %s, want %d", mode != nil, tc.script, res.Status, exitText(res), tc.want)
					}
				}
			}
			if os.Getuid() == 0 {
				return
			}
			// The namespace root reads the locked file, and the test is not
			// process 1 there either.
			root := spec
			root.Args = []string{"-c", `[ "$(id -u)" = 0 ] && [ "$$" != 1 ] && cat "$1" >/dev/null`, "check", locked}
			res = runner.Run(context.Background(), b.command(root, filepath.Join(t.TempDir(), "started"), nil))
			if res.ExitCode == nil || *res.ExitCode != 0 {
				t.Fatalf("namespace root contrast failed (exit %s): %s", exitText(res), res.Stderr.Data)
			}
		})
	}
}

func exitText(res executor.Result) string {
	if res.ExitCode == nil {
		return "none"
	}
	return strconv.Itoa(*res.ExitCode)
}

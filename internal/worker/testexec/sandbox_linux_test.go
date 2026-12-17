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
	res := runner.Run(context.Background(), box.command(spec, filepath.Join(work, "started"), user))
	if res.Status != executor.StatusExited || res.ExitCode == nil || *res.ExitCode != 0 || res.Cleanup != executor.CleanupConfirmed {
		t.Fatalf("account sandbox check failed (exit %v): %s%s", res.ExitCode, res.Stdout.Data, res.Stderr.Data)
	}
	if os.Getuid() == 0 {
		return
	}
	// The namespace root reads the locked file.
	spec.Args = []string{"-c", `[ "$(id -u)" = 0 ] && cat "$1" >/dev/null`, "check", locked}
	res = runner.Run(context.Background(), box.command(spec, filepath.Join(work, "started-root"), nil))
	if res.ExitCode == nil || *res.ExitCode != 0 {
		t.Fatalf("namespace root contrast failed: %s", res.Stderr.Data)
	}
}

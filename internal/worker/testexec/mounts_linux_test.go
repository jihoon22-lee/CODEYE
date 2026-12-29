package testexec

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
)

func TestWindowsDriveSelection(t *testing.T) {
	const info = `81 45 0:2 / /usr/lib/wsl/drivers ro - 9p drivers ro
82 45 0:3 / /business rw - 9p share rw
83 45 0:4 / /mnt/d rw - 9p D:\134 rw
84 45 0:4 / /mnt/d rw - 9p D:\134 rw
85 45 0:5 / /mnt/c rw - drvfs C: rw
86 45 0:6 / /mnt/c/Users rw - drvfs C:\134Users rw
87 45 0:7 / /mnt/c2\040data rw shared:2 - 9p e:\134 rw
88 45 0:8 / /mnt/network rw - nfs server:/exports rw
89 45 0:9 / /mnt/work rw - ext4 /dev/sdb rw
`
	got := windowsDrives(info)
	if !slices.Equal(got, []string{"/mnt/c", "/mnt/c2 data", "/mnt/d"}) {
		t.Fatal(got)
	}
}

func TestPrivateDrivesHideOnlyTheIntendedDirectory(t *testing.T) {
	box, ok := New(nil, Config{}).sandbox()
	if !ok || box.mount == "" {
		t.Skip("mount and namespace tools are required")
	}
	work := t.TempDir()
	drive := filepath.Join(work, "drive with spaces")
	if err := os.Mkdir(drive, 0700); err != nil {
		t.Fatal(err)
	}
	sentinel := filepath.Join(drive, "outside")
	if err := os.WriteFile(sentinel, []byte("intact"), 0600); err != nil {
		t.Fatal(err)
	}
	box.drives = append(box.drives, drive)
	marker := filepath.Join(work, "ready")
	spec := executor.Spec{WorkspaceRoot: work, Dir: work, TempParent: work, Executable: box.shell, Args: []string{"-c", `test ! -e "$1/outside" && ! touch "$1/queued" 2>/dev/null`, "probe", drive}, Env: nativeEnv("/usr/bin:/bin"), Timeout: 10 * time.Second}
	if !box.supports(spec) {
		t.Fatal("blocked the parent of a drive")
	}
	link := filepath.Join(work, "to-drive")
	if err := os.Symlink(drive, link); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{drive, link} {
		other := spec
		other.Dir = dir
		if box.supports(other) {
			t.Errorf("kept a working directory on a hidden drive via %s", dir)
		}
	}
	run := &executor.Executor{}
	if res := run.Run(t.Context(), box.accountProbe(spec, platformAccount())); res.ExitCode == nil || *res.ExitCode != 0 {
		t.Skip("user namespaces unavailable")
	}
	if res := run.Run(t.Context(), box.loopbackProbe(spec)); res.ExitCode == nil || *res.ExitCode != 0 {
		t.Fatalf("isolation probe: %s %s", res.Reason, res.Stderr.Data)
	}
	for _, account := range []*account{nil, platformAccount()} {
		res := run.Run(t.Context(), box.command(spec, marker, account))
		if !testLaunched(marker) || res.ExitCode == nil || *res.ExitCode != 0 || res.Cleanup != executor.CleanupConfirmed {
			t.Fatalf("isolated command: %s %s", res.Reason, res.Stderr.Data)
		}
		if err := os.Remove(marker); err != nil {
			t.Fatal(err)
		}
		if content, err := os.ReadFile(sentinel); err != nil || string(content) != "intact" {
			t.Fatalf("changed outside: %q, %v", content, err)
		}
		if _, err := os.Stat(filepath.Join(drive, "queued")); !os.IsNotExist(err) {
			t.Fatal("wrote outside the test")
		}
	}
	box.drives = append(box.drives, filepath.Join(work, "missing"))
	res := run.Run(t.Context(), box.command(spec, marker, nil))
	if res.ExitCode == nil || *res.ExitCode != 124 || testLaunched(marker) || box.setupReason(&res) != driveUnavailable {
		t.Errorf("launched after failure: %s", res.Stderr.Data)
	}
}

func TestTempAliasKeepsRequiredInputPaths(t *testing.T) {
	box := sandbox{mount: "/bin/mount"}
	deep := executor.Spec{TempPrefix: shortTempPrefix, TempParent: "/" + strings.Repeat("경", 30)}
	short := deep
	short.TempParent = "/tmp/t/ab12"
	if box.tempAlias(short, "") != "" {
		t.Fatal("replaced a short name")
	}
	for _, f := range []func(*executor.Spec){
		func(s *executor.Spec) { s.TempParent = "/var/tmp" + s.TempParent },
		func(s *executor.Spec) { s.Dir = "/var/tmp/build" },
		func(s *executor.Spec) { s.Args = []string{"--cache=/var/tmp/cache"} },
		func(s *executor.Spec) { s.Env = map[string]string{"PATH": "/bin:/var/tmp/python"} },
	} {
		spec := deep
		f(&spec)
		if box.tempAlias(spec, "") != "" {
			t.Fatal("hid a required input")
		}
	}
	if box.tempAlias(deep, "/var/tmp/marker") != "" {
		t.Fatal("hid the launch marker")
	}
	if (sandbox{}).tempAlias(deep, "") != "" {
		t.Fatal("requires a mount tool")
	}
}

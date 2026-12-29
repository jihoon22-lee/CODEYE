package testexec

import (
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/jihoon22-lee/CODEYE/internal/worker/executor"
)

// The loopback namespace does not isolate desktop applications that use a
// directory on a Windows volume as their inbox. Hide only Windows drives,
// leaving Linux network filesystems and the WSL driver tree alone.
func windowsDrives(info string) []string {
	var targets []string
	paths := strings.NewReplacer(`\040`, " ", `\011`, "\t", `\012`, "\n", `\134`, `\`)
	for line := range strings.Lines(info) {
		left, right, ok := strings.Cut(line, " - ")
		if !ok {
			continue
		}
		fs := strings.Fields(right)
		if len(fs) < 2 || (fs[0] != "9p" && fs[0] != "drvfs") {
			continue
		}
		drive := fs[1]
		if len(drive) < 2 || drive[1] != ':' || !('A' <= drive[0] && drive[0] <= 'Z' || 'a' <= drive[0] && drive[0] <= 'z') {
			continue
		}
		fields := strings.Fields(left)
		if len(fields) < 5 {
			continue
		}
		target := paths.Replace(fields[4])
		if filepath.IsAbs(target) && filepath.Clean(target) == target && target != "/" {
			targets = append(targets, target)
		}
	}
	slices.Sort(targets)
	// Cover a volume only once, including mounts below another drive.
	var out []string
	for _, target := range targets {
		if !slices.ContainsFunc(out, func(parent string) bool {
			return target == parent || strings.HasPrefix(target, parent+"/")
		}) {
			out = append(out, target)
		}
	}
	return out
}

// The executor enters the working directory before unshare. Do not keep
// a working directory on a volume the child must not access.
func (s sandbox) supports(spec executor.Spec) bool {
	if len(s.drives) == 0 {
		return true
	}
	if s.mount == "" {
		return false
	}
	for _, input := range []string{spec.WorkspaceRoot, spec.Dir, spec.Executable, spec.TempParent, s.shell, s.unshare, s.mount, s.ip} {
		if resolved, err := filepath.EvalSymlinks(input); err == nil {
			input = resolved
		}
		for _, drive := range s.drives {
			if input == drive || strings.HasPrefix(input, drive+"/") {
				return false
			}
		}
	}
	return true
}

// Leave room below the worker temp root for a temporary directory and a
// socket name. A bind inside the private mount namespace keeps the same
// per-command storage and cleanup owner. Never cover an input to the command.
func (s sandbox) tempAlias(spec executor.Spec, marker string) string {
	const alias = "/var/tmp"
	const reserve = 40
	if s.mount == "" || spec.TempPrefix != shortTempPrefix || len(spec.TempParent)+len("/r1234567890/tmp")+reserve <= 107 {
		return ""
	}
	uses := func(v string) bool { return strings.Contains(v, alias) }
	if uses(spec.Dir) || uses(spec.WorkspaceRoot) || uses(spec.TempParent) || uses(spec.Executable) || uses(marker) ||
		uses(s.unshare) || uses(s.mount) || slices.ContainsFunc(s.drives, uses) || slices.ContainsFunc(spec.Args, uses) {
		return ""
	}
	for _, value := range spec.Env {
		if uses(value) {
			return ""
		}
	}
	if resolved, err := filepath.EvalSymlinks(alias); err != nil || resolved != alias {
		return ""
	}
	if info, err := os.Stat(alias); err != nil || !info.IsDir() {
		return ""
	}
	return alias
}

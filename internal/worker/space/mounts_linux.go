package space

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"
)

// stepError is a step of making the space that the node refused.
type stepError struct {
	reason string
	step   string
	err    error
}

func (e *stepError) Error() string { return e.step + ": " + e.err.Error() }

func failed(reason, step string, err error) error {
	if err == nil {
		return nil
	}
	return &stepError{reason, step, err}
}

// buildRoot makes the space's file system on s.Root and changes into it. It
// runs as the first process of new user, mount and PID namespaces.
func buildRoot(s setup) error {
	if err := unix.Mount("", "/", "", unix.MS_REC|unix.MS_PRIVATE, ""); err != nil {
		return failed(ReasonMountDenied, "make the mounts private", err)
	}
	if err := unix.Mount("tmpfs", s.Root, "tmpfs", unix.MS_NOSUID|unix.MS_NODEV, "mode=755,size=64m"); err != nil {
		return failed(ReasonMountDenied, "mount the new root", err)
	}
	at := func(p string) string { return filepath.Join(s.Root, p) }
	for _, d := range append([]string{"/dev", "/proc", "/run", "/etc", "/var", "/mnt"}, s.Dirs...) {
		if err := os.MkdirAll(at(d), 0o755); err != nil {
			return failed(ReasonInitFailed, "make "+d, err)
		}
	}
	for _, b := range s.Binds {
		if err := bindAt(b, at(b.Target), s.OldMounts); err != nil {
			return failed(ReasonMountDenied, "show "+b.Target, err)
		}
	}
	for _, l := range s.Links {
		if err := os.MkdirAll(filepath.Dir(at(l.Path)), 0o755); err != nil {
			return failed(ReasonInitFailed, "make "+l.Path, err)
		}
		if err := os.Symlink(l.To, at(l.Path)); err != nil {
			return failed(ReasonInitFailed, "make "+l.Path, err)
		}
	}
	for _, f := range s.Files {
		if err := writeFile(at(f.Path), f.Content); err != nil {
			return failed(ReasonInitFailed, "write "+f.Path, err)
		}
	}
	if err := makeDev(at); err != nil {
		return err
	}
	if err := unix.Mount("proc", at("/proc"), "proc", unix.MS_NOSUID|unix.MS_NODEV|unix.MS_NOEXEC, ""); err != nil {
		return failed(ReasonProcDenied, "mount /proc", err)
	}
	if err := cover(s, at); err != nil {
		return err
	}
	if err := unix.Chdir(s.Root); err != nil {
		return failed(ReasonInitFailed, "enter the new root", err)
	}
	// The old root ends up mounted over the new one at the same place and
	// is detached at once: nothing of the node stays reachable but what was
	// bound above.
	if err := unix.PivotRoot(".", "."); err != nil {
		return failed(ReasonMountDenied, "change the root", err)
	}
	if err := unix.Unmount(".", unix.MNT_DETACH); err != nil {
		return failed(ReasonMountDenied, "detach the old root", err)
	}
	if err := unix.Chdir("/"); err != nil {
		return failed(ReasonInitFailed, "enter the new root", err)
	}
	if err := unix.Mount("", "/", "", unix.MS_REMOUNT|unix.MS_BIND|unix.MS_RDONLY|unix.MS_NOSUID|unix.MS_NODEV, ""); err != nil {
		return failed(ReasonMountDenied, "make the root read-only", err)
	}
	return nil
}

func writeFile(p, content string) error {
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	return os.WriteFile(p, []byte(content), 0o644)
}

// bindAt shows b.Source at target with everything mounted below it.
func bindAt(b bind, target string, old bool) error {
	st, err := os.Stat(b.Source)
	if err != nil {
		return err
	}
	if st.IsDir() {
		err = os.MkdirAll(target, 0o755)
	} else if err = os.MkdirAll(filepath.Dir(target), 0o755); err == nil {
		if _, serr := os.Lstat(target); serr != nil {
			err = os.WriteFile(target, nil, 0o644)
		}
	}
	if err != nil {
		return err
	}
	if err := unix.Mount(b.Source, target, "", unix.MS_BIND|unix.MS_REC, ""); err != nil {
		return err
	}
	attr := unix.MountAttr{Attr_set: unix.MOUNT_ATTR_NOSUID}
	if b.Device {
		attr.Attr_set |= unix.MOUNT_ATTR_NOEXEC
	} else {
		attr.Attr_set |= unix.MOUNT_ATTR_NODEV
	}
	if !b.Writable && !b.Device {
		attr.Attr_set |= unix.MOUNT_ATTR_RDONLY
	}
	if !old {
		err = unix.MountSetattr(unix.AT_FDCWD, target, unix.AT_RECURSIVE, &attr)
		if err == nil || !errors.Is(err, unix.ENOSYS) {
			return err
		}
	}
	return remountEach(target, attr.Attr_set)
}

// remountEach sets the attributes mount by mount: what mount_setattr does
// in one call since kernel 5.12. A remount must repeat the flags a mount
// already has, or the kernel refuses it as an attempt to drop them.
func remountEach(target string, set uint64) error {
	raw, err := os.ReadFile("/proc/self/mountinfo")
	if err != nil {
		return err
	}
	for _, m := range mountsBelow(string(raw), target) {
		flags := m.flags
		for bit, flag := range map[uint64]uintptr{unix.MOUNT_ATTR_RDONLY: unix.MS_RDONLY, unix.MOUNT_ATTR_NOSUID: unix.MS_NOSUID,
			unix.MOUNT_ATTR_NODEV: unix.MS_NODEV, unix.MOUNT_ATTR_NOEXEC: unix.MS_NOEXEC} {
			if set&bit != 0 {
				flags |= flag
			}
		}
		if err := unix.Mount("", m.path, "", unix.MS_REMOUNT|unix.MS_BIND|flags, ""); err != nil {
			return fmt.Errorf("%s: %w", m.path, err)
		}
	}
	return nil
}

type mountPoint struct {
	path  string
	flags uintptr
}

var mountFlags = map[string]uintptr{"ro": unix.MS_RDONLY, "nosuid": unix.MS_NOSUID, "nodev": unix.MS_NODEV, "noexec": unix.MS_NOEXEC,
	"noatime": unix.MS_NOATIME, "nodiratime": unix.MS_NODIRATIME, "relatime": unix.MS_RELATIME}

// mountsBelow reads /proc/self/mountinfo for the mounts at or below target.
// Of several at one place only the last is reachable, so it is the one kept.
func mountsBelow(mountinfo, target string) []mountPoint {
	var out []mountPoint
	index := map[string]int{}
	for line := range strings.Lines(mountinfo) {
		f := strings.Fields(line)
		if len(f) < 6 {
			continue
		}
		p := unescapeMount(f[4])
		if !below(p, target) {
			continue
		}
		m := mountPoint{path: p}
		for _, o := range strings.Split(f[5], ",") {
			m.flags |= mountFlags[o]
		}
		if i, ok := index[p]; ok {
			out[i] = m
			continue
		}
		index[p] = len(out)
		out = append(out, m)
	}
	return out
}

// unescapeMount undoes mountinfo's octal escapes of blanks and backslashes.
func unescapeMount(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+4 <= len(s) {
			if n, err := strconv.ParseUint(s[i+1:i+4], 8, 8); err == nil {
				b.WriteByte(byte(n))
				i += 3
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// makeDev fills /dev with the harmless devices of the node and a terminal
// file system of its own.
func makeDev(at func(string) string) error {
	for _, d := range []string{"null", "zero", "full", "random", "urandom", "tty"} {
		if err := bindAt(bind{Source: "/dev/" + d, Device: true}, at("/dev/"+d), false); err != nil {
			if d == "tty" {
				continue
			}
			return failed(ReasonMountDenied, "show /dev/"+d, err)
		}
	}
	for name, to := range map[string]string{"fd": "/proc/self/fd", "stdin": "/proc/self/fd/0", "stdout": "/proc/self/fd/1", "stderr": "/proc/self/fd/2", "ptmx": "pts/ptmx"} {
		if err := os.Symlink(to, at("/dev/"+name)); err != nil {
			return failed(ReasonInitFailed, "make /dev/"+name, err)
		}
	}
	for _, d := range []string{"/dev/shm", "/dev/pts"} {
		if err := os.Mkdir(at(d), 0o755); err != nil {
			return failed(ReasonInitFailed, "make "+d, err)
		}
	}
	if err := unix.Mount("tmpfs", at("/dev/shm"), "tmpfs", unix.MS_NOSUID|unix.MS_NODEV, "mode=1777,size=1g"); err != nil {
		return failed(ReasonMountDenied, "mount /dev/shm", err)
	}
	// A program that wants a terminal of its own fails without this one and
	// every other runs, so a node that refuses it still gets its space.
	_ = unix.Mount("devpts", at("/dev/pts"), "devpts", unix.MS_NOSUID|unix.MS_NOEXEC, "newinstance,ptmxmode=0666,mode=0620")
	return nil
}

// cover hides the paths of s.Covers that a shown directory brought along.
func cover(s setup, at func(string) string) error {
	const empty = "/run/empty"
	if len(s.Covers) > 0 {
		if err := writeFile(at(empty), ""); err != nil {
			return failed(ReasonInitFailed, "make "+empty, err)
		}
	}
	for _, p := range s.Covers {
		st, err := os.Lstat(at(p))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err == nil {
			if st.IsDir() {
				err = unix.Mount("tmpfs", at(p), "tmpfs", unix.MS_NOSUID|unix.MS_NODEV|unix.MS_RDONLY, "mode=755,size=4k")
			} else {
				err = unix.Mount(at(empty), at(p), "", unix.MS_BIND, "")
			}
		}
		if err != nil {
			return failed(ReasonMountDenied, "cover "+p, err)
		}
	}
	return nil
}

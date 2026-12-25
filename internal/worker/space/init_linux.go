package space

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// InitCommand is the hidden subcommand of the codeye executable that makes a
// space and is its init.
const InitCommand = "space-init"

const (
	controlSocket = "control"
	// The descriptors the init keeps over its own exec.
	controlFD  = 100
	listenerFD = 101
	// commandMark is the environment variable that names the command a
	// process belongs to, however far it moved from its parent.
	commandMark = "CODEYE_COMMAND"
	// closeGrace is how long the processes of a closing space have between
	// the request to end and their end.
	closeGrace = 2 * time.Second
)

// InitMain runs the subcommand. It has three lives: the executor's process,
// which stays outside and waits; its child, the first process of the new
// namespaces, which builds the root; and that same process after an exec
// that gave up every privilege over the namespaces, which serves the worker.
func InitMain(args []string) int {
	switch {
	case len(args) == 1 && args[0] == "setup":
		return setupMain()
	case len(args) == 1 && args[0] == "serve":
		return serveMain()
	case len(args) == 2 && args[0] == "launch" && filepath.IsAbs(args[1]):
		return launchMain(args[1])
	}
	fmt.Fprintln(os.Stderr, "codeye "+InitCommand+" is started by the worker")
	return 2
}

// launchMain starts the space's first process and waits for it. Its end is
// the end of every process in the space: the kernel ends a PID namespace
// with its first process and reports that process ended only after the
// others are gone.
func launchMain(dir string) int {
	// The child asks for SIGKILL when this thread ends.
	runtime.LockOSThread()
	d, err := os.Open(dir)
	if err != nil {
		fmt.Fprintln(os.Stderr, "space:", err)
		return 1
	}
	conn, err := net.DialUnix("unixpacket", nil, socketAddress(d, controlSocket))
	if err != nil {
		fmt.Fprintln(os.Stderr, "space:", err)
		return 1
	}
	w := &wire{conn: conn}
	give := func(reason string, err error) int {
		_ = w.send(answer{Event: eventFailed, Reason: reason, Error: err.Error()})
		return 1
	}
	control, err := conn.File()
	if err != nil {
		return give(ReasonInitFailed, err)
	}
	self, err := os.Executable()
	if err != nil {
		return give(ReasonInitFailed, err)
	}
	signals := make(chan os.Signal, 4)
	signal.Notify(signals, syscall.SIGTERM, syscall.SIGINT, syscall.SIGHUP)
	cmd := exec.Command(self, InitCommand, "setup")
	cmd.Env, cmd.Dir, cmd.Stderr = []string{}, "/", os.Stderr
	cmd.ExtraFiles = []*os.File{control}
	cmd.SysProcAttr = &syscall.SysProcAttr{
		Cloneflags: syscall.CLONE_NEWUSER | syscall.CLONE_NEWNS | syscall.CLONE_NEWNET | syscall.CLONE_NEWPID | syscall.CLONE_NEWIPC | syscall.CLONE_NEWUTS,
		// The platform account keeps its own ids inside.
		UidMappings: []syscall.SysProcIDMap{{ContainerID: os.Getuid(), HostID: os.Getuid(), Size: 1}},
		GidMappings: []syscall.SysProcIDMap{{ContainerID: os.Getgid(), HostID: os.Getgid(), Size: 1}},
		AmbientCaps: []uintptr{unix.CAP_SYS_ADMIN, unix.CAP_NET_ADMIN, unix.CAP_SETPCAP},
		Pdeathsig:   syscall.SIGKILL,
	}
	if err := cmd.Start(); err != nil {
		return give(ReasonNamespaceDenied, err)
	}
	_ = control.Close()
	w.close()
	ended := make(chan error, 1)
	go func() { ended <- cmd.Wait() }()
	for {
		select {
		case <-signals:
			_ = cmd.Process.Kill()
		case <-ended:
			if code := cmd.ProcessState.ExitCode(); code >= 0 {
				return code
			}
			return 1
		}
	}
}

// setupMain builds the space's root and network and then runs this
// executable again without privileges.
func setupMain() int {
	runtime.LockOSThread()
	w, err := wireFrom(os.NewFile(3, "control"))
	if err != nil {
		fmt.Fprintln(os.Stderr, "space:", err)
		return 1
	}
	give := func(err error) int {
		reason := ReasonInitFailed
		var step *stepError
		if errors.As(err, &step) {
			reason = step.reason
		}
		_ = w.send(answer{Event: eventFailed, Reason: reason, Error: err.Error()})
		return 1
	}
	var s setup
	files, err := w.receive(&s)
	closeFiles(files)
	if err != nil {
		return give(err)
	}
	if err := buildRoot(s); err != nil {
		return give(err)
	}
	if err := raiseLoopback(); err != nil {
		return give(failed(ReasonNamespaceDenied, "raise the loopback", err))
	}
	_ = unix.Sethostname([]byte("codeye"))
	// An app may take port 80 of this network, as it does in a container.
	_ = os.WriteFile("/proc/sys/net/ipv4/ip_unprivileged_port_start", []byte("0"), 0o644)
	for _, f := range s.HomeFiles {
		if err := writeFile(filepath.Join(HomeDir, f.Path), f.Content); err != nil {
			return give(failed(ReasonInitFailed, "write "+f.Path, err))
		}
	}
	control, err := w.conn.File()
	if err != nil {
		return give(err)
	}
	if err := unix.Dup3(int(control.Fd()), controlFD, 0); err != nil {
		return give(err)
	}
	if s.GatewayPort > 0 {
		l, err := net.Listen("tcp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(s.GatewayPort)))
		if err != nil {
			return give(err)
		}
		f, err := l.(*net.TCPListener).File()
		if err != nil {
			return give(err)
		}
		if err := unix.Dup3(int(f.Fd()), listenerFD, 0); err != nil {
			return give(err)
		}
	}
	if err := dropPrivileges(); err != nil {
		return give(failed(ReasonInitFailed, "drop the privileges", err))
	}
	return give(syscall.Exec(s.Self, []string{"codeye", InitCommand, "serve"}, []string{"GATEWAY=" + strconv.Itoa(s.GatewayPort), "PATH=" + s.CommandPath}))
}

// raiseLoopback turns lo on: a new network namespace has it down.
func raiseLoopback() error {
	fd, err := unix.Socket(unix.AF_INET, unix.SOCK_DGRAM|unix.SOCK_CLOEXEC, 0)
	if err != nil {
		return err
	}
	defer unix.Close(fd)
	req, err := unix.NewIfreq("lo")
	if err != nil {
		return err
	}
	if err := unix.IoctlIfreq(fd, unix.SIOCGIFFLAGS, req); err != nil {
		return err
	}
	req.SetUint16(req.Uint16() | unix.IFF_UP)
	return unix.IoctlIfreq(fd, unix.SIOCSIFFLAGS, req)
}

// dropPrivileges leaves the calling thread, and so the program it runs next
// and every process of the space, without a capability over the namespaces
// and without a way to gain one.
func dropPrivileges() error {
	for c := uintptr(0); c < 64; c++ {
		if err := unix.Prctl(unix.PR_CAPBSET_DROP, c, 0, 0, 0); errors.Is(err, unix.EINVAL) {
			break
		} else if err != nil {
			return err
		}
	}
	if err := unix.Prctl(unix.PR_CAP_AMBIENT, unix.PR_CAP_AMBIENT_CLEAR_ALL, 0, 0, 0); err != nil {
		return err
	}
	if err := unix.Prctl(unix.PR_SET_NO_NEW_PRIVS, 1, 0, 0, 0); err != nil {
		return err
	}
	header := unix.CapUserHeader{Version: unix.LINUX_CAPABILITY_VERSION_3}
	var none [2]unix.CapUserData
	if err := unix.Capset(&header, &none[0]); err != nil {
		return err
	}
	return unix.Prctl(unix.PR_SET_PDEATHSIG, uintptr(unix.SIGKILL), 0, 0, 0)
}

// initd is the space's init.
type initd struct {
	w *wire

	mu    sync.Mutex
	first map[int]string // the first process of a command, while it runs
	lead  map[string]int // and its number, which is the command's session
}

// Run this only after entering the new root and dropping privileges.
// Ignore absent directories once per space, especially the optional bin
// directories in the attempt home. Never run a project executable here.
func checkPrograms() *ProgramCheck {
	var dirs []string
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		if !filepath.IsAbs(dir) {
			continue
		}
		if f, err := os.Stat(dir); err == nil && f.IsDir() {
			dirs = append(dirs, dir+"/")
		}
	}
	p := &ProgramCheck{Found: []string{}, Missing: []string{}}
next:
	for _, name := range checkedPrograms {
		for _, dir := range dirs {
			path := dir + name
			if unix.Access(path, unix.X_OK) == nil {
				if f, err := os.Stat(path); err == nil && f.Mode().IsRegular() {
					p.Found = append(p.Found, name)
					continue next
				}
			}
		}
		p.Missing = append(p.Missing, name)
	}
	return p
}

func serveMain() int {
	// Commands run under the same account: they may not look into the init.
	_ = unix.Prctl(unix.PR_SET_DUMPABLE, 0, 0, 0, 0)
	unix.CloseOnExec(controlFD)
	w, err := wireFrom(os.NewFile(controlFD, "control"))
	if err != nil {
		return 1
	}
	var ready []*os.File
	if os.Getenv("GATEWAY") != "0" {
		unix.CloseOnExec(listenerFD)
		ready = append(ready, os.NewFile(listenerFD, "gateway"))
	}
	syscall.Umask(0o022)
	_ = syscall.Setrlimit(syscall.RLIMIT_CORE, &syscall.Rlimit{})
	d := &initd{w: w, first: map[int]string{}, lead: map[string]int{}}
	// A first process that has no handler for a signal never gets it, and Go
	// would end on some of these; both are the worker's to decide.
	noise := make(chan os.Signal, 16)
	signal.Notify(noise, syscall.SIGTERM, syscall.SIGINT, syscall.SIGHUP, syscall.SIGQUIT, syscall.SIGUSR1, syscall.SIGUSR2, syscall.SIGPIPE, syscall.SIGALRM)
	go func() {
		for range noise {
		}
	}()
	go d.reap()
	if err := w.send(answer{Event: eventReady, Programs: checkPrograms()}, ready...); err != nil {
		return 1
	}
	closeFiles(ready)
	for {
		var r request
		files, err := w.receive(&r)
		if errors.Is(err, io.EOF) || (err != nil && !isDecodeError(err)) {
			return 0 // the worker is gone: so is the space
		}
		if err != nil {
			continue
		}
		switch r.Op {
		case opSpawn:
			d.spawn(r, files)
		case opSignal:
			_ = w.send(answer{N: r.N, Left: d.signal(r.ID, syscall.Signal(r.Signal))})
		case opDial:
			go d.dial(r)
		case opClose:
			d.endAll()
			return 0
		default:
			_ = w.send(answer{N: r.N, Error: "unknown request"})
		}
		closeFiles(files)
	}
}

func isDecodeError(err error) bool {
	var op *net.OpError
	return !errors.As(err, &op)
}

func (d *initd) spawn(r request, files []*os.File) {
	// The lock keeps the reaper from taking the child before it is known
	// here, and from telling its end before its start.
	d.mu.Lock()
	defer d.mu.Unlock()
	a := answer{N: r.N}
	if err := d.fork(r, files); err != nil {
		a.Error = err.Error()
	}
	_ = d.w.send(a)
}

func (d *initd) fork(r request, files []*os.File) error {
	if len(files) < 3 || len(r.Argv) == 0 {
		return errors.New("a command needs its three streams")
	}
	attr := &syscall.ProcAttr{Dir: r.Dir, Env: append(r.Env, commandMark+"="+r.ID), Sys: &syscall.SysProcAttr{Setsid: true}}
	for _, f := range files {
		attr.Files = append(attr.Files, f.Fd())
	}
	pid, err := syscall.ForkExec(r.Argv[0], r.Argv, attr)
	if err != nil {
		return fmt.Errorf("%s: %w", filepath.Base(r.Argv[0]), err)
	}
	d.first[pid], d.lead[r.ID] = r.ID, pid
	// When memory runs out the kernel ends a command, not the service.
	_ = os.WriteFile(fmt.Sprintf("/proc/%d/oom_score_adj", pid), []byte("500"), 0o644)
	return nil
}

// reap collects every ended process: the commands' own and those whose
// parent ended before them, which the kernel hands to the init.
func (d *initd) reap() {
	children := make(chan os.Signal, 1)
	signal.Notify(children, syscall.SIGCHLD)
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		var ended []answer
		d.mu.Lock()
		for {
			var status syscall.WaitStatus
			pid, err := syscall.Wait4(-1, &status, syscall.WNOHANG, nil)
			if errors.Is(err, syscall.EINTR) {
				continue
			}
			if err != nil || pid <= 0 {
				break
			}
			id, ok := d.first[pid]
			if !ok {
				continue
			}
			delete(d.first, pid)
			a := answer{Event: eventExited, ID: id}
			if status.Signaled() {
				a.Signal = unix.SignalName(status.Signal())
			} else {
				code := status.ExitStatus()
				a.Exit = &code
			}
			ended = append(ended, a)
		}
		d.mu.Unlock()
		for _, a := range ended {
			a.Left = len(d.members(a.ID))
			_ = d.w.send(a)
		}
		select {
		case <-children:
		case <-tick.C:
		}
	}
}

// signal sends sig to every process of command id and returns how many
// there were. Signal 0 only counts.
func (d *initd) signal(id string, sig syscall.Signal) int {
	members := d.members(id)
	if sig != 0 {
		for _, pid := range members {
			_ = syscall.Kill(pid, sig)
		}
	}
	return len(members)
}

// members are the live processes of command id: those of its session, those
// that carry its mark and the descendants of both.
func (d *initd) members(id string) []int {
	d.mu.Lock()
	lead := d.lead[id]
	d.mu.Unlock()
	if lead == 0 {
		return nil
	}
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil
	}
	mark := commandMark + "=" + id
	children := map[int][]int{}
	in := map[int]bool{}
	var queue []int
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil || pid == 1 {
			continue
		}
		parent, session, live := processStat(pid)
		if !live {
			continue
		}
		children[parent] = append(children[parent], pid)
		if session == lead || hasMark(pid, mark) {
			in[pid] = true
			queue = append(queue, pid)
		}
	}
	for len(queue) > 0 {
		pid := queue[0]
		queue = queue[1:]
		for _, c := range children[pid] {
			if !in[c] {
				in[c] = true
				queue = append(queue, c)
			}
		}
	}
	out := make([]int, 0, len(in))
	for pid := range in {
		out = append(out, pid)
	}
	return out
}

func processStat(pid int) (parent, session int, live bool) {
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return 0, 0, false
	}
	// The name in parentheses may hold blanks and parentheses itself.
	s := string(b)
	f := strings.Fields(s[strings.LastIndexByte(s, ')')+1:])
	if len(f) < 4 {
		return 0, 0, false
	}
	parent, _ = strconv.Atoi(f[1])
	session, _ = strconv.Atoi(f[3])
	return parent, session, f[0] != "Z" && f[0] != "X"
}

func hasMark(pid int, mark string) bool {
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/environ", pid))
	if err != nil {
		return false
	}
	for _, v := range strings.Split(string(b), "\x00") {
		if v == mark {
			return true
		}
	}
	return false
}

// dial connects to an address of the inner loopback and hands the
// connection to the worker.
func (d *initd) dial(r request) {
	addr, err := netip.ParseAddrPort(r.Address)
	if err != nil || !addr.Addr().IsLoopback() {
		_ = d.w.send(answer{N: r.N, Error: "not a loopback address"})
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	c, err := (&net.Dialer{}).DialContext(ctx, "tcp", addr.String())
	if err != nil {
		_ = d.w.send(answer{N: r.N, Error: err.Error()})
		return
	}
	defer c.Close()
	f, err := c.(*net.TCPConn).File()
	if err != nil {
		_ = d.w.send(answer{N: r.N, Error: err.Error()})
		return
	}
	defer f.Close()
	_ = d.w.send(answer{N: r.N}, f)
}

// endAll asks every process of the space to end and gives them closeGrace.
// What is left ends with the init.
func (d *initd) endAll() {
	_ = syscall.Kill(-1, syscall.SIGTERM)
	for end := time.Now().Add(closeGrace); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if errors.Is(syscall.Kill(-1, 0), syscall.ESRCH) {
			return
		}
	}
}

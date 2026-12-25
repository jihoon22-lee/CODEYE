package space

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"sync"
	"syscall"

	"golang.org/x/sys/unix"
)

// The control socket carries one JSON message per packet between the worker
// and the space's init, with open files beside it: a command's output, a
// connection of the inner network.

// setup is the first message: what the space is made of.
type setup struct {
	// Root is an empty directory of the node the new root is built on.
	Root  string `json:"root"`
	Binds []bind `json:"binds"`
	Dirs  []string
	Links []link `json:"links"`
	Files []file `json:"files"`
	// HomeFiles are written below HomeDir after the root has changed, so a
	// link a command left there cannot lead out of the space.
	HomeFiles []file `json:"home_files"`
	// Covers are paths of the space that show an empty directory or file.
	Covers []string `json:"covers"`
	Self   string   `json:"self"` // the codeye executable inside
	// CommandPath is the PATH of the commands in the new root.
	CommandPath string `json:"command_path"`
	// GatewayPort is the inner loopback port of the package gateway (0: none).
	GatewayPort int `json:"gateway_port"`
	// OldMounts makes the mounts read-only the way a kernel before 5.12
	// needs it.
	OldMounts bool `json:"old_mounts"`
}

// bind shows Source at Target. Device files keep working as devices.
type bind struct {
	Source   string `json:"source"`
	Target   string `json:"target"`
	Writable bool   `json:"writable,omitempty"`
	Device   bool   `json:"device,omitempty"`
}

type link struct {
	Path string `json:"path"`
	To   string `json:"to"`
}

type file struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}

// Operations of a request.
const (
	opSpawn  = "spawn"
	opSignal = "signal"
	opDial   = "dial"
	opClose  = "close"
)

// request is what the worker asks the init for. Files: spawn sends the
// command's standard input, output and error and any further descriptors.
type request struct {
	N    int64    `json:"n"`
	Op   string   `json:"op"`
	ID   string   `json:"id,omitempty"`
	Argv []string `json:"argv,omitempty"`
	Env  []string `json:"env,omitempty"`
	Dir  string   `json:"dir,omitempty"`
	// Signal goes to every process of command ID.
	Signal int `json:"signal,omitempty"`
	// Address is a host:port of the inner loopback.
	Address string `json:"address,omitempty"`
}

// Events the init sends on its own.
const (
	eventReady  = "ready"  // the space is up; the gateway's listener comes with it
	eventFailed = "failed" // it could not be made: Reason and Error
	eventExited = "exited" // the first process of command ID ended
)

// answer is what the init sends: the reply to request N, or an event.
type answer struct {
	N      int64  `json:"n,omitempty"`
	Event  string `json:"event,omitempty"`
	Error  string `json:"error,omitempty"`
	Reason string `json:"reason,omitempty"`
	ID     string `json:"id,omitempty"`
	Exit   *int   `json:"exit,omitempty"`
	Signal string `json:"signal,omitempty"`
	// Programs is present on the ready event only.
	Programs *ProgramCheck `json:"programs,omitempty"`
	// Left are the processes of the command that are still there.
	Left int `json:"left,omitempty"`
}

const (
	// maxPacket is the longest message. A command with its environment
	// stays below it (MaxCommandBytes).
	maxPacket = 192 << 10
	maxFiles  = 16
)

// wire is one end of the control socket.
type wire struct {
	conn *net.UnixConn
	mu   sync.Mutex // one write at a time
}

// wireFrom takes the connected socket f over.
func wireFrom(f *os.File) (*wire, error) {
	c, err := net.FileConn(f)
	_ = f.Close()
	if err != nil {
		return nil, err
	}
	u, ok := c.(*net.UnixConn)
	if !ok {
		_ = c.Close()
		return nil, errors.New("the control descriptor is no unix socket")
	}
	return &wire{conn: u}, nil
}

func (w *wire) send(v any, files ...*os.File) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if len(b) > maxPacket {
		return fmt.Errorf("a message of %d bytes is too long", len(b))
	}
	var rights []byte
	if len(files) > 0 {
		fds := make([]int, len(files))
		for i, f := range files {
			fds[i] = int(f.Fd())
		}
		rights = syscall.UnixRights(fds...)
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	_, _, err = w.conn.WriteMsgUnix(b, rights, nil)
	return err
}

// receive reads the next message into v. The files that came with it are the
// caller's to close.
func (w *wire) receive(v any) ([]*os.File, error) {
	b, oob := make([]byte, maxPacket+1), make([]byte, syscall.CmsgSpace(4*maxFiles))
	n, oobn, flags, _, err := w.conn.ReadMsgUnix(b, oob)
	if err != nil {
		return nil, err
	}
	var files []*os.File
	if oobn > 0 {
		messages, err := syscall.ParseSocketControlMessage(oob[:oobn])
		if err != nil {
			return nil, err
		}
		for _, m := range messages {
			fds, err := syscall.ParseUnixRights(&m)
			if err != nil {
				continue
			}
			for _, fd := range fds {
				files = append(files, os.NewFile(uintptr(fd), "received"))
			}
		}
	}
	if flags&(unix.MSG_TRUNC|unix.MSG_CTRUNC) != 0 {
		closeFiles(files)
		return nil, errors.New("a control message was cut")
	}
	if err := json.Unmarshal(b[:n], v); err != nil {
		closeFiles(files)
		return nil, err
	}
	return files, nil
}

func (w *wire) close() { _ = w.conn.Close() }

func closeFiles(files []*os.File) {
	for _, f := range files {
		_ = f.Close()
	}
}

// socketAddress names the socket name in the open directory dir through
// /proc, which keeps the address short however deep the directory lies.
func socketAddress(dir *os.File, name string) *net.UnixAddr {
	return &net.UnixAddr{Name: fmt.Sprintf("/proc/self/fd/%d/%s", dir.Fd(), name), Net: "unixpacket"}
}

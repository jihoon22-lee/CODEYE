package space

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
	"sync"
	"unicode/utf8"
)

// Limits of a command's output. The file keeps the beginning; what the model
// reads comes from two windows in memory, so the end of an output longer
// than the file's limit is still seen.
const (
	maxOutputFile = 32 << 20
	windowBytes   = 256 << 10
	// maxOutputView bounds the text one reply gives the model; a longer
	// output keeps its first third and its last two thirds.
	maxOutputView = 14000
)

// capture takes what one command writes.
type capture struct {
	redact *redactor
	limit  int64

	mu    sync.Mutex
	file  *os.File
	total int64
	head  []byte // the first windowBytes
	tail  []byte // the last windowBytes or more
	read  int64  // how far the model has read
	err   error
	eof   chan struct{}

	once    sync.Once
	digest  string
	dropped int64
}

func newCapture(path string, r *redactor, limit int64) (*capture, error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	return &capture{redact: r, limit: limit, file: f, eof: make(chan struct{})}, nil
}

// follow reads r until every writer closed it.
func (c *capture) follow(r io.Reader) {
	defer close(c.eof)
	buf := make([]byte, 64<<10)
	for {
		n, err := r.Read(buf)
		if n > 0 {
			c.add(buf[:n])
		}
		if err != nil {
			return
		}
	}
}

func (c *capture) add(b []byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if room := c.limit - c.total; room > 0 && c.err == nil && c.file != nil {
		_, c.err = c.file.Write(b[:min(int64(len(b)), room)])
	}
	c.total += int64(len(b))
	if room := windowBytes - len(c.head); room > 0 {
		c.head = append(c.head, b[:min(len(b), room)]...)
	}
	c.tail = append(c.tail, b...)
	if len(c.tail) > 2*windowBytes {
		c.tail = append(c.tail[:0], c.tail[len(c.tail)-windowBytes:]...)
	}
}

// size is what the command wrote and what the file's limit left out.
func (c *capture) size() (total, dropped int64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.total, max(0, c.total-c.limit)
}

// all is the text of the whole output for the model.
func (c *capture) all() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.read = c.total
	return c.view(0, c.total)
}

// next is the text written since the model last read; running holds back an
// unfinished last line. It is "" when there is nothing new.
func (c *capture) next(running bool) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	end := c.total
	if running {
		if nl := bytes.LastIndexByte(c.tail, '\n'); nl >= 0 {
			if at := c.total - int64(len(c.tail)-nl-1); at > c.read {
				end = at
			}
		}
	}
	if end <= c.read {
		return ""
	}
	start := c.read
	c.read = end
	return c.view(start, end)
}

// view is the masked text of bytes start..end, its middle cut. The caller
// holds mu.
func (c *capture) view(start, end int64) string {
	tailStart := c.total - int64(len(c.tail))
	if start >= tailStart {
		return cutText(clean(c.redact.bytes(bytes.Clone(c.tail[start-tailStart:end-tailStart]))), 0)
	}
	// The windows do not meet: the text between them is only in the file.
	first := wholeLines(c.head[min(start, int64(len(c.head))):], true)
	last := wholeLines(c.tail[:end-tailStart], false)
	missing := end - start - int64(len(first)) - int64(len(last))
	return joinCut(clean(c.redact.bytes(first)), clean(c.redact.bytes(last)), missing)
}

// wholeLines drops the line a window cuts, at its end or its start, so no
// half of a secret stays unmasked there. A window without a line break is
// one long line: it is kept as it is.
func wholeLines(b []byte, atEnd bool) []byte {
	if atEnd {
		if i := bytes.LastIndexByte(b, '\n'); i >= 0 {
			return bytes.Clone(b[:i+1])
		}
	} else if i := bytes.IndexByte(b, '\n'); i >= 0 {
		return bytes.Clone(b[i+1:])
	}
	return bytes.Clone(b)
}

var (
	escapes  = regexp.MustCompile("\x1b(?:\\[[0-9;?]*[ -/]*[@-~]|\\][^\x07\x1b]*(?:\x07|\x1b\\\\)|[@-Z\\\\-_])")
	controls = strings.NewReplacer("\r\n", "\n", "\x00", "")
)

// clean is b as text a model can read: UTF-8 without terminal control. A
// line a progress display rewrote in place keeps its last state.
func clean(b []byte) string {
	s := controls.Replace(string(escapes.ReplaceAll(b, nil)))
	if strings.Contains(s, "\r") {
		lines := strings.Split(s, "\n")
		for i, l := range lines {
			l = strings.TrimRight(l, "\r")
			lines[i] = l[strings.LastIndexByte(l, '\r')+1:]
		}
		s = strings.Join(lines, "\n")
	}
	return strings.ToValidUTF8(s, "\uFFFD")
}

// cutText keeps s when it fits maxOutputView, else its first third and its
// last two thirds. missing are bytes already absent from its middle.
func cutText(s string, missing int64) string {
	if len(s) <= maxOutputView {
		return s
	}
	return joinCut(s[:len(s)/2], s[len(s)/2:], missing)
}

// joinCut is head and tail around a note of what is missing between them.
func joinCut(head, tail string, missing int64) string {
	if keep := maxOutputView / 3; len(head) > keep {
		cut := keep
		for cut > 0 && !utf8.RuneStart(head[cut]) {
			cut--
		}
		missing += int64(len(head) - cut)
		head = head[:cut]
	}
	if keep := maxOutputView * 2 / 3; len(tail) > keep {
		cut := len(tail) - keep
		for cut < len(tail) && !utf8.RuneStart(tail[cut]) {
			cut++
		}
		missing += int64(cut)
		tail = tail[cut:]
	}
	return head + fmt.Sprintf("\n... [%d bytes cut here] ...\n", missing) + tail
}

// finish makes the kept file the masked output and returns its digest. It
// runs once, after the last writer closed the output or the space ended.
func (c *capture) finish() (digest string, err error) {
	c.once.Do(func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		defer func() {
			if cerr := c.file.Close(); c.err == nil {
				c.err = cerr
			}
			c.file = nil
		}()
		if c.err != nil {
			return
		}
		if _, c.err = c.file.Seek(0, io.SeekStart); c.err != nil {
			return
		}
		var raw []byte
		if raw, c.err = io.ReadAll(io.LimitReader(c.file, c.limit)); c.err != nil {
			return
		}
		b := c.redact.bytes(raw)
		if c.total > c.limit {
			// The cut may have gone through a value the mask then misses.
			b = append(wholeLines(b, true), fmt.Sprintf("... [the output went on for %d bytes that were not kept]\n", c.total-c.limit)...)
		}
		if _, c.err = c.file.WriteAt(b, 0); c.err != nil {
			return
		}
		if c.err = c.file.Truncate(int64(len(b))); c.err != nil {
			return
		}
		sum := sha256.Sum256(b)
		c.digest = hex.EncodeToString(sum[:])
	})
	return c.digest, c.err
}

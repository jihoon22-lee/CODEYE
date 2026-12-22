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
	"time"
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

// An unfinished last line is held back while the command goes on writing.
// It is shown once nothing came for idleLine, so a question that waits for an
// answer is seen, or once it is longer than longLine.
const (
	idleLine = time.Second
	longLine = 4 << 10
)

// capture takes what one command writes. The model reads it in pieces:
// every piece starts at a line's start and is masked line by line, so a
// value is never split between two reads.
type capture struct {
	redact *redactor
	limit  int64
	now    func() time.Time

	mu     sync.Mutex
	file   *os.File
	total  int64
	head   []byte    // the first windowBytes
	tail   []byte    // the last windowBytes or more
	lineAt int64     // where the last line starts
	wrote  time.Time // when the last bytes came
	err    error
	eof    chan struct{}

	read  int64  // the start of the first line not given whole
	given string // what of that line was given already
	inKey bool   // a private key is open at read

	once   sync.Once
	digest string
}

func newCapture(path string, r *redactor, limit int64) (*capture, error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	return &capture{redact: r, limit: limit, now: time.Now, file: f, eof: make(chan struct{})}, nil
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
	if nl := bytes.LastIndexByte(b, '\n'); nl >= 0 {
		c.lineAt = c.total + int64(nl) + 1
	}
	c.total += int64(len(b))
	c.wrote = c.now()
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

// start is the unmasked beginning of the output, for the space's own use.
func (c *capture) start() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return string(c.head)
}

// all is the text of the whole output for the model, from its start.
func (c *capture) all(running bool) string {
	c.mu.Lock()
	c.read, c.given, c.inKey = 0, "", false
	c.mu.Unlock()
	return c.next(running)
}

// next is the text written since the model last read, or "" when there is
// nothing new. running says that the last line may still grow.
func (c *capture) next(running bool) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	end := c.total
	if running {
		end = c.lineAt
	}
	out := ""
	if end > c.read {
		out = c.view(c.read, end)
		c.read, c.given = end, ""
	}
	if running && c.total > c.lineAt && (c.now().Sub(c.wrote) >= idleLine || c.total-c.lineAt > longLine) {
		out += c.unfinished()
	}
	return out
}

// unfinished is what the last line has beyond what was given of it. Its end
// is a cut like any other: the word there may be half a value. The caller
// holds mu.
func (c *capture) unfinished() string {
	tailStart := c.total - int64(len(c.tail))
	b := strip(c.tail[max(0, c.lineAt-tailStart):], true)
	if c.lineAt < tailStart {
		b = c.redact.cutStart(b)
	}
	// A question ends in one of these; the word before it is complete.
	if len(b) > 0 && bytes.ContainsRune([]byte("?:>])"), rune(b[len(b)-1])) {
		b = b[:len(b)-c.redact.begun(b)]
	} else {
		b = c.redact.dropRun(b)
	}
	masked, _ := c.redact.piece(lastState(b), c.inKey)
	line := strings.ToValidUTF8(string(masked), "\uFFFD")
	if strings.HasPrefix(c.given, line) {
		return ""
	}
	fresh := strings.TrimPrefix(line, c.given)
	c.given = line
	return cutText(fresh, 0)
}

// view is the masked text of bytes start..end, its middle cut; start is a
// line's start. The caller holds mu.
func (c *capture) view(start, end int64) string {
	tailStart := c.total - int64(len(c.tail))
	if start >= tailStart {
		return cutText(c.give(strip(c.tail[start-tailStart:end-tailStart], false)), 0)
	}
	// The windows do not meet: the text between them is only in the file.
	first, last := c.head[min(start, int64(len(c.head))):], c.tail[:end-tailStart]
	missing := end - start - int64(len(first)) - int64(len(last))
	a, b := strip(first, true), strip(last, false)
	missing += int64(len(a) + len(b))
	a, b = c.redact.cutEnd(a), c.redact.cutStart(b)
	missing -= int64(len(a) + len(b))
	before := c.give(a)
	c.inKey = false
	return joinCut(before, c.give(b), missing)
}

// give masks a stripped piece that follows what was read so far and leaves
// out what of its first line was given already.
func (c *capture) give(b []byte) string {
	masked, open := c.redact.piece(lastState(b), c.inKey)
	c.inKey = open
	s := strings.TrimPrefix(strings.ToValidUTF8(string(masked), "\uFFFD"), c.given)
	c.given = ""
	return s
}

var (
	// escapes are terminal control sequences: colours, cursor moves, titles.
	escapes = regexp.MustCompile("(?:\x1b\\[|\\x{9b})[0-9;?]*[ -/]*[@-~]|\x1b\\][^\x07\x1b]*(?:\x07|\x1b\\\\)|\x1b[ -/]+[0-~]|\x1b[@-Z\\\\-_]")
	// escapeStart is a sequence the end of a text cuts.
	escapeStart = regexp.MustCompile("(?:\x1b(?:[ -/]+|\\[[0-9;?]*[ -/]*|\\][^\x07\x1b]*)?|\\x{9b}[0-9;?]*[ -/]*)\\z")
	// escapeRest is what a cut may leave of a sequence at the start of a text.
	escapeRest = regexp.MustCompile(`^[\[0-9;?]*[@-~]?`)
	controls   = regexp.MustCompile("[\x07\x1b]|[\\x{80}-\\x{9f}]")
)

// strip is b without terminal control and other characters a reader does
// not see. It comes before the mask: a colour or a NUL inside a value would
// hide the value from it. cut says that b's end may lie in a sequence.
func strip(b []byte, cut bool) []byte {
	out := make([]byte, 0, len(b))
	for _, c := range b {
		if c >= ' ' && c != 0x7f || c == '\n' || c == '\t' || c == '\r' || c == 0x1b || c == 0x07 {
			out = append(out, c)
		}
	}
	if cut {
		out = escapeStart.ReplaceAll(out, nil)
	}
	out = controls.ReplaceAll(escapes.ReplaceAll(out, nil), nil)
	return bytes.ReplaceAll(out, []byte("\r\n"), []byte("\n"))
}

// lastState keeps of a line a progress display wrote over in place what it
// showed last.
func lastState(b []byte) []byte {
	if !bytes.Contains(b, []byte("\r")) {
		return b
	}
	lines := bytes.Split(b, []byte("\n"))
	for i, l := range lines {
		l = bytes.TrimRight(l, "\r")
		lines[i] = l[bytes.LastIndexByte(l, '\r')+1:]
	}
	return bytes.Join(lines, []byte("\n"))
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

// finish makes the kept file the stripped and masked output and returns its
// digest. It runs once, after the last writer closed the output or the space
// ended.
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
		over := c.total > c.limit
		b := strip(raw, over)
		if over {
			b = c.redact.cutEnd(b)
		}
		b, _ = c.redact.piece(b, false)
		if over {
			b = append(b, fmt.Sprintf("\n... [cut here: the output was %d bytes, the first %d are kept]\n", c.total, c.limit)...)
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

package space

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func testCapture(t *testing.T, limit int64, secrets ...string) (*capture, string) {
	t.Helper()
	p := filepath.Join(t.TempDir(), "C1.log")
	c, err := newCapture(p, newRedactor(secrets), limit)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = c.finish() }) // closes the file
	return c, p
}

func TestOutputViewKeepsHeadAndTail(t *testing.T) {
	c, _ := testCapture(t, 1<<20)
	var full strings.Builder
	for i := range 5000 {
		fmt.Fprintf(&full, "line %d\n", i)
	}
	c.add([]byte(full.String()))
	got := c.all(false)
	if len(got) > maxOutputView+100 || !strings.HasPrefix(got, "line 0\n") || !strings.HasSuffix(got, "line 4999\n") {
		t.Fatalf("%d characters, %q ... %q", len(got), got[:20], got[len(got)-20:])
	}
	at := strings.Index(got, "\n... [")
	if want := fmt.Sprintf("[%d bytes cut here]", full.Len()-maxOutputView/3-maxOutputView*2/3); !strings.Contains(got, want) {
		t.Errorf("no %s in %q", want, got[at:at+60])
	}
	short, _ := testCapture(t, 1<<20)
	short.add([]byte("\x1b[31mred\x1b[0m\r\n10%\r50%\r100%\n\x1b]0;title\x07end\xff\x00"))
	if got := short.all(false); got != "red\n100%\nend\uFFFD" {
		t.Errorf("cleaned %q", got)
	}
}

func TestOutputIsReadOnFromWhereTheLastReadEnded(t *testing.T) {
	c, _ := testCapture(t, 1<<20)
	c.add([]byte("one\ntwo\n"))
	if got := c.next(true); got != "one\ntwo\n" {
		t.Errorf("first read %q", got)
	}
	c.add([]byte("three\nfo"))
	if got := c.next(true); got != "three\n" {
		t.Errorf("second read %q", got)
	}
	c.add([]byte("ur"))
	if got := c.next(false); got != "four" {
		t.Errorf("last read %q", got)
	}
	if got := c.next(false); got != "" {
		t.Errorf("nothing new, got %q", got)
	}
	if got := c.all(false); got != "one\ntwo\nthree\nfour" {
		t.Errorf("all %q", got)
	}
}

func TestOutputMasksFoundValuesAndShapes(t *testing.T) {
	found := "s3cr3t-" + strings.Repeat("z", 9)
	shaped := "g" + "hp_" + strings.Repeat("Ab1", 8)
	c, p := testCapture(t, 1<<20, found, "short", found+"-longer")
	c.add([]byte("url=" + found + "-longer\nkey " + found + "\ntoken " + shaped + "\nshort words stay\n"))
	want := "url=[REDACTED]\nkey [REDACTED]\ntoken [REDACTED]\nshort words stay\n"
	if got := c.all(false); got != want {
		t.Errorf("view %q", got)
	}
	digest, err := c.finish()
	if err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(p)
	if string(b) != want {
		t.Errorf("kept file %q", b)
	}
	if sum := sha256.Sum256(b); digest != hex.EncodeToString(sum[:]) {
		t.Errorf("digest %s is not the kept file's", digest)
	}
}

// An output longer than the file's limit keeps the file's beginning, and
// the model still sees its end.
func TestOutputPastTheLimitIsDroppedAndNoted(t *testing.T) {
	t.Parallel()
	c, p := testCapture(t, 1000)
	r, w := io.Pipe()
	go c.follow(r)
	for i := range 100000 {
		fmt.Fprintf(w, "line %06d\n", i)
	}
	w.Close()
	<-c.eof
	total, dropped := c.size()
	if total != 1200000 || dropped != total-1000 {
		t.Errorf("total %d, dropped %d", total, dropped)
	}
	got := c.all(false)
	if !strings.HasPrefix(got, "line 000000\n") || !strings.HasSuffix(got, "line 099999\n") {
		t.Errorf("view %q ... %q", got[:30], got[len(got)-30:])
	}
	if _, err := c.finish(); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(p)
	if !strings.HasPrefix(string(b), "line 000000\n") || !strings.HasSuffix(string(b), "line 000082\n\n... [cut here: the output was 1200000 bytes, the first 1000 are kept]\n") {
		t.Errorf("kept %q", b)
	}
}

// What the windows cut never shows half of a value the mask knows.
func TestOutputCutDoesNotShowHalfAValue(t *testing.T) {
	t.Parallel()
	found := strings.Repeat("Q", 40)
	c, _ := testCapture(t, 1<<20, found)
	line := "x " + found + " y\n"
	c.add([]byte(strings.Repeat(line, 3*windowBytes/len(line))))
	for _, got := range []string{c.all(false), c.next(false)} {
		if strings.Contains(got, "QQQQ") {
			t.Fatal("a part of the value is in the view")
		}
	}
}

// clock is a capture's time a test moves by hand.
func clock(c *capture) func(time.Duration) {
	at := time.Unix(1000, 0)
	c.now = func() time.Time { return at }
	return func(d time.Duration) { at = at.Add(d) }
}

// kept is the output file as finish leaves it.
func kept(t *testing.T, c *capture, p string) string {
	t.Helper()
	if _, err := c.finish(); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// A colour, a title or a NUL inside a value does not hide it from the mask,
// in the model's text or in the kept file (TC-1675).
func TestOutputMasksAValueSplitByTerminalControl(t *testing.T) {
	found, shaped := "hunter2-"+strings.Repeat("k", 6), "g"+"hp_"+strings.Repeat("Ab1", 8)
	for _, split := range []string{"\x1b[31m", "\x1b[0;1m", "\x00", "\x1b]0;title\x07", "\x1b\x00[31m", "\u009b1m", "\x08", "\x1b(B\x1b[m"} {
		c, p := testCapture(t, 1<<20, found)
		c.add([]byte("a " + found[:5] + split + found[5:] + " b\nc " + shaped[:9] + split + shaped[9:] + " d\n"))
		const want = "a [REDACTED] b\nc [REDACTED] d\n"
		if got := c.all(false); got != want {
			t.Errorf("split by %q the model sees %q", split, got)
		}
		if got := kept(t, c, p); got != want {
			t.Errorf("split by %q the file keeps %q", split, got)
		}
	}
}

// A value whose two halves arrive before and after a read is masked whole
// (TC-1675).
func TestOutputMasksAValueSplitOverTwoReads(t *testing.T) {
	found, shaped := "hunter two-"+strings.Repeat("k", 6), "g"+"hp_"+strings.Repeat("Ab1", 8)
	for _, value := range []string{found, shaped} {
		for at := 1; at < len(value); at++ {
			for _, idle := range []time.Duration{0, 2 * idleLine} {
				c, _ := testCapture(t, 1<<20, found)
				wait := clock(c)
				c.add([]byte("start\nkey " + value[:at]))
				wait(idle)
				first := c.next(true)
				c.add([]byte(value[at:] + " end\nnext\n"))
				second := c.next(true)
				if got := first + second; got != "start\nkey [REDACTED] end\nnext\n" {
					t.Fatalf("cut at %d after %s: %q then %q", at, idle, first, second)
				}
			}
		}
	}
}

// A question without a line end is shown once the command waits, and what
// follows it on the line is given without repeating it.
func TestOutputShowsAnUnfinishedLineOnceTheCommandWaits(t *testing.T) {
	c, _ := testCapture(t, 1<<20)
	wait := clock(c)
	c.add([]byte("setup\nContinue? "))
	if got := c.next(true); got != "setup\n" {
		t.Errorf("while the command writes: %q", got)
	}
	wait(2 * idleLine)
	if got := c.next(true); got != "Continue? " {
		t.Errorf("once it waits: %q", got)
	}
	if got := c.next(true); got != "" {
		t.Errorf("again: %q", got)
	}
	c.add([]byte("yes\nDatabase name:"))
	wait(2 * idleLine)
	if got := c.next(true); got != "yes\nDatabase name:" {
		t.Errorf("the answer: %q", got)
	}
	// The word the line stops in may be the start of a value.
	c.add([]byte("\nloaded par"))
	wait(2 * idleLine)
	if got := c.next(true); got != "\nloaded " && got != "loaded " {
		t.Errorf("a word that may go on: %q", got)
	}
	c.add([]byte("tly"))
	if got := c.next(false); got != "partly" {
		t.Errorf("the rest at the end: %q", got)
	}
}

// The lines of a private key stay hidden in every read, also when its first
// line was read before.
func TestOutputMasksAPrivateKeyReadInParts(t *testing.T) {
	c, p := testCapture(t, 1<<20)
	var got strings.Builder
	for _, l := range []string{"before\n", "-----BEGIN RSA " + "PRIVATE KEY-----\n", "MIIEowIBAAKCAQEA\n", "c2Vjb25kbGluZQ==\n", "-----END RSA PRIVATE KEY-----\n", "after\n"} {
		c.add([]byte(l))
		got.WriteString(c.next(true))
	}
	for name, s := range map[string]string{"reads": got.String(), "file": kept(t, c, p)} {
		if strings.Contains(s, "MIIE") || strings.Contains(s, "c2Vj") || !strings.HasPrefix(s, "before\n[REDACTED]") || !strings.HasSuffix(s, "\nafter\n") {
			t.Errorf("%s: %q", name, s)
		}
	}
}

// A window or the file's limit that cuts a text without a line break leaves
// no half of a value at its edge (TC-1675).
func TestOutputCutWithoutALineBreakLeavesNoHalfValue(t *testing.T) {
	t.Parallel()
	found := "pass phrase " + strings.Repeat("Q", 28)
	shaped := "g" + "hp_" + strings.Repeat("Z", 36)
	leaks := func(s string) bool {
		return strings.Contains(s, "QQ") || strings.Contains(s, "ZZ") || strings.Contains(s, "pass")
	}
	unit := found + ", " + shaped + ", "
	for shift := range len(unit) + 1 {
		limit := int64(6000 + shift)
		c, p := testCapture(t, limit, found)
		c.add([]byte(strings.Repeat(unit, 100)))
		if got := kept(t, c, p); leaks(got) || !strings.Contains(got, "cut here") {
			t.Fatalf("shift %d: the file ends in %q", shift, got[max(0, len(got)-200):])
		}
	}
	for shift := 0; shift <= len(unit); shift += 17 {
		c, _ := testCapture(t, 1<<10, found)
		c.add([]byte(strings.Repeat(unit, 4*windowBytes/len(unit)) + strings.Repeat("-", shift)))
		if got := c.all(false); leaks(got) {
			t.Fatalf("shift %d: the model sees %q", shift, around(got, "QQ", "ZZ", "pass"))
		}
	}
	// The same at the edges of the two windows themselves.
	r := newRedactor([]string{found})
	text := []byte(strings.Repeat("x ", 4000) + found + ", " + shaped + `, authorization: bearer ` + shaped + strings.Repeat(" y", 4000))
	for i := 7990; i < 8130; i++ {
		before, _ := r.piece(r.cutEnd(text[:i]), false)
		after, _ := r.piece(r.cutStart(text[i:]), false)
		if leaks(string(before)) || leaks(string(after)) {
			t.Fatalf("cut at %d: %q | %q", i, before[max(0, len(before)-60):], after[:60])
		}
	}
}

// around is the text next to the first of the marks in s.
func around(s string, marks ...string) string {
	for _, m := range marks {
		if i := strings.Index(s, m); i >= 0 {
			return s[max(0, i-40):min(len(s), i+60)]
		}
	}
	return ""
}

// A cut inside a very long line drops what touches it there, and nothing of
// the lines after it.
func TestOutputKeepsTheLinesAfterACutLine(t *testing.T) {
	r := newRedactor(nil)
	b := []byte(strings.Repeat("x", maxEdgeLine+10) + "\nfirst line\nend\n")
	if got := string(r.cutStart(b)); got != "\nfirst line\nend\n" {
		t.Errorf("%.60q", got)
	}
}

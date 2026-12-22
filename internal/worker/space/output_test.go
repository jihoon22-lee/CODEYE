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
)

func testCapture(t *testing.T, limit int64, secrets ...string) (*capture, string) {
	t.Helper()
	p := filepath.Join(t.TempDir(), "C1.log")
	c, err := newCapture(p, newRedactor(secrets), limit)
	if err != nil {
		t.Fatal(err)
	}
	return c, p
}

func TestOutputViewKeepsHeadAndTail(t *testing.T) {
	c, _ := testCapture(t, 1<<20)
	var full strings.Builder
	for i := range 5000 {
		fmt.Fprintf(&full, "line %d\n", i)
	}
	c.add([]byte(full.String()))
	got := c.all()
	if len(got) > maxOutputView+100 || !strings.HasPrefix(got, "line 0\n") || !strings.HasSuffix(got, "line 4999\n") {
		t.Fatalf("%d characters, %q ... %q", len(got), got[:20], got[len(got)-20:])
	}
	at := strings.Index(got, "\n... [")
	if want := fmt.Sprintf("[%d bytes cut here]", full.Len()-maxOutputView/3-maxOutputView*2/3); !strings.Contains(got, want) {
		t.Errorf("no %s in %q", want, got[at:at+60])
	}
	short, _ := testCapture(t, 1<<20)
	short.add([]byte("\x1b[31mred\x1b[0m\r\n10%\r50%\r100%\n\x1b]0;title\x07end\xff\x00"))
	if got := short.all(); got != "red\n100%\nend\uFFFD" {
		t.Errorf("cleaned %q", got)
	}
}

func TestOutputIsReadOnFromWhereTheLastReadEnded(t *testing.T) {
	c, _ := testCapture(t, 1<<20)
	c.add([]byte("one\ntw"))
	if got := c.next(true); got != "one\n" {
		t.Errorf("first read %q", got)
	}
	if got := c.next(true); got != "tw" {
		t.Errorf("a prompt without a line end is still read: %q", got)
	}
	c.add([]byte("o\nthree\n"))
	if got := c.next(false); got != "o\nthree\n" {
		t.Errorf("second read %q", got)
	}
	if got := c.next(false); got != "" {
		t.Errorf("nothing new, got %q", got)
	}
	if got := c.all(); got != "one\ntwo\nthree\n" {
		t.Errorf("all %q", got)
	}
}

func TestOutputMasksFoundValuesAndShapes(t *testing.T) {
	found := "s3cr3t-" + strings.Repeat("z", 9)
	shaped := "g" + "hp_" + strings.Repeat("Ab1", 8)
	c, p := testCapture(t, 1<<20, found, "short", found+"-longer")
	c.add([]byte("url=" + found + "-longer\nkey " + found + "\ntoken " + shaped + "\nshort words stay\n"))
	want := "url=[REDACTED]\nkey [REDACTED]\ntoken [REDACTED]\nshort words stay\n"
	if got := c.all(); got != want {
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
	got := c.all()
	if !strings.HasPrefix(got, "line 000000\n") || !strings.HasSuffix(got, "line 099999\n") {
		t.Errorf("view %q ... %q", got[:30], got[len(got)-30:])
	}
	if _, err := c.finish(); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(p)
	if !strings.HasPrefix(string(b), "line 000000\n") || !strings.HasSuffix(string(b), fmt.Sprintf("line 000082\n... [the output went on for %d bytes that were not kept]\n", dropped)) {
		t.Errorf("kept %q", b)
	}
}

// What the windows cut never shows half of a value the mask knows.
func TestOutputCutDoesNotShowHalfAValue(t *testing.T) {
	found := strings.Repeat("Q", 40)
	c, _ := testCapture(t, 1<<20, found)
	line := "x " + found + " y\n"
	c.add([]byte(strings.Repeat(line, 3*windowBytes/len(line))))
	for _, got := range []string{c.all(), c.next(false)} {
		if strings.Contains(got, "QQQQ") {
			t.Fatal("a part of the value is in the view")
		}
	}
}

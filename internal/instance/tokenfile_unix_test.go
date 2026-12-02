//go:build !windows

package instance

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// TC-372: a pipe, a link and a directory are refused as a token file, and
// reading never blocks.
func TestTokenFileRefusesPipesAndLinks(t *testing.T) {
	dir := t.TempDir()
	fifo := filepath.Join(dir, "pipe")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Skip("no named pipes here")
	}
	real := filepath.Join(dir, "real")
	if err := os.WriteFile(real, []byte("ghp_filetoken0123456789"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	for name, path := range map[string]string{"pipe": fifo, "link": link, "directory": dir} {
		done := make(chan string, 1)
		go func() { _, reason, _ := ReadTokenFile(path); done <- reason }()
		select {
		case reason := <-done:
			if reason != ReasonTokenFileUnreadable {
				t.Errorf("%s: reason %q", name, reason)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("%s: reading blocked", name)
		}
	}
	if tok, reason, _ := ReadTokenFile(real); tok == "" || reason != "" {
		t.Errorf("the file itself: %q %q", tok, reason)
	}
}

//go:build !windows

package opencode

import (
	"os"
	"strings"
	"syscall"
	"testing"
	"time"
)

// A hold record is read only from a regular file of at most heldLimit
// bytes opened without following a link: a FIFO (which would block a plain
// read), a link to a valid record and an oversized file all read as no
// hold, at once.
func TestHoldRecordIsReadOnlyFromASmallRegularFile(t *testing.T) {
	valid := `{"reason":"model_auth_failed","status":401,"error":"provider.auth"}`
	write := func(t *testing.T, path, data string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	scratch := t.TempDir()
	write(t, heldPath(scratch, "opencode/fixture"), valid)
	if h, held := heldReason(scratch, "opencode/fixture", time.Now()); !held || h.Reason != ReasonAuthFailed {
		t.Fatalf("a valid record was not read: %+v %v", h, held)
	}
	for name, create := range map[string]func(t *testing.T, path string){
		"fifo": func(t *testing.T, path string) {
			if err := syscall.Mkfifo(path, 0o600); err != nil {
				t.Skipf("no FIFO here: %v", err)
			}
		},
		"symlink": func(t *testing.T, path string) {
			target := path + ".target"
			write(t, target, valid)
			if err := os.Symlink(target, path); err != nil {
				t.Fatal(err)
			}
		},
		"oversized": func(t *testing.T, path string) {
			write(t, path, valid[:len(valid)-1]+`,"pad":"`+strings.Repeat("x", heldLimit)+`"}`)
		},
		"directory": func(t *testing.T, path string) {
			if err := os.Mkdir(path, 0o700); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			scratch := t.TempDir()
			create(t, heldPath(scratch, "opencode/fixture"))
			done := make(chan bool, 1)
			go func() {
				_, held := heldReason(scratch, "opencode/fixture", time.Now())
				done <- held
			}()
			select {
			case held := <-done:
				if held {
					t.Fatal("read as a hold")
				}
			case <-time.After(5 * time.Second):
				t.Fatal("reading the record blocked")
			}
		})
	}
}

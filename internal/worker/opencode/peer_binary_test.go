package opencode

import (
	"net"
	"os"
	"runtime"
	"testing"
)

// The attribution the local-discovery check relies on tells this process's
// connection from one of another executable.
func TestPeerRunsBinary(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("reads /proc")
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	accepted := make(chan net.Conn, 1)
	go func() {
		c, _ := l.Accept()
		accepted <- c
	}()
	client, err := net.Dial("tcp", l.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	server := <-accepted
	defer server.Close()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if !peerRunsBinary(server, self) {
		t.Fatal("this process's own connection was not attributed to it")
	}
	if peerRunsBinary(server, "/bin/sh") {
		t.Fatal("a connection was attributed to another executable")
	}
}

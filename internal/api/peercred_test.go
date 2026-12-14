package api

import (
	"net"
	"os"
	"path/filepath"
	"testing"
)

// The server takes connections from its own user; peerUID reads that user
// from the socket.
func TestSamePeer(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "skpc") // short: socket paths are limited
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	ln, err := net.Listen("unix", filepath.Join(dir, "s.sock"))
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		if c, err := net.Dial("unix", filepath.Join(dir, "s.sock")); err == nil {
			defer c.Close()
			var b [1]byte
			c.Read(b[:])
		}
	}()
	nc, err := ln.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer nc.Close()
	if err := samePeer(nc); err != nil {
		t.Fatalf("own user refused: %v", err)
	}
	a, b := net.Pipe()
	defer a.Close()
	defer b.Close()
	if err := samePeer(a); err != nil {
		t.Fatalf("a pipe: %v", err)
	}
}

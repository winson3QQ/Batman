package main

// #255 batch 2: a request on a connection the helper already closed (a refused peer uid is closed at accept, before
// the request arrives) is "closed" (code 999, CONN-CLOSED), whether the write or the read sees it first — never a
// tool error. Before the fix the write's EPIPE went to die(): the test binary exits 2 (the negative control).

import (
	"net"
	"path/filepath"
	"testing"
	"time"
)

func TestCallOnAConnectionClosedAtAccept(t *testing.T) {
	p := filepath.Join(t.TempDir(), "h.sock")
	l, err := net.ListenUnix("unixpacket", &net.UnixAddr{Name: p, Net: "unixpacket"})
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	done := make(chan struct{})
	go func() { // the helper refusing a peer: accept, close at once
		if c, err := l.Accept(); err == nil {
			c.Close()
		}
		close(done)
	}()
	c, err := net.DialUnix("unixpacket", nil, &net.UnixAddr{Name: p, Net: "unixpacket"})
	if err != nil {
		t.Fatal(err)
	}
	<-done
	time.Sleep(50 * time.Millisecond) // the close has reached our end: the write sees it
	cl := &client{c: c, retried: true}  // retried: the one reconnect is spent (it would dial the real socket path)
	if code, _ := cl.call("info.state", cmap{}); code != 999 {
		t.Fatalf("a request on a connection closed at accept: code %d (want 999 = CONN-CLOSED)", code)
	}
}

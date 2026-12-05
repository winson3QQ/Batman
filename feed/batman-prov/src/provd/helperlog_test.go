package provd

import (
	"errors"
	"net"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A helper that is up without serving (no socket in its dir) leaves provd dialling for as long as the node is on:
// every line while the backoff grows, then one per capLogEvery, and the count starts again after a connection.
func TestHelperConnLogsTheBackoffOnceAtItsCap(t *testing.T) {
	var lines []string
	fail := true
	sockPath := filepath.Join(t.TempDir(), "h.sock")
	ln, err := net.ListenUnix("unixpacket", &net.UnixAddr{Name: sockPath, Net: "unixpacket"})
	if err != nil {
		t.Skip("no unixpacket sockets here: ", err)
	}
	defer ln.Close()
	h := &HelperConn{Path: sockPath, Name: "ctl", MaxBackoff: 10 * time.Second,
		Log: func(f string, a ...any) { lines = append(lines, f+"|"+a[len(a)-1].(time.Duration).String()) }}
	h.Dial = func(p string) (*net.UnixConn, error) {
		if fail {
			return nil, errors.New("connect: no such file or directory")
		}
		return net.DialUnix("unixpacket", nil, &net.UnixAddr{Name: p, Net: "unixpacket"})
	}
	try := func(n int) {
		for i := 0; i < n; i++ {
			h.nextDial = time.Time{} // the wait between two attempts is not what is tested here
			h.dial()
		}
	}
	backoffs := func() string {
		var out []string
		for _, l := range lines {
			out = append(out, l[strings.LastIndex(l, "|")+1:])
		}
		return strings.Join(out, " ")
	}
	try(12)
	// the last argument of a line at the cap is capLogEvery, of a growing one the backoff itself
	if got, want := backoffs(), "1s 2s 4s 8s 10s"; got != want {
		t.Fatalf("12 failed dials logged [%s], want [%s] (prov-p2-254.sh helper-down reads this rise)", got, want)
	}
	h.capLog = time.Now().Add(-capLogEvery - time.Second)
	try(5)
	if got, want := backoffs(), "1s 2s 4s 8s 10s 10m0s"; got != want {
		t.Fatalf("after capLogEvery: [%s], want [%s] (one more line, not five)", got, want)
	}
	if !strings.Contains(lines[len(lines)-1], "still") {
		t.Fatalf("the line at the cap does not say it repeats: %q", lines[len(lines)-1])
	}
	fail = false
	try(1)
	if h.c == nil || h.backoff != 0 {
		t.Fatalf("not connected: conn %v backoff %s", h.c, h.backoff)
	}
	h.c.Close()
	h.c = nil
	fail = true
	lines = nil
	try(2)
	if got, want := backoffs(), "1s 2s"; got != want {
		t.Fatalf("after a connection the rise starts again: [%s], want [%s]", got, want)
	}
}

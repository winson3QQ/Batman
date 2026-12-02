package main

// SL-3 S6 (docs/design/255-sl3-write-side.md §9): the root channel. helper-root.sock in RUNDIR (root 0700), the socket
// 0600, SO_PEERCRED uid 0 (sock.Server: anything else is closed), SEQPACKET, CBOR; one message, {1: "ota-gate"} →
// {1: ok, 2: reason}; anything else closes the connection (N38). `batman-provhelper --ota-gate` is batman-slot's client:
// rc 0 ok, 1 refused, 2 the helper not reachable (batman-slot fails closed on any rc but 0, N72).

import (
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"batman-prov/cbor"
	"batman-prov/sock"
)

const rootSockName = "helper-root.sock"

// listenRoot: remove our own stale socket (a helper restart), listen, 0600.
func listenRoot(rundir string, h sock.Handler) (*sock.Server, error) {
	p := filepath.Join(rundir, rootSockName)
	if fi, err := os.Lstat(p); err == nil {
		st, _ := fi.Sys().(*syscall.Stat_t)
		if fi.Mode()&os.ModeSocket == 0 || st == nil || int(st.Uid) != os.Geteuid() {
			return nil, fmt.Errorf("root channel: %s exists and is not our socket", p)
		}
		os.Remove(p)
	}
	srv := &sock.Server{Path: p, PeerUID: os.Geteuid(), GID: -1, Mode: 0o600, Idle: 10 * time.Second, Log: logf}
	if err := srv.Listen(); err != nil {
		return nil, err
	}
	go srv.Serve(h)
	return srv, nil
}

// otaGateClient asks the running helper; out gets one line.
func otaGateClient(rundir string, out io.Writer) int {
	c, err := net.DialUnix("unixpacket", nil, &net.UnixAddr{Name: filepath.Join(rundir, rootSockName), Net: "unixpacket"})
	if err != nil {
		fmt.Fprintf(out, "ota-gate: refused: the helper is not reachable (%v)\n", err)
		return 2
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(15 * time.Second))
	req, _ := cbor.Encode(cbor.M(1, "ota-gate"))
	if _, err := c.Write(req); err != nil {
		fmt.Fprintf(out, "ota-gate: refused: the helper is not reachable (%v)\n", err)
		return 2
	}
	buf := make([]byte, 4096)
	k, err := c.Read(buf)
	if err != nil {
		fmt.Fprintf(out, "ota-gate: refused: no answer from the helper (%v)\n", err)
		return 2
	}
	x, err := cbor.Decode(buf[:k])
	m, isMap := x.(cbor.Map)
	if err != nil || !isMap {
		fmt.Fprintln(out, "ota-gate: refused: a malformed answer")
		return 2
	}
	okv, _ := m.Get(1)
	why, _ := m.Get(2)
	if okv == true {
		fmt.Fprintln(out, "ota-gate: ok")
		return 0
	}
	fmt.Fprintf(out, "ota-gate: refused: %v\n", why)
	return 1
}

// powerOK: §10 — batman-slot power-ok (the supply rules of batman-slot power_ok(); never under its slot lock, I7).
func powerOK() error {
	rc, out := run(nil, "/usr/sbin/batman-slot", "power-ok")
	if rc != 0 {
		if l := lastLine(out); l != "" {
			return errors.New(l)
		}
		return errors.New("batman-slot power-ok failed")
	}
	return nil
}

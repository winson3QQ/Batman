package main

// SL-3 S6 (§9, N38, N72): the root channel end to end over a real SEQPACKET socket — the client's answers (ok /
// refused / not reachable → rc 0 / 1 / 2), an unknown message closes the connection, a peer of another uid gets
// nothing (a server that admits only a uid other than the test's stands for the caller of another uid). Written
// before the code.

import (
	"bytes"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"batman-prov/cbor"
	"batman-prov/sock"
)

func rootRig(t *testing.T, h sock.Handler) string {
	t.Helper()
	d := t.TempDir()
	os.Chmod(d, 0o700)
	srv, err := listenRoot(d, h)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { srv.Close() })
	fi, err := os.Lstat(filepath.Join(d, rootSockName))
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("socket mode %v %v", fi, err)
	}
	return d
}

func TestRootChannelClient(t *testing.T) {
	ans := cbor.M(1, true, 2, "ok")
	d := rootRig(t, func(m cbor.Map) cbor.Map {
		if v, _ := m.Get(1); v != "ota-gate" || len(m) != 1 {
			return nil
		}
		return ans
	})
	var out bytes.Buffer
	if rc := otaGateClient(d, &out); rc != 0 || !strings.Contains(out.String(), "ota-gate: ok") {
		t.Fatalf("ok: rc %d %q", rc, out.String())
	}
	ans = cbor.M(1, false, 2, "not in maintenance mode")
	out.Reset()
	if rc := otaGateClient(d, &out); rc != 1 || !strings.Contains(out.String(), "not in maintenance mode") {
		t.Fatalf("refused: rc %d %q", rc, out.String())
	}
	out.Reset()
	if rc := otaGateClient(t.TempDir(), &out); rc != 2 {
		t.Fatalf("no helper (N72): rc %d %q", rc, out.String())
	}
}

func dialRaw(t *testing.T, d string, req cbor.Map) (cbor.Map, error) {
	t.Helper()
	c, err := net.DialUnix("unixpacket", nil, &net.UnixAddr{Name: filepath.Join(d, rootSockName), Net: "unixpacket"})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(3 * time.Second))
	b, _ := cbor.Encode(req)
	c.Write(b)
	buf := make([]byte, 4096)
	k, err := c.Read(buf)
	if err != nil {
		return nil, err
	}
	x, _ := cbor.Decode(buf[:k])
	m, _ := x.(cbor.Map)
	return m, nil
}

func TestRootChannelUnknownCloses(t *testing.T) {
	d := rootRig(t, func(m cbor.Map) cbor.Map {
		if v, _ := m.Get(1); v != "ota-gate" {
			return nil
		}
		return cbor.M(1, true, 2, "ok")
	})
	if _, err := dialRaw(t, d, cbor.M(1, "get-verdict")); err == nil {
		t.Fatal("an unknown message was answered")
	}
	if m, err := dialRaw(t, d, cbor.M(1, "ota-gate")); err != nil || len(m) != 2 {
		t.Fatalf("ota-gate: %v %v", m, err)
	}
}

// The server admits one uid that is not the test's own: uid 0 when the test is not root, 65534 (nobody) when it
// is (CI runs this package as root with -tags prov_test and fails on any skip) — either way the caller is "another
// uid" and must get nothing.
func TestRootChannelOtherUID(t *testing.T) {
	admit := 0
	if os.Geteuid() == 0 {
		admit = 65534
	}
	d := t.TempDir()
	p := filepath.Join(d, rootSockName)
	srv := &sock.Server{Path: p, PeerUID: admit, GID: -1, Mode: 0o600, Idle: time.Second, Log: func(string, ...any) {}}
	if err := srv.Listen(); err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	go srv.Serve(func(cbor.Map) cbor.Map { return cbor.M(1, true, 2, "ok") })
	var out bytes.Buffer
	if rc := otaGateClient(d, &out); rc == 0 {
		t.Fatalf("a caller of another uid was answered: %q", out.String())
	}
}

func TestListenRootRefusesAForeignFile(t *testing.T) {
	d := t.TempDir()
	os.WriteFile(filepath.Join(d, rootSockName), []byte("x"), 0o600)
	if _, err := listenRoot(d, func(cbor.Map) cbor.Map { return nil }); err == nil {
		t.Fatal("listened over a file that is not our socket")
	}
}

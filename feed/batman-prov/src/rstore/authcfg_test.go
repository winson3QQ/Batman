package rstore

// Trace: design §3 "auth / cfg 分界" (what each generation carries) and §6.3 carried keys (every value converge writes
// into shadow / authorized_keys / uci comes from here, so the decoder is the input validation of a root writer).
// Written before the code (TDD, owner 2026-11-30).

import (
	"bytes"
	"errors"

	"batman-prov/cbor"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func goodAuth() *Auth {
	return &Auth{
		Record:   []byte{0xa0},
		Root:     "$6$saltsaltsaltsalt$" + strings.Repeat("aB3./", 17) + "x",
		SSHKeys:  []string{"ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOwner owner@phone"},
		EMCON:    false,
		Mesh:     &Mesh{Key: "0123456789abcdef0123", ID: "batmesh-7f3a", Channel: "28"},
		APKey:    "apkey-0123456789",
		HostKeys: []HostKey{{Name: "dropbear_ed25519_host_key", Data: []byte{1, 2, 3}}},
		Cont:     &Cont{Hostname: "manet-7f3a", Addr: &Addr{IPAddr: "10.41.12.1", DHCPStart: 116}},
	}
}

func goodCfg() *Cfg {
	return &Cfg{AP: &AP{SSID: "batman-7f3a", Encryption: "psk2"}, Country: "US", TxPower: "", Channel: "42"}
}

func TestAuthCfgRoundTrip(t *testing.T) {
	a, c := goodAuth(), goodCfg()
	ab, err := a.Encode()
	if err != nil {
		t.Fatal(err)
	}
	cb, err := c.Encode()
	if err != nil {
		t.Fatal(err)
	}
	a2, err := DecodeAuth(ab)
	if err != nil {
		t.Fatal(err)
	}
	c2, err := DecodeCfg(cb)
	if err != nil {
		t.Fatal(err)
	}
	ab2, _ := a2.Encode()
	cb2, _ := c2.Encode()
	if string(ab2) != string(ab) || string(cb2) != string(cb) {
		t.Fatal("round trip changed the encoding")
	}
	// optional parts absent
	a.Mesh, a.Cont, a.HostKeys, a.SSHKeys = nil, nil, nil, nil
	c.AP = nil
	ab, _ = a.Encode()
	cb, _ = c.Encode()
	if a3, err := DecodeAuth(ab); err != nil || a3.Mesh != nil || a3.Cont != nil {
		t.Fatalf("%+v %v", a3, err)
	}
	if c3, err := DecodeCfg(cb); err != nil || c3.AP != nil {
		t.Fatalf("%+v %v", c3, err)
	}
}

// Every value ends up in /etc/shadow, authorized_keys or uci as root: anything that could add a line, a field or a
// path must be rejected by the decoder (a damaged or hostile R must not become a second shadow line).
func TestAuthRejectsInjection(t *testing.T) {
	cases := map[string]func(a *Auth){
		"root with colon":         func(a *Auth) { a.Root = "$6$x$y:0:0" },
		"root with newline":       func(a *Auth) { a.Root = "$6$x$y\nevil::0:0" },
		"root empty":              func(a *Auth) { a.Root = "" },
		"root hash short":         func(a *Auth) { a.Root = "$6$salt$" + strings.Repeat("a", 85) },
		"root unknown scheme":     func(a *Auth) { a.Root = "$2b$10$" + strings.Repeat("a", 53) },
		"root rounds too low":     func(a *Auth) { a.Root = "$6$rounds=999$salt$" + strings.Repeat("a", 86) },
		"root star":               func(a *Auth) { a.Root = "*" },
		"ssh line with newline":   func(a *Auth) { a.SSHKeys = []string{"ssh-ed25519 AAAA a\nssh-rsa BBBB evil"} },
		"ssh line with NUL":       func(a *Auth) { a.SSHKeys = []string{"ssh-ed25519 AAAA\x00"} },
		"ssh line not a key":      func(a *Auth) { a.SSHKeys = []string{"command=\"sh\" ssh-ed25519 AAAA"} },
		"hostkey path":            func(a *Auth) { a.HostKeys = []HostKey{{Name: "../shadow", Data: []byte{1}}} },
		"hostkey other name":      func(a *Auth) { a.HostKeys = []HostKey{{Name: "authorized_keys", Data: []byte{1}}} },
		"hostkey empty":           func(a *Auth) { a.HostKeys = []HostKey{{Name: "dropbear_rsa_host_key"}} },
		"hostkey twice":           func(a *Auth) { a.HostKeys = append(a.HostKeys, a.HostKeys[0]) },
		"mesh key short":          func(a *Auth) { a.Mesh.Key = "short" },
		"mesh key newline":        func(a *Auth) { a.Mesh.Key = "0123456789\nabcdef" },
		"mesh key quote":          func(a *Auth) { a.Mesh.Key = "0123456789'abcdef" },
		"mesh key placeholder":    func(a *Auth) { a.Mesh.Key = "CHANGE-ME-NOW" },
		"mesh id empty":           func(a *Auth) { a.Mesh.ID = "" },
		"hostname space":          func(a *Auth) { a.Cont.Hostname = "a b" },
		"hostname quote":          func(a *Auth) { a.Cont.Hostname = "a'b" },
		"hostname 64":             func(a *Auth) { a.Cont.Hostname = strings.Repeat("a", 64) },
		"ipaddr not an address":   func(a *Auth) { a.Cont.Addr.IPAddr = "10.41.1.1; reboot" },
		"ipaddr ipv6":             func(a *Auth) { a.Cont.Addr.IPAddr = "fe80::1" },
		"ipaddr not canonical":    func(a *Auth) { a.Cont.Addr.IPAddr = "10.41.012.1" },
		"dhcp start 0":            func(a *Auth) { a.Cont.Addr.DHCPStart = 0 },
		"dhcp start 65536":        func(a *Auth) { a.Cont.Addr.DHCPStart = 65536 },
		"cont with neither group": func(a *Auth) { a.Cont = &Cont{} },
	}
	for name, mut := range cases {
		a := goodAuth()
		mut(a)
		b, err := a.Encode()
		if err != nil {
			continue // refused already at encode: also fine
		}
		if _, err := DecodeAuth(b); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// The decoder itself validates (a damaged or hostile R is not produced by our Encode): the same bad values written
// as raw CBOR, bypassing Encode, must be rejected.
func TestDecodeValidatesRawCBOR(t *testing.T) {
	ok := goodAuth()
	raw := func(root string, ssh []any, mesh any, hk []any, cont any) []byte {
		b, err := cbor.Encode(cbor.M(1, uint64(Schema), 2, ok.Record, 3, root, 4, ssh, 5, false, 6, mesh, 7, hk, 8, cont,
			9, "", 10, nil, 11, nil, 12, nil))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	good := func() (string, []any, any, []any, any) {
		return ok.Root, []any{ok.SSHKeys[0]}, cbor.M(1, ok.Mesh.Key, 2, ok.Mesh.ID, 3, ok.Mesh.Channel),
			[]any{cbor.M(1, "dropbear_ed25519_host_key", 2, []byte{1})},
			cbor.M(1, "h", 2, cbor.M(1, "10.41.1.1", 2, uint64(116)))
	}
	r, s, m, h, c := good()
	if _, err := DecodeAuth(raw(r, s, m, h, c)); err != nil {
		t.Fatalf("control: the good raw auth is rejected: %v", err)
	}
	bad := map[string][]byte{}
	r, s, m, h, c = good()
	bad["root newline"] = raw("$6$x$y\nevil::0:0", s, m, h, c)
	bad["ssh newline"] = raw(r, []any{"ssh-ed25519 AAAA a\nssh-rsa BBBB evil"}, m, h, c)
	bad["mesh placeholder"] = raw(r, s, cbor.M(1, Placeholder, 2, "id", 3, "28"), h, c)
	bad["hostkey path"] = raw(r, s, m, []any{cbor.M(1, "../../etc/shadow", 2, []byte{1})}, c)
	bad["ipaddr"] = raw(r, s, m, h, cbor.M(1, "h", 2, cbor.M(1, "1.2.3.4;x", 2, uint64(116))))
	bad["hostname empty string"] = raw(r, s, m, h, cbor.M(1, "", 2, cbor.M(1, "10.41.1.1", 2, uint64(116))))
	bad["cont both null"] = raw(r, s, m, h, cbor.M(1, nil, 2, nil))
	bad["cont extra key"] = raw(r, s, m, h, cbor.M(1, "h", 2, nil, 3, "x"))
	bad["addr start a string"] = raw(r, s, m, h, cbor.M(1, "h", 2, cbor.M(1, "10.41.1.1", 2, "116")))
	bad["addr extra key"] = raw(r, s, m, h, cbor.M(1, "h", 2, cbor.M(1, "10.41.1.1", 2, uint64(116), 3, "x")))
	for name, b := range bad {
		if _, err := DecodeAuth(b); err == nil {
			t.Errorf("raw %s accepted", name)
		}
	}
	cb, err := cbor.Encode(cbor.M(1, uint64(Schema), 2, cbor.M(1, "ssid", 2, "none"), 3, "US", 4, "", 5, "42"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := DecodeCfg(cb); err == nil {
		t.Error("raw cfg with an unknown AP encryption accepted")
	}
	// an extra key is a schema error, not ignored
	eb, _ := cbor.Encode(cbor.M(1, uint64(Schema), 2, nil, 3, "US", 4, "", 5, "42", 6, "x"))
	if _, err := DecodeCfg(eb); err == nil {
		t.Error("cfg with an extra key accepted")
	}
}

func TestCfgRejectsBadValues(t *testing.T) {
	cases := map[string]func(c *Cfg){
		"ap ssid empty":   func(c *Cfg) { c.AP.SSID = "" },
		"ap ssid long":    func(c *Cfg) { c.AP.SSID = strings.Repeat("s", 33) },
		"ap enc unknown":  func(c *Cfg) { c.AP.Encryption = "none" },
		"country lower":   func(c *Cfg) { c.Country = "us" },
		"country long":    func(c *Cfg) { c.Country = "USA" },
		"txpower letters": func(c *Cfg) { c.TxPower = "max" },
		"channel letters": func(c *Cfg) { c.Channel = "auto;x" },
	}
	for name, mut := range cases {
		c := goodCfg()
		mut(c)
		b, err := c.Encode()
		if err != nil {
			continue
		}
		if _, err := DecodeCfg(b); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// The forms prov_root_hash_ok accepts stay accepted (v1.6 conversion carries existing hashes into R).
func TestAuthRootFormsOfProvLock(t *testing.T) {
	for _, r := range []string{
		"!",
		"$1$abcdefgh$" + strings.Repeat("a", 22),
		"$5$rounds=5000$salt$" + strings.Repeat("a", 43),
		"$6$rounds=1000$saltsaltsaltsalt$" + strings.Repeat("Z", 86),
		"$6$" + "$" + strings.Repeat("a", 86), // sha-512 crypt with an empty salt (not a $$ name: check-tmp-trust)
	} {
		a := goodAuth()
		a.Root = r
		b, err := a.Encode()
		if err != nil {
			t.Errorf("%q refused: %v", r, err)
			continue
		}
		if _, err := DecodeAuth(b); err != nil {
			t.Errorf("%q: %v", r, err)
		}
	}
}

func TestAuthVersionAndShape(t *testing.T) {
	b, _ := goodAuth().Encode()
	// bump the version byte: key 1 is the first entry, value 3 → 4 (map header ac, key 01, value 03)
	if b[1] != 0x01 || b[2] != 0x03 {
		t.Fatalf("unexpected encoding head % x", b[:3])
	}
	nb := append([]byte(nil), b...)
	nb[2] = 0x04
	if _, err := DecodeAuth(nb); !errors.Is(err, ErrSchemaTooNew) {
		t.Fatalf("version 4: %v", err)
	}
	if _, err := DecodeAuth(b[:len(b)-1]); err == nil {
		t.Fatal("truncated accepted")
	}
	if _, err := DecodeAuth(append(append([]byte(nil), b...), 0x00)); err == nil {
		t.Fatal("trailing byte accepted")
	}
	cb, _ := goodCfg().Encode()
	if _, err := DecodeAuth(cb); err == nil {
		t.Fatal("cfg decoded as auth")
	}
}

// CopyGen writes the working copy (design §6.1 step "RUNDIR 工作副本") from a generation stage 1 accepted, checking
// each file against the MANIFEST again (a file changed between the verdict and the copy is not copied).
func TestCopyGen(t *testing.T) {
	r, v2 := root(t)
	d := filepath.Join(v2, "gen-4")
	must(t, os.MkdirAll(d, 0o700))
	ab, _ := goodAuth().Encode()
	cb, _ := goodCfg().Encode()
	must(t, os.WriteFile(filepath.Join(d, "auth.cbor"), ab, 0o600))
	must(t, os.WriteFile(filepath.Join(d, "cfg.cbor"), cb, 0o600))
	man := []byte("parent factory\n" + sumHex(ab) + " auth.cbor\n" + sumHex(cb) + " cfg.cbor\n")
	must(t, os.WriteFile(filepath.Join(d, "MANIFEST"), man, 0o600))
	must(t, os.WriteFile(filepath.Join(v2, "HEAD"), head("batman-r 1", "gen 4 "+sumHex(man)), 0o600))

	dst := filepath.Join(t.TempDir(), "r")
	must(t, os.Mkdir(dst, 0o700))
	if err := CopyGen(r, 4, sumHex(man), dst); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"auth.cbor", "cfg.cbor"} {
		st, err := os.Stat(filepath.Join(dst, f))
		if err != nil || st.Mode().Perm() != 0o600 {
			t.Fatalf("%s: %v %v", f, st, err)
		}
	}
	a, c, err := LoadWork(dst)
	if err != nil || a.Mesh == nil || c.AP == nil {
		t.Fatalf("%+v %+v %v", a, c, err)
	}
	if g, err := os.ReadFile(filepath.Join(dst, "gen")); err != nil || string(g) != "4\n" {
		t.Fatalf("gen file %q %v", g, err)
	}

	// tampered after the verdict
	dst2 := filepath.Join(t.TempDir(), "r")
	must(t, os.Mkdir(dst2, 0o700))
	// a VALID cfg that is not the one the MANIFEST lists (only the sha comparison catches it)
	other := goodCfg()
	other.Country = "TW"
	ob, _ := other.Encode()
	must(t, os.WriteFile(filepath.Join(d, "cfg.cbor"), ob, 0o600))
	if err := CopyGen(r, 4, sumHex(man), dst2); err == nil {
		t.Fatal("changed file copied")
	}
	if m, _ := os.ReadDir(dst2); len(m) != 0 {
		t.Fatalf("partial copy left: %v", m)
	}

	// failure after the first files were written (gen exists): all or nothing
	must(t, os.WriteFile(filepath.Join(d, "cfg.cbor"), cb, 0o600))
	dst3 := filepath.Join(t.TempDir(), "r")
	must(t, os.Mkdir(dst3, 0o700))
	must(t, os.WriteFile(filepath.Join(dst3, "gen"), []byte("1\n"), 0o600))
	if err := CopyGen(r, 4, sumHex(man), dst3); err == nil {
		t.Fatal("copy over an existing gen file accepted")
	}
	if m, _ := os.ReadDir(dst3); len(m) != 1 {
		t.Fatalf("partial copy left (or the existing file removed): %v", m)
	}
	if g, _ := os.ReadFile(filepath.Join(dst3, "gen")); string(g) != "1\n" {
		t.Fatalf("a file CopyGen did not create was changed: %q", g)
	}
	// the first file already exists: CopyGen fails and leaves it as it was
	dst4 := filepath.Join(t.TempDir(), "r")
	must(t, os.Mkdir(dst4, 0o700))
	must(t, os.WriteFile(filepath.Join(dst4, "auth.cbor"), []byte("theirs"), 0o600))
	if err := CopyGen(r, 4, sumHex(man), dst4); err == nil {
		t.Fatal("copy over an existing auth.cbor accepted")
	}
	if g, err := os.ReadFile(filepath.Join(dst4, "auth.cbor")); err != nil || string(g) != "theirs" {
		t.Fatalf("a file CopyGen did not create was removed or changed: %q %v", g, err)
	}

	// read error
	old := readFile
	defer func() { readFile = old }()
	readFile = func(p string) ([]byte, error) {
		if filepath.Base(p) == "auth.cbor" {
			return nil, &os.PathError{Op: "read", Path: p, Err: syscall.EIO}
		}
		return old(p)
	}
	if err := CopyGen(r, 4, sumHex(man), dst2); err == nil {
		t.Fatal("EIO copied")
	}
}

// A working copy with a missing or undecodable file is an error, never "no keys".
func TestLoadWorkRejectsBroken(t *testing.T) {
	dst := t.TempDir()
	if _, _, err := LoadWork(dst); err == nil {
		t.Fatal("empty working copy accepted")
	}
	ab, _ := goodAuth().Encode()
	must(t, os.WriteFile(filepath.Join(dst, "auth.cbor"), ab, 0o600))
	must(t, os.WriteFile(filepath.Join(dst, "cfg.cbor"), []byte{0xff}, 0o600))
	must(t, os.WriteFile(filepath.Join(dst, "gen"), []byte("4\n"), 0o600))
	if _, _, err := LoadWork(dst); err == nil {
		t.Fatal("broken cfg accepted")
	}
}

// Security re-review r3 (#455 B MINOR-6): CopyGen copies by the MANIFEST HEAD named — a MANIFEST that reads back
// different (a hostile card; a write between the verdict and the copy) is f5 broken even when the files match it.
func TestCopyGenChecksManifestAgainstHead(t *testing.T) {
	r, v2 := root(t)
	d := filepath.Join(v2, "gen-4")
	must(t, os.MkdirAll(d, 0o700))
	ab, _ := goodAuth().Encode()
	cb, _ := goodCfg().Encode()
	must(t, os.WriteFile(filepath.Join(d, "auth.cbor"), ab, 0o600))
	must(t, os.WriteFile(filepath.Join(d, "cfg.cbor"), cb, 0o600))
	headMan := []byte("parent factory\n" + sumHex(ab) + " auth.cbor\n" + sumHex(cb) + " cfg.cbor\n")
	other := goodCfg()
	other.Country = "TW"
	ob, _ := other.Encode()
	must(t, os.WriteFile(filepath.Join(d, "cfg.cbor"), ob, 0o600))
	must(t, os.WriteFile(filepath.Join(d, "MANIFEST"), []byte("parent factory\n"+sumHex(ab)+" auth.cbor\n"+sumHex(ob)+" cfg.cbor\n"), 0o600))
	dst := filepath.Join(t.TempDir(), "r")
	must(t, os.Mkdir(dst, 0o700))
	err := CopyGen(r, 4, sumHex(headMan), dst)
	if !errors.Is(err, ErrGenBroken) {
		t.Fatalf("MANIFEST that is not HEAD's: %v, want ErrGenBroken", err)
	}
	if m, _ := os.ReadDir(dst); len(m) != 0 {
		t.Fatalf("copied: %v", m)
	}
}

// ---- S8 (docs/design/255-s8-carried.md §2; trace §10; N86) ---------------------------------------------------------

// reschema re-encodes a gen file with another schema number in key 1 (and, for auth, another value in key 8).
func reschema(t *testing.T, b []byte, schema uint64, cont any, setCont bool) []byte {
	t.Helper()
	x, err := cbor.Decode(b)
	if err != nil {
		t.Fatal(err)
	}
	m := x.(cbor.Map)
	for i := range m {
		switch k, _ := m[i].K.(uint64); {
		case k == 1:
			m[i].V = schema
		case k == 8 && setCont:
			m[i].V = cont
		}
	}
	out, err := cbor.Encode(m)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// This image writes schema 3 and reads 2 and 3; above 3 is too new, never "broken" (auth and cfg alike).
func TestS8Schema(t *testing.T) {
	a, c := goodAuth(), goodCfg()
	ab, _ := a.Encode()
	cb, _ := c.Encode()
	for name, b := range map[string][]byte{"auth": ab, "cfg": cb} {
		x, _ := cbor.Decode(b)
		if v, _ := x.(cbor.Map).Get(1); v != uint64(3) {
			t.Fatalf("%s written with schema %v, want 3", name, v)
		}
	}
	// schema 2 as S7 wrote it (cont was always null then)
	if got, err := DecodeAuth(reschema(t, ab, 2, nil, true)); err != nil || got.Cont != nil || len(got.HostKeys) != 1 {
		t.Fatalf("a schema-2 auth is not read: %v", err)
	}
	if _, err := DecodeCfg(reschema(t, cb, 2, nil, false)); err != nil {
		t.Fatalf("a schema-2 cfg is not read: %v", err)
	}
	// a cont under schema 2 (its old 5-key shape, or the new one): nothing ever wrote that — broken, not converted
	old := cbor.M(1, "manet-1", 2, "10.41.12.1", 3, "static", 4, "1", 5, "0")
	for name, cont := range map[string]any{"old shape": old, "new shape": cbor.M(1, "manet-1", 2, nil)} {
		if _, err := DecodeAuth(reschema(t, ab, 2, cont, true)); err == nil || errors.Is(err, ErrSchemaTooNew) {
			t.Errorf("schema 2 with a cont (%s): %v", name, err)
		}
	}
	// the old shape under schema 3 is broken too
	if _, err := DecodeAuth(reschema(t, ab, 3, old, true)); err == nil {
		t.Error("schema 3 with the 5-key cont accepted")
	}
	for _, s := range []uint64{4, 99} {
		if _, err := DecodeAuth(reschema(t, ab, s, nil, false)); !errors.Is(err, ErrSchemaTooNew) {
			t.Errorf("auth schema %d: %v, want ErrSchemaTooNew", s, err)
		}
		if _, err := DecodeCfg(reschema(t, cb, s, nil, false)); !errors.Is(err, ErrSchemaTooNew) {
			t.Errorf("cfg schema %d: %v, want ErrSchemaTooNew", s, err)
		}
	}
	for _, s := range []uint64{0, 1} {
		if _, err := DecodeAuth(reschema(t, ab, s, nil, false)); err == nil || errors.Is(err, ErrSchemaTooNew) {
			t.Errorf("auth schema %d: %v, want broken", s, err)
		}
	}
}

// The two groups of a cont are independent and survive a round trip; a hostname openmanetd's rename accepts is valid.
func TestS8ContShape(t *testing.T) {
	for name, c := range map[string]*Cont{
		"both":         {Hostname: "team_a", Addr: &Addr{IPAddr: "10.41.134.15", DHCPStart: 116}},
		"name only":    {Hostname: "-x_y-"},
		"address only": {Addr: &Addr{IPAddr: "10.41.1.9", DHCPStart: 65535}},
	} {
		a := goodAuth()
		a.Cont = c
		b, err := a.Encode()
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		got, err := DecodeAuth(b)
		if err != nil || got.Cont == nil || got.Cont.Hostname != c.Hostname || (got.Cont.Addr == nil) != (c.Addr == nil) ||
			(c.Addr != nil && *got.Cont.Addr != *c.Addr) {
			t.Fatalf("%s: round trip: %+v %v", name, got, err)
		}
	}
	// the network rules are NOT the store's: an address outside the mesh range must not make the whole auth broken
	a := goodAuth()
	a.Cont = &Cont{Addr: &Addr{IPAddr: "192.168.1.1", DHCPStart: 1}}
	if b, err := a.Encode(); err != nil {
		t.Fatalf("an out-of-range address is a structural error: %v", err)
	} else if _, err := DecodeAuth(b); err != nil {
		t.Fatalf("an out-of-range address makes auth broken: %v", err)
	}
}

// S8 code review L2: an auth that would encode past the size the decoder reads is refused at Encode, so no commit
// (the carried one is not owner-signed) can write a generation the next boot calls broken. Before: Encode returned
// it and DecodeAuth refused the same bytes.
func TestS8EncodeRefusesOversize(t *testing.T) {
	a := goodAuth()
	a.HostKeys = nil
	for _, n := range []string{"dropbear_ed25519_host_key", "dropbear_rsa_host_key", "dropbear_ecdsa_host_key"} {
		a.HostKeys = append(a.HostKeys, HostKey{Name: n, Data: bytes.Repeat([]byte{7}, 8192)})
	}
	a.SSHKeys = nil
	for i := 0; i < 5; i++ {
		a.SSHKeys = append(a.SSHKeys, "ssh-rsa "+strings.Repeat("A", 8100)+" k")
	}
	b, err := a.Encode()
	if err != nil {
		t.Fatalf("a large but readable auth was refused: %v", err)
	}
	if len(b) > maxGenFile {
		t.Fatalf("the control is already too large (%d)", len(b))
	}
	if _, err := DecodeAuth(b); err != nil {
		t.Fatalf("control does not decode: %v", err)
	}
	a.Record = bytes.Repeat([]byte{0xa0}, maxGenFile-len(b)+16) // push it past the limit
	if b2, err := a.Encode(); err == nil {
		t.Fatalf("an auth of %d bytes was encoded (the decoder reads at most %d)", len(b2), maxGenFile)
	}
}

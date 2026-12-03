package rstore

// SL-3 (docs/design/255-sl3-write-side.md, frozen 2026-12-01) — the R side. Trace §9: §2 data placement (schema 2),
// C2 compare-and-swap commit, I4 (an error after the commit point), I6 (downgrade = F5 broken), no lkg in SL-3.
// Written before the code (tests first); the negative control of each is recorded in the PR body.

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"batman-prov/cbor"
)

func h32(c byte) []byte { return bytes.Repeat([]byte{c}, 32) }

func sl3Auth() *Auth {
	a := goodAuth()
	a.Mesh = &Mesh{Key: "0123456789abcdef0123", ID: "batmesh-7f3a", Channel: "28"}
	a.APKey = "apkey-0123456789"
	a.Pending = &Pending{NetCfg: []byte{0xa1, 1, 2}, SecRaw: []byte{0xa1, 1, 3}, Version: 4, NetID: []byte("net-1"),
		ObjHash: h32(1), SignerHash: h32(2), Mesh: &Mesh{Key: "fedcba9876543210fedc", ID: "batmesh-7f3b", Channel: "36"}}
	a.LastOp = &LastOp{Op: h32(3), Kind: "join", Result: "pending", Gen: 7, SignerHash: h32(4),
		CommitBootID: "0b6c1c9e-1f3a-4c55-9d8e-2a7b3c4d5e6f"}
	a.LastMaint = &LastMaint{Event: "enter", How: "ble", SignerHash: h32(5)}
	return a
}

func sl3Cfg() *Cfg {
	return &Cfg{AP: &AP{SSID: "batman-7f3a", Encryption: "psk2"}, Country: "US", TxPower: "", Channel: "42"}
}

// §2: every SL-3 field survives a round trip byte for byte; the AP password is in auth, not cfg.
func TestSL3Schema2RoundTrip(t *testing.T) {
	a, c := sl3Auth(), sl3Cfg()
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
	if ab2, _ := a2.Encode(); !bytes.Equal(ab, ab2) {
		t.Fatal("auth round trip changed the encoding")
	}
	if cb2, _ := c2.Encode(); !bytes.Equal(cb, cb2) {
		t.Fatal("cfg round trip changed the encoding")
	}
	if a2.APKey != "apkey-0123456789" || a2.Mesh.Channel != "28" || a2.Pending.Version != 4 ||
		a2.LastOp.Result != "pending" || a2.LastMaint.How != "ble" {
		t.Fatalf("fields lost: %+v", a2)
	}
	if bytes.Contains(cb, []byte("apkey-0123456789")) {
		t.Fatal("the AP password is in cfg.cbor")
	}
	for _, b := range [][]byte{ab, cb} {
		x, _ := cbor.Decode(b)
		if v, _ := x.(cbor.Map).Get(1); v != uint64(Schema) {
			t.Fatalf("file schema %v, want %d", v, Schema)
		}
	}
	// optional parts absent
	a.Pending, a.LastOp, a.LastMaint, a.Mesh, a.APKey = nil, nil, nil, nil, ""
	c.AP = nil
	ab, err = a.Encode()
	if err != nil {
		t.Fatal(err)
	}
	if a3, err := DecodeAuth(ab); err != nil || a3.Pending != nil || a3.LastOp != nil || a3.LastMaint != nil {
		t.Fatalf("%+v %v", a3, err)
	}
}

// §2 + I6: a schema-1 file (build 46 and other bench images) read by this image is F5 broken, not "too new"; a file
// newer than this image's (3 since S8) is ErrSchemaTooNew.
func TestSL3SchemaVersions(t *testing.T) {
	v1auth, _ := cbor.Encode(cbor.M(1, uint64(1), 2, []byte{0xa0}, 3, "!", 4, []any{}, 5, false, 6, nil, 7, []any{}, 8, nil))
	if _, err := DecodeAuth(v1auth); err == nil || errors.Is(err, ErrSchemaTooNew) {
		t.Fatalf("schema-1 auth: %v (want broken)", err)
	}
	v1cfg, _ := cbor.Encode(cbor.M(1, uint64(1), 2, nil, 3, "US", 4, "", 5, "42"))
	if _, err := DecodeCfg(v1cfg); err == nil || errors.Is(err, ErrSchemaTooNew) {
		t.Fatalf("schema-1 cfg: %v (want broken)", err)
	}
	ab, _ := sl3Auth().Encode()
	x, _ := cbor.Decode(ab)
	m := x.(cbor.Map)
	for i := range m {
		if m[i].K == uint64(1) {
			m[i].V = uint64(Schema + 1)
		}
	}
	nb, _ := cbor.Encode(m)
	if _, err := DecodeAuth(nb); !errors.Is(err, ErrSchemaTooNew) {
		t.Fatalf("a newer schema: %v", err)
	}
}

// §2 enumerations and value rules: anything outside them is refused on encode and on decode.
func TestSL3RejectsBadValues(t *testing.T) {
	cases := map[string]func(a *Auth, c *Cfg){
		"kind unknown":       func(a *Auth, c *Cfg) { a.LastOp.Kind = "reboot" },
		"result unknown":     func(a *Auth, c *Cfg) { a.LastOp.Result = "done" },
		"failed no reason":   func(a *Auth, c *Cfg) { a.LastOp.Result = "failed()" },
		"failed bad reason":  func(a *Auth, c *Cfg) { a.LastOp.Result = "failed(a b)" },
		"op empty":           func(a *Auth, c *Cfg) { a.LastOp.Op = nil },
		"boot id junk":       func(a *Auth, c *Cfg) { a.LastOp.CommitBootID = "x\ny" },
		"signer short":       func(a *Auth, c *Cfg) { a.LastOp.SignerHash = []byte{1} },
		"pending v0":         func(a *Auth, c *Cfg) { a.Pending.Version = 0 },
		"pending hash short": func(a *Auth, c *Cfg) { a.Pending.ObjHash = []byte{1, 2} },
		"pending no netcfg":  func(a *Auth, c *Cfg) { a.Pending.NetCfg = nil },
		"pending no net_id":  func(a *Auth, c *Cfg) { a.Pending.NetID = nil },
		"maint event":        func(a *Auth, c *Cfg) { a.LastMaint.Event = "open" },
		"maint how":          func(a *Auth, c *Cfg) { a.LastMaint.How = "mesh" },
		"ap key short":       func(a *Auth, c *Cfg) { a.APKey = "1234567" },
		"ap key newline":     func(a *Auth, c *Cfg) { a.APKey = "abcdefgh\nx" },
		"ap key placeholder": func(a *Auth, c *Cfg) { a.APKey = Placeholder },
		"ap without key":     func(a *Auth, c *Cfg) { a.APKey = "" },
		"mesh channel":       func(a *Auth, c *Cfg) { a.Mesh.Channel = "auto" },
		"txpower leading 0":  func(a *Auth, c *Cfg) { c.TxPower = "07" },
		"txpower 5 digits":   func(a *Auth, c *Cfg) { c.TxPower = "10000" },
	}
	for name, mut := range cases {
		a, c := sl3Auth(), sl3Cfg()
		mut(a, c)
		ab, errA := a.Encode()
		cb, errC := c.Encode()
		if name == "ap without key" { // a cross-file rule: checked where both files meet (Pair)
			if err := Pair(a, c); err == nil {
				t.Errorf("%s: accepted", name)
			}
			continue
		}
		if errA != nil || errC != nil {
			continue
		}
		_, errA = DecodeAuth(ab)
		_, errC = DecodeCfg(cb)
		if errA == nil && errC == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	for _, ok := range []string{"", "0", "20", "9999"} {
		c := sl3Cfg()
		c.TxPower = ok
		if _, err := c.Encode(); err != nil {
			t.Errorf("txpower %q refused", ok)
		}
	}
	a := sl3Auth()
	a.LastOp.Result = "failed(reboot)"
	if _, err := a.Encode(); err != nil {
		t.Errorf("failed(reboot) refused: %v", err)
	}
	if err := Pair(sl3Auth(), sl3Cfg()); err != nil {
		t.Errorf("a good pair refused: %v", err)
	}
	c := sl3Cfg()
	c.AP = nil
	if err := Pair(sl3Auth(), c); err == nil {
		t.Error("an AP password without an AP accepted")
	}
}

// C2: Commit takes the HEAD the caller computed from; a different HEAD on disk is ErrStale and nothing is written.
func TestSL3CommitCompareAndSwap(t *testing.T) {
	r, v2 := factoryRoot(t, 0)
	base, err := HeadBase(r)
	if err != nil || base != "factory 0" {
		t.Fatalf("base %q %v", base, err)
	}
	g1, err := Commit(r, base, sl3Auth(), sl3Cfg())
	if err != nil || g1 != 1 {
		t.Fatalf("gen %d %v", g1, err)
	}
	// a second writer computed from the old HEAD
	before, _ := os.ReadFile(filepath.Join(v2, "HEAD"))
	if _, err := Commit(r, base, sl3Auth(), sl3Cfg()); !errors.Is(err, ErrStale) {
		t.Fatalf("stale base: %v", err)
	}
	after, _ := os.ReadFile(filepath.Join(v2, "HEAD"))
	if !bytes.Equal(before, after) || strings.Join(gens(t, v2), ",") != "gen-1" {
		t.Fatalf("a stale commit wrote: HEAD changed %v, gens %v", !bytes.Equal(before, after), gens(t, v2))
	}
	b2, _ := HeadBase(r)
	if !strings.HasPrefix(b2, "gen 1 ") {
		t.Fatalf("base after commit %q", b2)
	}
	if g2, err := Commit(r, b2, sl3Auth(), sl3Cfg()); err != nil || g2 != 2 {
		t.Fatalf("fresh base: %d %v", g2, err)
	}
}

// §2: SL-3 sets no lkg; a commit keeps only HEAD's generation (a stray lkg from a bench image keeps nothing alive).
func TestSL3CommitKeepsOnlyHead(t *testing.T) {
	r, v2 := factoryRoot(t, 0)
	b, _ := HeadBase(r)
	g1, _ := Commit(r, b, sl3Auth(), sl3Cfg())
	must(t, os.WriteFile(filepath.Join(v2, "lkg"), []byte("1\n"), 0o600))
	b, _ = HeadBase(r)
	g2, _ := Commit(r, b, sl3Auth(), sl3Cfg())
	b, _ = HeadBase(r)
	g3, err := Commit(r, b, sl3Auth(), sl3Cfg())
	if err != nil || g1 != 1 || g3 != g2+1 {
		t.Fatal(err)
	}
	if got := strings.Join(gens(t, v2), ","); got != "gen-3" {
		t.Fatalf("generations %s, want gen-3", got)
	}
}

// I4: an error after the commit point (the reclaim) says so — the new generation IS HEAD and the caller carries on
// (schedules the reboot, replies) instead of reporting a failure.
func TestSL3ErrorAfterCommitPoint(t *testing.T) {
	r, _ := factoryRoot(t, 0)
	b, _ := HeadBase(r)
	cut := errors.New("reclaim failed")
	faultAt = func(s string) error {
		if s == "reclaim" {
			return cut
		}
		return nil
	}
	defer func() { faultAt = nil }()
	g, err := Commit(r, b, sl3Auth(), sl3Cfg())
	faultAt = nil
	if !errors.Is(err, ErrAfterCommitPoint) || g != 1 {
		t.Fatalf("gen %d err %v (want ErrAfterCommitPoint, gen 1)", g, err)
	}
	if nb, _ := HeadBase(r); !strings.HasPrefix(nb, "gen 1 ") {
		t.Fatalf("HEAD %q is not the new generation", nb)
	}
	// an error before the commit point is not ErrAfterCommitPoint
	faultAt = func(s string) error {
		if s == "head-rename" {
			return cut
		}
		return nil
	}
	nb, _ := HeadBase(r)
	if _, err := Commit(r, nb, sl3Auth(), sl3Cfg()); errors.Is(err, ErrAfterCommitPoint) || err == nil {
		t.Fatalf("a cut before the commit point: %v", err)
	}
}

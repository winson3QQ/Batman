//go:build prov_se

package main

// The gate of `se-burn` (docs/design/255-chip-backend.md §3.5's table; trace T50–T53): who may change the chip and
// on which card. The steps themselves are tested in package seburn.

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"batman-prov/rstore"
	"batman-prov/se608"
	"batman-prov/se608/fakechip"
	"batman-prov/seburn"
	"batman-prov/secert"
)

type burnRig struct {
	*seRig
	chipBusy, lockBusy bool
	out, errw          bytes.Buffer
}

func newBurnRig(t *testing.T, chip *fakechip.Chip) *burnRig {
	r := &burnRig{seRig: newSERig(t)}
	r.chip = chip
	return r
}

func (r *burnRig) run(stdin string, args ...string) (int, burnOut) {
	r.t.Helper()
	r.out.Reset()
	r.errw.Reset()
	rc := seBurn(args, burnDeps{
		open: func() (se608.Bus, func(), error) {
			if r.chipBusy {
				return nil, nil, se608.ErrBusy
			}
			r.held++
			return r.chip, func() { r.held-- }, nil
		},
		tryLock: func() (func(), error) {
			if r.lockBusy {
				return nil, errors.New("resource temporarily unavailable")
			}
			r.lockN++
			return func() { r.lockN-- }, nil
		},
		trial: func() bool { return r.trial },
		mountRO: func() (func(), error) {
			if r.roFail {
				return nil, os.ErrPermission
			}
			return func() {}, nil
		},
		root:  r.root,
		stdin: strings.NewReader(stdin),
		out:   &r.out, errw: &r.errw,
	})
	if r.held != 0 || r.lockN != 0 {
		r.t.Fatalf("after se-burn %v: chip opens held %d, helper.flock held %d", args, r.held, r.lockN)
	}
	var o burnOut
	if rc == 0 {
		if err := json.Unmarshal(r.out.Bytes(), &o); err != nil {
			r.t.Fatalf("stdout is not one JSON object: %q", r.out.String())
		}
	} else if r.out.Len() != 0 {
		r.t.Fatalf("a refused run printed on stdout: %q", r.out.String())
	}
	return rc, o
}

var burnSecret = strings.Repeat("5a", 31) + "c3"

func (r *burnRig) input(withSecret bool) string {
	sn := se608.Serial(r.chip.Config)
	s := "serial=" + hex.EncodeToString(sn[:]) + "\n"
	if withSecret {
		s += "secret=" + burnSecret + "\n"
	}
	return s
}

func writes(c *fakechip.Chip) int {
	n := 0
	for _, op := range c.Ops {
		if op == se608.OpWrite || op == se608.OpLock {
			n++
		}
	}
	return n
}

func certOf(t *testing.T, o seburn.Status) []byte {
	t.Helper()
	var k secert.Keys
	for _, f := range []struct {
		h   string
		dst []byte
	}{{o.Session, k.Session[:]}, {o.Identity, k.Identity[:]}, {o.ECDH, k.ECDH[:]}, {o.Serial, k.ChipSN[:]}} {
		b, err := hex.DecodeString(f.h)
		if err != nil || len(b) != len(f.dst) {
			t.Fatalf("status field %q", f.h)
		}
		copy(f.dst, b)
	}
	root, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	der, err := secert.Build(k, "T", []byte{1}, root)
	if err != nil {
		t.Fatal(err)
	}
	return der
}

// The whole burn through the command, on a new card: one step per run, the input only where the design says, the
// bundle at S3, the certificate last. Then the helper serves with the chip and writes node_id.
func TestSeBurnNewCardToServing(t *testing.T) {
	r := newBurnRig(t, fakechip.New())
	r.factory()
	if rc, o := r.run("", "status"); rc != 0 || o.State != seburn.S0 {
		t.Fatalf("status: rc %d %+v %s", rc, o, r.errw.String())
	}
	if rc, o := r.run(""); rc != 0 || o.State != seburn.S1 { // S0: stdin is not read
		t.Fatalf("S0 step: rc %d %+v %s", rc, o, r.errw.String())
	}
	if rc, _ := r.run(""); rc != 1 || !strings.Contains(r.errw.String(), "serial") {
		t.Fatalf("S1 without input: rc %d %s", rc, r.errw.String())
	}
	if rc, o := r.run(r.input(true)); rc != 0 || o.State != seburn.S2 {
		t.Fatalf("S1 step: rc %d %+v %s", rc, o, r.errw.String())
	}
	if rc, o := r.run("serial=000000000000000000\n"); rc != 0 || o.State != seburn.S3 { // S2: stdin is not read at all
		t.Fatalf("S2 step: rc %d %+v %s", rc, o, r.errw.String())
	}
	rc, o := r.run(r.input(true))
	if rc != 0 || o.State != seburn.S3 || len(o.Config) != 256 || len(o.Identity) != 128 {
		t.Fatalf("S3 step (bundle): rc %d %+v %s", rc, o, r.errw.String())
	}
	if strings.Contains(r.out.String()+r.errw.String(), burnSecret) {
		t.Fatal("the secret is in the command's output")
	}
	der := certOf(t, o.Status)
	r.out.Reset()
	if rc := seBurnCert(r, der); rc != 0 {
		t.Fatalf("cert: rc %d %s", rc, r.errw.String())
	}
	if rc, o := r.run("", "status"); rc != 0 || o.State != seburn.S4 {
		t.Fatalf("status after the certificate: %+v", o)
	}
	// R was not touched by the burn; the helper, started next, pairs the card with the chip
	if r.nodeID() != "" || r.rwMounts != 0 {
		t.Fatalf("se-burn wrote R: node_id %q, rw mounts %d", r.nodeID(), r.rwMounts)
	}
	r.served(ensureIdentitySE(r.deps()))
	if r.nodeID() != r.chipID() {
		t.Fatalf("node_id %q after the helper's start, chip %s", r.nodeID(), r.chipID())
	}
}

func seBurnCert(r *burnRig, der []byte) int {
	rc, _ := r.run(string(der), "cert")
	return rc
}

// T50 (negative 9): a helper that serves holds the chip lock — no mode of se-burn gets the chip. A helper working
// on the identity or on R holds helper.flock — the modes that change the chip are refused.
func TestSeBurnRefusesWhileServing(t *testing.T) {
	r := newBurnRig(t, fakechip.New())
	r.factory()
	r.chipBusy = true
	for _, args := range [][]string{{}, {"status"}, {"cert"}} {
		if rc, _ := r.run(r.input(true), args...); rc != 1 || !strings.Contains(r.errw.String(), "stop the helper") {
			t.Fatalf("se-burn %v with the chip lock held: rc %d %s", args, rc, r.errw.String())
		}
	}
	r.chipBusy, r.lockBusy = false, true
	for _, args := range [][]string{{}, {"cert"}} {
		if rc, _ := r.run(r.input(true), args...); rc != 1 || !strings.Contains(r.errw.String(), "helper.flock") {
			t.Fatalf("se-burn %v with helper.flock held: rc %d %s", args, rc, r.errw.String())
		}
	}
	if rc, o := r.run("", "status"); rc != 0 || o.State != seburn.S0 { // status reads only
		t.Fatalf("status with helper.flock held: rc %d", rc)
	}
	if writes(r.chip) != 0 || se608.ConfigLocked(r.chip.Config) {
		t.Fatal("the chip was written")
	}
}

// T51: a trial slot changes nothing on the chip.
func TestSeBurnRefusesOnTrial(t *testing.T) {
	r := newBurnRig(t, fakechip.New())
	r.factory()
	r.trial = true
	for _, args := range [][]string{{}, {"cert"}} {
		if rc, _ := r.run(r.input(true), args...); rc != 1 || !strings.Contains(r.errw.String(), "trial") {
			t.Fatalf("se-burn %v on a trial slot: rc %d %s", args, rc, r.errw.String())
		}
	}
	if writes(r.chip) != 0 {
		t.Fatal("the chip was written on a trial slot")
	}
	r.trial = false // control
	if rc, o := r.run(""); rc != 0 || o.State != seburn.S1 {
		t.Fatalf("control: rc %d %s", rc, r.errw.String())
	}
}

// T52: the burn steps run only on a new card.
func TestSeBurnNeedsNewCard(t *testing.T) {
	const other = "0123456789abcdef01"
	cases := map[string]func(r *burnRig){
		"claimed":                       func(r *burnRig) { r.claim(other) },
		"unclaimed with a node_id":      func(r *burnRig) { r.factory(); rstore.EnsureIdentity(r.root, other) },
		"unclaimed, empty node_id file": func(r *burnRig) { r.factory(); idFile(r, "") },
		"a file node's key set":         func(r *burnRig) { r.factory(); os.MkdirAll(filepath.Join(r.root, "v2", "identity", "file"), 0o700) },
		"factory reset in progress": func(r *burnRig) {
			r.factory()
			os.WriteFile(filepath.Join(r.root, "v2", "reset-progress"), []byte("x\n"), 0o600)
		},
		"no HEAD at all (a wiped p5)": func(r *burnRig) {},
		"R cannot be mounted":         func(r *burnRig) { r.factory(); r.roFail = true },
		"node_id is a symlink (hostile)": func(r *burnRig) {
			r.factory()
			os.MkdirAll(filepath.Join(r.root, "v2", "identity"), 0o700)
			os.Symlink("/etc/passwd", filepath.Join(r.root, "v2", "identity", "node_id"))
		},
	}
	for name, setup := range cases {
		r := newBurnRig(t, fakechip.New())
		setup(r)
		before := r.snapshot()
		if rc, _ := r.run(r.input(true)); rc != 1 {
			t.Fatalf("%s: se-burn ran (rc %d)", name, rc)
		}
		if writes(r.chip) != 0 || se608.ConfigLocked(r.chip.Config) || r.snapshot() != before {
			t.Fatalf("%s: the chip or R was written", name)
		}
		// in every later state too: a chip half burned on a card that is no longer new is not continued
		for _, s := range []string{seburn.S1, seburn.S2} {
			r2 := newBurnRig(t, chipIn(t, s))
			setup(r2)
			w := writes(r2.chip)
			if rc, _ := r2.run(r2.input(true)); rc != 1 || writes(r2.chip) != w {
				t.Fatalf("%s, chip in %s: se-burn ran (rc %d)", name, s, rc)
			}
		}
	}
}

func idFile(r *burnRig, content string) {
	os.MkdirAll(filepath.Join(r.root, "v2", "identity"), 0o700)
	os.WriteFile(filepath.Join(r.root, "v2", "identity", "node_id"), []byte(content), 0o600)
}

// chipIn returns a chip burned up to state want with the rig's secret.
func chipIn(t *testing.T, want string) *fakechip.Chip {
	t.Helper()
	chip := fakechip.New()
	dev := se608.NewBurn(chip)
	var sec [32]byte
	b, _ := hex.DecodeString(burnSecret)
	copy(sec[:], b)
	for i := 0; i < 4; i++ {
		st, err := seburn.Read(dev)
		if err != nil {
			t.Fatal(err)
		}
		if st.State == want {
			return chip
		}
		if st.State == seburn.S3 && want == seburn.S4 {
			if _, err := seburn.WriteCert(dev, certOf(t, st)); err != nil {
				t.Fatal(err)
			}
			return chip
		}
		if _, _, err := seburn.Step(dev, &seburn.Input{Serial: se608.Serial(chip.Config), Secret: &sec}); err != nil {
			t.Fatal(err)
		}
	}
	t.Fatalf("chip did not reach %s", want)
	return nil
}

// T53 (negative 9): the certificate. No matching certificate in slot 8 -> written, on any card (the repair of a
// claimed node too). A matching one -> replaced only on an unclaimed card.
func TestSeBurnCertGate(t *testing.T) {
	status := func(r *burnRig) seburn.Status {
		rc, o := r.run("", "status")
		if rc != 0 {
			t.Fatal(r.errw.String())
		}
		return o.Status
	}
	// S3, a claimed card (its certificate was damaged): repaired
	r := newBurnRig(t, chipIn(t, seburn.S3))
	r.claim("0123456789abcdef01")
	if rc := seBurnCert(r, certOf(t, status(r))); rc != 0 || status(r).State != seburn.S4 {
		t.Fatalf("repair on a claimed card: rc %d %s", rc, r.errw.String())
	}
	// S4, the same claimed card: the certificate the app pinned is not replaced
	slot8 := string(r.chip.Data[se608.SlotCert])
	if rc := seBurnCert(r, certOf(t, status(r))); rc != 1 || string(r.chip.Data[se608.SlotCert]) != slot8 {
		t.Fatalf("a matching certificate on a claimed card was replaced (rc %d)", rc)
	}
	// S4, R not readable: treated as claimed
	r.roFail = true
	if rc := seBurnCert(r, certOf(t, status(r))); rc != 1 || string(r.chip.Data[se608.SlotCert]) != slot8 {
		t.Fatalf("replaced with R unreadable (rc %d)", rc)
	}
	// S4, an unclaimed card: may be replaced (config §5.3)
	u := newBurnRig(t, chipIn(t, seburn.S4))
	u.factory()
	rstore.EnsureIdentity(u.root, u.chipID())
	old := string(u.chip.Data[se608.SlotCert])
	if rc := seBurnCert(u, certOf(t, status(u))); rc != 0 || string(u.chip.Data[se608.SlotCert]) == old || status(u).State != seburn.S4 {
		t.Fatalf("replacing on an unclaimed card: rc %d %s", rc, u.errw.String())
	}
	// never another chip's certificate, never before the keys exist
	foreign := certOf(t, status(newBurnRig(t, chipIn(t, seburn.S3))))
	old = string(u.chip.Data[se608.SlotCert])
	if rc := seBurnCert(u, foreign); rc != 1 || string(u.chip.Data[se608.SlotCert]) != old {
		t.Fatalf("another chip's certificate was written (rc %d)", rc)
	}
	e := newBurnRig(t, chipIn(t, seburn.S2))
	e.factory()
	if rc := seBurnCert(e, foreign); rc != 1 {
		t.Fatal("a certificate was accepted before the keys were locked")
	}
}

func TestSeBurnUsageAndInput(t *testing.T) {
	r := newBurnRig(t, chipIn(t, seburn.S1))
	r.factory()
	if rc, _ := r.run("", "erase"); rc != 2 {
		t.Fatalf("unknown mode: rc %d", rc)
	}
	if rc, _ := r.run("", "status", "x"); rc != 2 {
		t.Fatalf("extra argument: rc %d", rc)
	}
	w := writes(r.chip)
	for name, in := range map[string]string{
		"another serial": "serial=000000000000000000\nsecret=" + burnSecret + "\n",
		"short secret":   r.input(false) + "secret=abcd\n",
		"no serial":      "secret=" + burnSecret + "\n",
		"garbage":        "hello\n",
	} {
		if rc, _ := r.run(in); rc != 1 || writes(r.chip) != w {
			t.Fatalf("%s: rc %d, chip written %v", name, rc, writes(r.chip) != w)
		}
		if strings.Contains(r.errw.String(), burnSecret) {
			t.Fatalf("%s: the secret is in the refusal", name)
		}
	}
}

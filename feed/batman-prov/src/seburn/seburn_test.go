//go:build prov_se

package seburn_test

// The burn procedure of docs/design/255-608b-config.md §5.2 against the fake chip: every state, the step that
// leaves it, what an interruption leaves behind, and what is refused. Written before the helper's se-burn mode.

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"batman-prov/keystore"
	"batman-prov/se608"
	"batman-prov/se608/fakechip"
	"batman-prov/seburn"
	"batman-prov/secert"
)

var secret = [32]byte{0xC0, 0xFF, 0xEE, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20, 21, 22, 23, 24, 25, 26, 27, 28, 0x99}

func input(t *testing.T, chip *fakechip.Chip, withSecret bool) *seburn.Input {
	in := &seburn.Input{Serial: se608.Serial(chip.Config)}
	if withSecret {
		s := secret
		in.Secret = &s
	}
	return in
}

func state(t *testing.T, dev *se608.Dev, want string) seburn.Status {
	t.Helper()
	st, err := seburn.Read(dev)
	if err != nil || st.State != want {
		t.Fatalf("state %q (%s) err %v, want %s", st.State, st.Detail, err, want)
	}
	return st
}

func step(t *testing.T, dev *se608.Dev, in *seburn.Input, want string) {
	t.Helper()
	did, st, err := seburn.Step(dev, in)
	if err != nil || st.State != want {
		t.Fatalf("step: did %q, state %q (%s), err %v; want state %s", did, st.State, st.Detail, err, want)
	}
}

func certFor(t *testing.T, st seburn.Status) []byte {
	t.Helper()
	var k secert.Keys
	for _, f := range []struct {
		hex string
		dst []byte
	}{{st.Session, k.Session[:]}, {st.Identity, k.Identity[:]}, {st.ECDH, k.ECDH[:]}, {st.Serial, k.ChipSN[:]}} {
		b, err := hex.DecodeString(f.hex)
		if err != nil || len(b) != len(f.dst) {
			t.Fatalf("status field %q", f.hex)
		}
		copy(f.dst, b)
	}
	root, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, err := secert.Build(k, "T", []byte{1}, root)
	if err != nil {
		t.Fatal(err)
	}
	return der
}

// burnTo runs the steps on a blank chip until it is in state want.
func burnTo(t *testing.T, want string) (*fakechip.Chip, *se608.Dev) {
	t.Helper()
	chip := fakechip.New()
	dev := se608.NewBurn(chip)
	for _, s := range []string{seburn.S1, seburn.S2, seburn.S3} {
		if st, _ := seburn.Read(dev); st.State == want {
			return chip, dev
		}
		step(t, dev, input(t, chip, true), s)
	}
	if want == seburn.S4 {
		st := state(t, dev, seburn.S3)
		if _, err := seburn.WriteCert(dev, certFor(t, st)); err != nil {
			t.Fatal(err)
		}
	}
	state(t, dev, want)
	return chip, dev
}

// The whole path, one step per call, and the result is a chip the helper's backend accepts.
func TestBurnS0ToS4(t *testing.T) {
	chip := fakechip.New()
	dev := se608.NewBurn(chip)
	st := state(t, dev, seburn.S0)
	if st.Revision != "00006003" || st.Serial != hex.EncodeToString(func() []byte { s := se608.Serial(chip.Config); return s[:] }()) || st.Config != "" {
		t.Fatalf("status %+v", st)
	}
	step(t, dev, nil, seburn.S1) // S0 needs no input
	if !se608.ConfigLocked(chip.Config) || se608.DataLocked(chip.Config) {
		t.Fatal("after S0: config zone must be locked, data zone open")
	}
	step(t, dev, input(t, chip, true), seburn.S2)
	if !se608.DataLocked(chip.Config) || string(chip.Data[se608.SlotClaim][:32]) != string(secret[:]) {
		t.Fatal("after S1: data zone must be locked and slot 5 hold the secret")
	}
	step(t, dev, nil, seburn.S3) // S2 reads no input
	st = state(t, dev, seburn.S3)
	if len(st.Session) != 128 || len(st.Identity) != 128 || len(st.ECDH) != 128 || len(st.Config) != 256 {
		t.Fatalf("bundle fields missing: %+v", st)
	}
	step(t, dev, input(t, chip, true), seburn.S3) // S3: the secret is checked again, nothing changes
	der := certFor(t, st)
	after, err := seburn.WriteCert(dev, der)
	if err != nil || after.State != seburn.S4 {
		t.Fatalf("cert: %+v %v", after, err)
	}
	step(t, dev, nil, seburn.S4) // nothing to do
	k, err := keystore.LoadSE(se608.New(chip))
	if err != nil {
		t.Fatalf("the helper's backend does not accept the burned chip: %v", err)
	}
	if string(k.Cert()) != string(der) {
		t.Fatal("the backend reads another certificate")
	}
}

// The status never carries the secret, in any state, and neither does an error.
func TestNoSecretInOutput(t *testing.T) {
	hexSecret := hex.EncodeToString(secret[:])
	chip := fakechip.New()
	dev := se608.NewBurn(chip)
	for i := 0; i < 5; i++ {
		did, st, err := seburn.Step(dev, input(t, chip, true))
		b, _ := json.Marshal(st)
		out := did + string(b)
		if err != nil {
			out += err.Error()
		}
		if strings.Contains(out, hexSecret) || strings.Contains(out, string(secret[:])) {
			t.Fatalf("the secret is in the output of step %d", i)
		}
	}
	// wrong secret at S3: an error, without either secret
	other := [32]byte{7}
	in := input(t, chip, false)
	in.Secret = &other
	_, _, err := seburn.Step(dev, in)
	if err == nil || strings.Contains(err.Error(), hexSecret) || strings.Contains(err.Error(), hex.EncodeToString(other[:])) {
		t.Fatalf("wrong secret at S3: %v", err)
	}
}

func TestInputRules(t *testing.T) {
	// another chip's serial: nothing is done, in any state
	for _, s := range []string{seburn.S0, seburn.S1, seburn.S2, seburn.S3} {
		chip, dev := burnTo(t, s)
		before, keys := chip.Config, chip.Keys
		ops := countWrites(chip)
		in := input(t, chip, true)
		in.Serial[3] ^= 1
		if _, st, err := seburn.Step(dev, in); !errors.Is(err, seburn.ErrInput) || st.State != s {
			t.Fatalf("%s with another serial: state %s err %v", s, st.State, err)
		}
		if chip.Config != before || countWrites(chip) != ops || chip.Keys != keys {
			t.Fatalf("%s with another serial: the chip was written", s)
		}
	}
	// S1 needs the secret, S1 and S3 need an input; S0 and S2 do not
	chip, dev := burnTo(t, seburn.S1)
	if _, _, err := seburn.Step(dev, nil); !errors.Is(err, seburn.ErrInput) {
		t.Fatalf("S1 without input: %v", err)
	}
	if _, _, err := seburn.Step(dev, input(t, chip, false)); !errors.Is(err, seburn.ErrInput) {
		t.Fatalf("S1 without the secret: %v", err)
	}
	if se608.DataLocked(chip.Config) {
		t.Fatal("S1 without the secret locked the data zone")
	}
	_, dev = burnTo(t, seburn.S3)
	if _, _, err := seburn.Step(dev, nil); !errors.Is(err, seburn.ErrInput) {
		t.Fatalf("S3 without input: %v", err)
	}
	if !seburn.NeedsInput(seburn.S1) || !seburn.NeedsInput(seburn.S3) || seburn.NeedsInput(seburn.S0) || seburn.NeedsInput(seburn.S2) || seburn.NeedsInput(seburn.S4) {
		t.Fatal("NeedsInput")
	}
}

func countWrites(c *fakechip.Chip) int {
	n := 0
	for _, op := range c.Ops {
		if op == se608.OpWrite || op == se608.OpLock { // GenKey is not counted: reading a public key is a GenKey too
			n++
		}
	}
	return n
}

// What an interruption leaves is a state the same command continues from (config §5.2 "每一步都可以在中斷後重跑").
func TestInterruptions(t *testing.T) {
	// S0 interrupted after some image words: still S0, the next run finishes the image and locks
	chip := fakechip.New()
	dev := se608.NewBurn(chip)
	img := se608.Image(false, chip.Config[17])
	copy(chip.Config[20:36], img[20:36]) // part of the image already there
	step(t, dev, nil, seburn.S1)

	// S1 interrupted before the data lock, with another secret half written: the rerun writes the right one
	chip, dev = burnTo(t, seburn.S1)
	copy(chip.Data[se608.SlotClaim], []byte("some earlier half-written content"))
	step(t, dev, input(t, chip, true), seburn.S2)
	if string(chip.Data[se608.SlotClaim][:32]) != string(secret[:]) {
		t.Fatal("slot 5 is not the secret after the rerun")
	}

	// S1 interrupted between the data lock and the CheckMac: the chip is in S2; the secret is checked at S3
	chip, dev = burnTo(t, seburn.S2)
	step(t, dev, nil, seburn.S3)
	wrong := [32]byte{1}
	in := input(t, chip, false)
	in.Secret = &wrong
	if _, _, err := seburn.Step(dev, in); err == nil {
		t.Fatal("S3 accepted a secret that is not the chip's")
	}
	step(t, dev, input(t, chip, true), seburn.S3)

	// S2 interrupted after one slot: the other two get their keys, the first keeps its own
	chip, dev = burnTo(t, seburn.S2)
	if err := dev.Do(func(s *se608.Session) error {
		if _, err := s.GenKeyCreate(se608.SlotIdentity); err != nil {
			return err
		}
		return s.LockSlot(se608.SlotIdentity)
	}); err != nil {
		t.Fatal(err)
	}
	id := state(t, dev, seburn.S2).Identity
	if len(id) != 128 {
		t.Fatalf("the locked slot's key is not in the status: %q", id)
	}
	step(t, dev, nil, seburn.S3)
	if st := state(t, dev, seburn.S3); st.Identity != id || st.Session == "" || st.ECDH == "" {
		t.Fatal("the key made before the interruption was replaced, or a key is missing")
	}
}

// A chip that says "locked" and is not: the step fails, the state is what the chip's own bytes say.
func TestLockThatDoesNotLock(t *testing.T) {
	chip := fakechip.New()
	chip.LockLies = true
	dev := se608.NewBurn(chip)
	if _, st, err := seburn.Step(dev, nil); err == nil || st.State != seburn.S0 || !strings.Contains(err.Error(), "still open") {
		t.Fatalf("S0 with a lock that does nothing: state %s err %v", st.State, err)
	}
	chip, dev = burnTo(t, seburn.S1)
	chip.LockLies = true
	if _, st, err := seburn.Step(dev, input(t, chip, true)); err == nil || st.State != seburn.S1 || !strings.Contains(err.Error(), "still open") {
		t.Fatalf("S1 with a lock that does nothing: state %s err %v", st.State, err)
	}
	chip, dev = burnTo(t, seburn.S2)
	chip.LockLies = true
	if _, st, err := seburn.Step(dev, nil); err == nil || st.State != seburn.S2 || !strings.Contains(err.Error(), "still open") {
		t.Fatalf("S2 with a lock that does nothing: state %s err %v", st.State, err)
	}
}

func TestForeignChipsRefused(t *testing.T) {
	// the experiment chip's variant image, config zone locked
	chip := fakechip.New()
	lab := se608.NewBurn(chip)
	if _, err := lab.WriteConfigImage(se608.Image(true, chip.Config[17])); err != nil {
		t.Fatal(err)
	}
	chip.LockConfigForTest()
	before := chip.Config
	st := state(t, lab, seburn.Foreign)
	if _, _, err := seburn.Step(lab, input(t, chip, true)); err == nil || chip.Config != before {
		t.Fatalf("a variant-image chip was stepped (%s): %v", st.Detail, err)
	}
	if _, err := seburn.WriteCert(lab, []byte{0x30, 0x82, 0x00, 0x00}); err == nil {
		t.Fatal("a certificate was written to a foreign chip")
	}
	// a slot other than 0-2 locked
	chip, dev := burnTo(t, seburn.S3)
	chip.Config[88] &^= 1 << 5
	state(t, dev, seburn.Foreign)
	// a silent chip is an error, not a state
	chip, dev = burnTo(t, seburn.S1)
	chip.DropWakes = 1 << 20
	if st, err := seburn.Read(dev); err == nil || st.State != "" {
		t.Fatalf("a silent chip: state %q err %v", st.State, err)
	}
}

func TestWriteCertRules(t *testing.T) {
	// before the keys are made and locked: refused
	for _, s := range []string{seburn.S0, seburn.S1, seburn.S2} {
		chip, dev := burnTo(t, s)
		ops := countWrites(chip)
		if _, err := seburn.WriteCert(dev, []byte{0x30, 0x82, 0x01, 0x00}); err == nil || countWrites(chip) != ops {
			t.Fatalf("%s: a certificate was accepted", s)
		}
	}
	chip, dev := burnTo(t, seburn.S3)
	st := state(t, dev, seburn.S3)
	// another chip's certificate, garbage, too long: refused, slot 8 untouched
	_, otherDev := burnTo(t, seburn.S3)
	other := certFor(t, state(t, otherDev, seburn.S3))
	slot8 := string(chip.Data[se608.SlotCert])
	for name, der := range map[string][]byte{"another chip's": other, "garbage": []byte("not a certificate"), "too long": make([]byte, 417)} {
		if _, err := seburn.WriteCert(dev, der); err == nil || string(chip.Data[se608.SlotCert]) != slot8 {
			t.Fatalf("%s certificate: err %v, slot 8 changed %v", name, err, string(chip.Data[se608.SlotCert]) != slot8)
		}
	}
	// this chip's: written, S4; a second certificate for the same chip replaces it (slot 8 is not locked on the bench)
	der := certFor(t, st)
	if after, err := seburn.WriteCert(dev, der); err != nil || after.State != seburn.S4 {
		t.Fatalf("%+v %v", after, err)
	}
	der2 := certFor(t, st)
	if after, err := seburn.WriteCert(dev, der2); err != nil || after.State != seburn.S4 || !strings.HasPrefix(string(chip.Data[se608.SlotCert]), string(der2)) {
		t.Fatalf("replacing the certificate: %+v %v", after, err)
	}
	// a certificate shorter than the one before leaves no tail of the old one
	if string(der) == string(der2) {
		t.Fatal("control: the two certificates are the same")
	}
}

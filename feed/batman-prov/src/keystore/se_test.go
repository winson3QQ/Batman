//go:build prov_se

package keystore

// #255 chip backend slice 2 (docs/design/255-chip-backend.md §3.3 "已燒錄", §3.4; trace T26, T28, T32): the chip
// backend against the fake chip, burned the way config §5.2 says.

import (
	"bytes"
	"crypto/ecdh"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"math/big"
	"testing"

	"batman-prov/proto"
	"batman-prov/se608"
	"batman-prov/se608/fakechip"
	"batman-prov/secert"
)

var testSecret = [32]byte{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20, 21, 22, 23, 24, 25, 26, 27, 28, 29, 30, 31, 32}

func burnedSE(t *testing.T) (*SE, *fakechip.Chip, secert.Keys, []byte) {
	t.Helper()
	chip, keys, der, err := fakechip.NewProvisioned(testSecret)
	if err != nil {
		t.Fatal(err)
	}
	k, err := LoadSE(se608.New(chip))
	if err != nil {
		t.Fatalf("LoadSE on a burned chip: %v", err)
	}
	return k, chip, keys, der
}

func TestLoadSE(t *testing.T) {
	k, _, keys, der := burnedSE(t)
	pub65 := append([]byte{4}, keys.Identity[:]...)
	sum := sha256.Sum256(pub65)
	if k.DeviceID() != hex.EncodeToString(sum[:9]) || !bytes.Equal(k.SN(), sum[:9]) {
		t.Fatalf("id %s, want SHA-256(04 ‖ slot 1 key)[:9] = %x", k.DeviceID(), sum[:9])
	}
	if !bytes.Equal(k.Cert(), der) || !bytes.Equal(k.DACPub(), pub65) || !bytes.Equal(k.ECDHPub(), append([]byte{4}, keys.ECDH[:]...)) {
		t.Fatal("certificate or public keys are not the chip's")
	}
	if k.Backend() != "se" || k.ChipSN() != keys.ChipSN || bytes.Equal(k.SN(), keys.ChipSN[:]) {
		t.Fatalf("backend %q, chip serial %x, SN %x (SN is the node id, not the chip serial)", k.Backend(), k.ChipSN(), k.SN())
	}
}

// T28 and the rows "未燒錄": what LoadSE refuses, and as which error (the helper's log and retry depend on it).
func TestLoadSERefusals(t *testing.T) {
	load := func(c *fakechip.Chip) error { _, err := LoadSE(se608.New(c)); return err }
	t.Run("blank chip", func(t *testing.T) {
		if err := load(fakechip.New()); !errors.Is(err, ErrNotBurned) {
			t.Fatalf("%v", err)
		}
	})
	t.Run("keys made, no certificate (S3)", func(t *testing.T) {
		c, _, err := fakechip.NewBurned()
		if err != nil {
			t.Fatal(err)
		}
		if err := load(c); !errors.Is(err, ErrChipCert) {
			t.Fatalf("%v", err)
		}
	})
	t.Run("another chip's certificate", func(t *testing.T) {
		c, _, _, err := fakechip.NewProvisioned(testSecret)
		if err != nil {
			t.Fatal(err)
		}
		_, _, other, err := fakechip.NewProvisioned(testSecret)
		if err != nil {
			t.Fatal(err)
		}
		if err := fakechip.WriteCert(c, other); err != nil {
			t.Fatal(err)
		}
		if err := load(c); !errors.Is(err, ErrChipCert) {
			t.Fatalf("%v", err)
		}
	})
	t.Run("bytes after the certificate", func(t *testing.T) {
		c, _, der, err := fakechip.NewProvisioned(testSecret)
		if err != nil {
			t.Fatal(err)
		}
		b := make([]byte, se608.SlotSize[se608.SlotCert])
		copy(b, der)
		b[len(b)-1] = 0x01
		if err := se608.NewBurn(c).WriteSlot(se608.SlotCert, b); err != nil {
			t.Fatal(err)
		}
		if err := load(c); !errors.Is(err, ErrChipCert) {
			t.Fatalf("%v", err)
		}
	})
	t.Run("a key slot not locked", func(t *testing.T) {
		c, _, _, err := fakechip.NewProvisioned(testSecret)
		if err != nil {
			t.Fatal(err)
		}
		c.Config[88] |= 1 << se608.SlotECDH
		if err := load(c); !errors.Is(err, ErrNotBurned) {
			t.Fatalf("%v", err)
		}
	})
	t.Run("another configuration image", func(t *testing.T) {
		c, _, _, err := fakechip.NewProvisioned(testSecret)
		if err != nil {
			t.Fatal(err)
		}
		c.Config[20+2*se608.SlotClaim] ^= 0x80 // the claim slot's "secret" bit
		if err := load(c); !errors.Is(err, ErrNotBurned) {
			t.Fatalf("%v", err)
		}
	})
	t.Run("no answer", func(t *testing.T) {
		c, _, _, err := fakechip.NewProvisioned(testSecret)
		if err != nil {
			t.Fatal(err)
		}
		c.DropWakes = 1000
		if err := load(c); !errors.Is(err, ErrTransient) || errors.Is(err, ErrNotBurned) || errors.Is(err, ErrChipCert) {
			t.Fatalf("%v", err)
		}
	})
}

func claimResp(chal []byte, sn [9]byte) []byte {
	in, _ := proto.CheckMacInput(testSecret[:], chal, sn[:])
	s := sha256.Sum256(in)
	return s[:]
}

// T32: true / false are the chip's own answers; everything else is ErrTransient. One failed sequence is retried at
// once and is not a fault; two in a row call the fault hook once.
func TestCheckMacClassification(t *testing.T) {
	k, chip, keys, _ := burnedSE(t)
	faults := 0
	k.SetFaultHook(func() { faults++ })
	chal := bytes.Repeat([]byte{0xA5}, 32)
	good := claimResp(chal, keys.ChipSN)

	if ok, err := k.CheckMac(chal, good); !ok || err != nil {
		t.Fatalf("the right response: %v %v", ok, err)
	}
	bad := append([]byte(nil), good...)
	bad[0] ^= 1
	if ok, err := k.CheckMac(chal, bad); ok || err != nil {
		t.Fatalf("a wrong response: %v %v (want false, nil: the chip's own miscompare)", ok, err)
	}
	// the node id is NOT what the chip hashes: a response computed with it must fail
	var id [9]byte
	copy(id[:], k.SN())
	if ok, err := k.CheckMac(chal, claimResp(chal, id)); ok || err != nil {
		t.Fatalf("a response computed with the node id instead of the chip serial: %v %v", ok, err)
	}
	if ok, err := k.CheckMac(chal[:31], good); ok || err != nil {
		t.Fatalf("a short challenge: %v %v", ok, err)
	}
	if faults != 0 {
		t.Fatalf("%d faults before any chip fault", faults)
	}
	// one sequence without an answer (a wake is tried twice inside one sequence): retried, answered
	chip.DropWakes = 2
	if ok, err := k.CheckMac(chal, good); !ok || err != nil || faults != 0 {
		t.Fatalf("one lost sequence: %v %v, faults %d (want true after the retry, no fault)", ok, err, faults)
	}
	// the chip stays silent: not "wrong", an error, and one fault
	chip.DropWakes = 1000
	if ok, err := k.CheckMac(chal, good); ok || !errors.Is(err, ErrTransient) || faults != 1 {
		t.Fatalf("a silent chip: %v %v, faults %d", ok, err, faults)
	}
	// a damaged answer twice in a row is a fault too, never a miscompare
	chip.DropWakes = 0
	chip.CorruptNext = true
	if ok, err := k.CheckMac(chal, good); !ok || err != nil {
		t.Fatalf("one damaged answer: %v %v (want true after the retry)", ok, err)
	}
	// nothing is latched
	if ok, err := k.CheckMac(chal, good); !ok || err != nil || faults != 1 {
		t.Fatalf("after the faults: %v %v, faults %d", ok, err, faults)
	}
}

func TestSESignPurpose(t *testing.T) {
	k, chip, keys, _ := burnedSE(t)
	h := bytes.Repeat([]byte{0x5A}, 32)
	halfN := new(big.Int).Rsh(elliptic.P256().Params().N, 1)
	pub0 := append([]byte{4}, keys.Session[:]...)
	for i := 0; i < 16; i++ { // enough draws to meet a high s from the chip at least once
		sig, err := k.SignPurpose(PurposeSession, h)
		if err != nil {
			t.Fatal(err)
		}
		if !proto.VerifyES256(pub0, append([]byte(PurposeSession), h...), sig) {
			t.Fatal("the signature does not verify with the slot 0 key over label ‖ h")
		}
		if new(big.Int).SetBytes(sig[32:]).Cmp(halfN) > 0 {
			t.Fatal("high s")
		}
		if proto.VerifyES256(append([]byte{4}, keys.Identity[:]...), append([]byte(PurposeSession), h...), sig) {
			t.Fatal("signed by the identity key")
		}
	}
	ops := len(chip.Ops)
	for _, p := range []string{"batman-node-static-v1", PurposeECDH, PurposePeer, "", "batman-node-session-v2"} {
		if _, err := k.SignPurpose(p, h); err == nil || errors.Is(err, ErrTransient) {
			t.Fatalf("purpose %q: %v", p, err)
		}
	}
	for _, f := range [][][]byte{{}, {h[:31]}, {h, h}, {append(h, 0)}} {
		if _, err := k.SignPurpose(PurposeSession, f...); err == nil || errors.Is(err, ErrTransient) {
			t.Fatalf("fields %d: %v", len(f), err)
		}
	}
	if len(chip.Ops) != ops {
		t.Fatal("a refused purpose reached the chip")
	}
	chip.DropWakes = 1000
	if _, err := k.SignPurpose(PurposeSession, h); !errors.Is(err, ErrTransient) {
		t.Fatalf("a silent chip: %v", err)
	}
}

func TestSEECDH(t *testing.T) {
	k, chip, _, _ := burnedSE(t)
	peer, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	z, err := k.ECDH(peer.PublicKey().Bytes())
	if err != nil {
		t.Fatal(err)
	}
	mine, err := ecdh.P256().NewPublicKey(k.ECDHPub())
	if err != nil {
		t.Fatal(err)
	}
	want, _ := peer.ECDH(mine)
	if !bytes.Equal(z, want) {
		t.Fatal("the shared secret is not the one the peer computes with the slot 2 public key")
	}
	// a peer key that is not on the curve is a data error and never reaches the chip
	ops := len(chip.Ops)
	bad := peer.PublicKey().Bytes()
	bad[64] ^= 1
	if _, err := k.ECDH(bad); err == nil || errors.Is(err, ErrTransient) || len(chip.Ops) != ops {
		t.Fatalf("an off-curve peer key: %v, chip asked %v", err, len(chip.Ops) != ops)
	}
	chip.DropWakes = 1000
	if _, err := k.ECDH(peer.PublicKey().Bytes()); !errors.Is(err, ErrTransient) {
		t.Fatalf("a silent chip: %v", err)
	}
}

// Loading and using the backend sends the chip nothing that changes it (no Write, no Lock).
func TestSESendsNoWrites(t *testing.T) {
	chip, keys, _, err := fakechip.NewProvisioned(testSecret)
	if err != nil {
		t.Fatal(err)
	}
	burn := len(chip.Ops)
	k, err := LoadSE(se608.New(chip))
	if err != nil {
		t.Fatal(err)
	}
	chal := bytes.Repeat([]byte{1}, 32)
	if ok, err := k.CheckMac(chal, claimResp(chal, keys.ChipSN)); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if _, err := k.SignPurpose(PurposeSession, chal); err != nil {
		t.Fatal(err)
	}
	if len(chip.Ops) == burn {
		t.Fatal("no opcode recorded: the check would pass on nothing")
	}
	for _, op := range chip.Ops[burn:] {
		if op == se608.OpWrite || op == se608.OpLock {
			t.Fatalf("the backend sent opcode 0x%02x", op)
		}
	}
}

// #255 runtime apply (docs/design/255-radio-owner-design-v3.md §5.2 A3): the running helper reads the chip's identity
// key again — the id of the key the chip holds NOW, not the one read at start — with the usual one retry and the
// fault hook. Written before the code.
func TestSELiveID(t *testing.T) {
	k, chip, keys, _ := burnedSE(t)
	id, err := k.LiveID()
	want := secert.DeviceID(keys.Identity)
	if err != nil || id != hex.EncodeToString(want[:]) || id != k.DeviceID() {
		t.Fatalf("live id %q %v (device id %q)", id, err, k.DeviceID())
	}
	// the chip stops answering: one retry, then the fault hook and a transient error — never the id read at start
	faults := 0
	k.SetFaultHook(func() { faults++ })
	chip.DropWakes = 1000
	if id, err := k.LiveID(); err == nil || !errors.Is(err, ErrTransient) || id != "" || faults != 1 {
		t.Fatalf("a silent chip: id %q err %v faults %d", id, err, faults)
	}
	// another key in the identity slot (another chip on the bus): the live id is that key's, not the one in memory
	chip.DropWakes = 0
	other, _, _, err := fakechip.NewProvisioned([32]byte{9})
	if err != nil {
		t.Fatal(err)
	}
	chip.Keys[se608.SlotIdentity] = other.Keys[se608.SlotIdentity]
	if id, err := k.LiveID(); err != nil || id == k.DeviceID() || len(id) != 18 {
		t.Fatalf("after the identity key changed: %q %v", id, err)
	}
}

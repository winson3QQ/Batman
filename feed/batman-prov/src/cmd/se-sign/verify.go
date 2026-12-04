package main

// What the developer PC checks before the dev root signs a chip's keys (docs/design/255-608b-config.md §4 "燒錄後
// 讀回時的比對規則", §5.1, §5.4). The expected configuration is written out here from the table in §4, on purpose
// not through se608.Image (the burn's own code): two implementations must agree before anything is signed. A test
// holds them against each other.

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"strings"

	"batman-prov/secert"
)

// bundle is se-burn's status at S3: what the node reports about the chip.
type bundle struct {
	State    string `json:"state"`
	Revision string `json:"revision"`
	Serial   string `json:"serial"`
	Detail   string `json:"detail,omitempty"`
	Session  string `json:"pub0,omitempty"`
	Identity string `json:"pub1,omitempty"`
	ECDH     string `json:"pub2,omitempty"`
	Config   string `json:"config,omitempty"`
	Did      string `json:"did,omitempty"`
}

// expectedConfig is bytes 16..127 of a burned chip per §4, as (offset, value) for every byte that is compared.
// byte17 is the chip's own blank value (kept, §4). Not compared: 52-67 (counters), 84-85 (UserExtra), and 86-89,
// which have their own rule below.
func expectedConfig(byte17 byte) map[int]byte {
	m := map[int]byte{16: 0xC0, 17: byte17, 18: 0x00, 19: 0x00}
	slot := func(i int) (sc, kc uint16) {
		switch i {
		case 0:
			return 0x2081, 0x0073
		case 1:
			return 0x2082, 0x0073
		case 2:
			return 0x2084, 0x0073
		case 8:
			return 0x0F0F, 0x003C
		}
		return 0x8F9F, 0x001C // the claim slot 5 and every unused slot
	}
	for i := 0; i < 16; i++ {
		sc, kc := slot(i)
		m[20+2*i], m[21+2*i] = byte(sc), byte(sc>>8)
		m[96+2*i], m[97+2*i] = byte(kc), byte(kc>>8)
	}
	for i := 68; i <= 83; i++ {
		m[i] = 0x00
	}
	for i := 90; i <= 95; i++ {
		m[i] = 0x00
	}
	return m
}

func onCurve(xy [64]byte) bool {
	x, y := new(big.Int).SetBytes(xy[:32]), new(big.Int).SetBytes(xy[32:])
	if x.Sign() == 0 && y.Sign() == 0 {
		return false
	}
	_, err := (&ecdsa.PublicKey{Curve: elliptic.P256(), X: x, Y: y}).ECDH()
	return err == nil
}

// hexN decodes exactly len(dst) bytes of LOWER-CASE hex: one value has one spelling, so two records can be compared
// as text and a node cannot present another chip's key in another spelling (security review of slice 3, finding 1).
func hexN(s string, dst []byte) error {
	b, err := hex.DecodeString(s)
	if err != nil || len(b) != len(dst) || s != strings.ToLower(s) {
		return fmt.Errorf("want %d bytes of lower-case hex", len(dst))
	}
	copy(dst, b)
	return nil
}

// checkBundle applies §4's rules to what the node reported and returns the keys to certify. wantSerial is the
// serial of the burn record this bundle is signed under.
func checkBundle(b bundle, wantSerial string) (secert.Keys, error) {
	var k secert.Keys
	if b.State != "S3" && b.State != "S4" {
		return k, fmt.Errorf("the chip is in state %q: its keys are not all made and locked", b.State)
	}
	if b.Serial != wantSerial {
		return k, fmt.Errorf("the bundle is chip %s, the record is %s", b.Serial, wantSerial)
	}
	var cfg [128]byte
	if err := hexN(b.Config, cfg[:]); err != nil {
		return k, fmt.Errorf("config: %v", err)
	}
	if !bytes.Equal(cfg[4:8], []byte{0x00, 0x00, 0x60, 0x03}) {
		return k, fmt.Errorf("revision % x is not 00 00 60 03", cfg[4:8])
	}
	sn := append(append([]byte(nil), cfg[0:4]...), cfg[8:13]...)
	if hex.EncodeToString(sn) != wantSerial {
		return k, fmt.Errorf("the config zone's serial %x is not the record's %s", sn, wantSerial)
	}
	copy(k.ChipSN[:], sn)
	var bad []int
	for off, v := range expectedConfig(cfg[17]) {
		if cfg[off] != v {
			bad = append(bad, off)
		}
	}
	if len(bad) != 0 {
		return k, fmt.Errorf("configuration differs from the design's image at %d byte(s) (first: %d)", len(bad), minInt(bad))
	}
	switch {
	case cfg[86] != 0x00 || cfg[87] != 0x00:
		return k, errors.New("the config zone or the data zone is not locked (bytes 86-87)")
	case cfg[88] != 0xF8 || cfg[89] != 0xFF:
		return k, fmt.Errorf("slot locks are %02x %02x, want f8 ff (slots 0-2 locked, no other)", cfg[88], cfg[89])
	}
	for _, f := range []struct {
		name string
		h    string
		dst  *[64]byte
	}{{"slot 0", b.Session, &k.Session}, {"slot 1", b.Identity, &k.Identity}, {"slot 2", b.ECDH, &k.ECDH}} {
		if err := hexN(f.h, f.dst[:]); err != nil {
			return k, fmt.Errorf("public key of %s: %v", f.name, err)
		}
		if !onCurve(*f.dst) {
			return k, fmt.Errorf("public key of %s is not a point on P-256", f.name)
		}
	}
	if k.Session == k.Identity || k.Session == k.ECDH || k.Identity == k.ECDH {
		return k, errors.New("two slots report the same public key")
	}
	return k, nil
}

func minInt(a []int) int {
	m := a[0]
	for _, v := range a {
		if v < m {
			m = v
		}
	}
	return m
}

// parsePub reads a SEC1 uncompressed P-256 public key.
func parsePub(b []byte) (*ecdsa.PublicKey, error) {
	return ecdsa.ParseUncompressedPublicKey(elliptic.P256(), b)
}

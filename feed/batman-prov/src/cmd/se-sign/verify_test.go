package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/hex"
	"strings"
	"testing"

	"batman-prov/se608"
)

// The developer PC's table of the design's configuration (§4) and the burn code's image are two implementations:
// they must agree on every byte the PC compares, for every blank value of byte 17.
func TestExpectedConfigAgreesWithTheBurnImage(t *testing.T) {
	for _, b17 := range []byte{0x00, 0x01, 0xA5} {
		img := se608.Image(false, b17)
		exp := expectedConfig(b17)
		if len(exp) != 4+32+16+6+32 {
			t.Fatalf("the table compares %d bytes, want 90 (16-51, 68-83, 90-127)", len(exp))
		}
		for off, v := range exp {
			if img[off] != v {
				t.Fatalf("byte17=%02x: offset %d: the table says %02x, the burn image %02x", b17, off, v, img[off])
			}
		}
	}
	// control: the experiment chip's variant image is not the design's
	v := se608.Image(true, 0)
	same := true
	for off, b := range expectedConfig(0) {
		if v[off] != b {
			same = false
		}
	}
	if same {
		t.Fatal("the variant image passes as the final one")
	}
}

func goodBundle(t *testing.T) (bundle, string) {
	t.Helper()
	cfg := se608.Image(false, 0)
	copy(cfg[0:4], []byte{0x01, 0x23, 0xAA, 0xBB})
	copy(cfg[4:8], []byte{0x00, 0x00, 0x60, 0x03})
	copy(cfg[8:13], []byte{0xCC, 0xDD, 0xEE, 0x11, 0xEE})
	cfg[86], cfg[87], cfg[88], cfg[89] = 0, 0, 0xF8, 0xFF
	serial := "0123aabbccddee11ee"
	pub := func() string {
		k, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		b, _ := k.PublicKey.Bytes()
		return hex.EncodeToString(b[1:])
	}
	return bundle{State: "S3", Serial: serial, Revision: "00006003", Config: hex.EncodeToString(cfg[:]), Session: pub(), Identity: pub(), ECDH: pub()}, serial
}

func TestCheckBundle(t *testing.T) {
	b, serial := goodBundle(t)
	if _, err := checkBundle(b, serial); err != nil {
		t.Fatalf("a good bundle: %v", err)
	}
	cfgMod := func(f func(c []byte)) func(*bundle) {
		return func(b *bundle) {
			c, _ := hex.DecodeString(b.Config)
			f(c)
			b.Config = hex.EncodeToString(c)
		}
	}
	for name, mod := range map[string]func(*bundle){
		"state S2":                         func(b *bundle) { b.State = "S2" },
		"another chip's serial":            func(b *bundle) { b.Serial = strings.Repeat("0", 18) },
		"config zone names another serial": cfgMod(func(c []byte) { c[2] ^= 1 }),
		"another revision":                 cfgMod(func(c []byte) { c[7] = 0x02 }),
		"config zone not locked":           cfgMod(func(c []byte) { c[87] = 0x55 }),
		"data zone not locked":             cfgMod(func(c []byte) { c[86] = 0x55 }),
		"a key slot not locked":            cfgMod(func(c []byte) { c[88] = 0xFA }),
		"another slot locked":              cfgMod(func(c []byte) { c[88] = 0xD8 }),
		"slot 1 allows external signing":   cfgMod(func(c []byte) { c[22] ^= 0x01 }),
		"claim slot readable":              cfgMod(func(c []byte) { c[30] &^= 0x80 }),
		"ChipOptions changed":              cfgMod(func(c []byte) { c[90] = 0x08 }),
		"a KeyConfig changed":              cfgMod(func(c []byte) { c[96] ^= 0x10 }),
		"I2C address changed":              cfgMod(func(c []byte) { c[16] = 0xC2 }),
		"short config":                     func(b *bundle) { b.Config = b.Config[:200] },
		"key not on the curve":             func(b *bundle) { b.Session = strings.Repeat("11", 64) },
		"key missing":                      func(b *bundle) { b.ECDH = "" },
		"a key in upper-case hex":          func(b *bundle) { b.Identity = strings.ToUpper(b.Identity) },
		"the config in upper-case hex":     func(b *bundle) { b.Config = strings.ToUpper(b.Config) },
		"two slots with one key":           func(b *bundle) { b.ECDH = b.Session },
		"identity key = session key":       func(b *bundle) { b.Identity = b.Session },
	} {
		bb := b
		mod(&bb)
		if _, err := checkBundle(bb, serial); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	// not compared, on purpose (§4): the counters and bytes 84-85
	bb := b
	cfgMod(func(c []byte) { c[52], c[60], c[84], c[85] = 9, 9, 9, 9 })(&bb)
	if _, err := checkBundle(bb, serial); err != nil {
		t.Fatalf("counters / UserExtra must not matter: %v", err)
	}
}

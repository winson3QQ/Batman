//go:build prov_se

package keystore

// The secure-element backend (#255 chip backend slice 2; docs/design/255-chip-backend.md §3.1, §3.3, §3.4 and
// 255-608b-impl.md §2.1): the keys are in the 608B, the card holds none. LoadSE reads the public values once; a
// signature, an ECDH and a claim check are asked of the chip each time. Only chip builds carry this file.

import (
	"crypto/ecdh"
	"crypto/elliptic"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"

	"batman-prov/proto"
	"batman-prov/se608"
	"batman-prov/secert"
)

// PurposeSession is the one purpose the chip's session key signs: label ‖ h, h being the 32-byte handshake hash
// (impl §2.1; the verb that asks for it comes with the protocol change, chip PR 3).
const PurposeSession = "batman-node-session-v1"

var (
	// ErrNotBurned: the chip answered and is not a chip burned for this design (blank, half burned, another image).
	ErrNotBurned = errors.New("keystore: the chip is not burned")
	// ErrChipCert: the chip is burned up to its keys but slot 8 holds no certificate that matches it.
	ErrChipCert = errors.New("keystore: the certificate in slot 8 does not match the chip (repair: se-burn cert)")
)

// chipRevision is the 608B's (config §5.2: anything else is not this design's chip).
var chipRevision = [4]byte{0x00, 0x00, 0x60, 0x03}

// SE is the chip-backed Identity.
type SE struct {
	dev   *se608.Dev
	keys  secert.Keys
	id    [9]byte
	cert  []byte
	fault func()
}

var _ Identity = (*SE)(nil)

// LoadSE reads a burned chip (config §5.2 state S4): both zones locked, the final configuration image, key slots
// 0-2 locked, and in slot 8 a certificate whose structure matches the chip (subject key = slot 1, the extension
// names slot 0, slot 2 and the serial; the dev root's signature is the app's to check, config §2). A chip that does
// not answer gives ErrTransient, one that is not burned ErrNotBurned, one whose certificate is missing or wrong
// ErrChipCert.
func LoadSE(dev *se608.Dev) (*SE, error) {
	lost := func(what string, err error) error { return fmt.Errorf("%w: %s: %v", ErrTransient, what, err) }
	var rev [4]byte
	if err := dev.Do(func(s *se608.Session) (e error) { rev, e = s.Revision(); return e }); err != nil {
		return nil, lost("revision", err)
	}
	if rev != chipRevision {
		return nil, fmt.Errorf("%w: revision % x", ErrNotBurned, rev)
	}
	cfg, err := dev.ReadConfig()
	if err != nil {
		return nil, lost("configuration", err)
	}
	switch {
	case !se608.ConfigLocked(cfg):
		return nil, fmt.Errorf("%w: configuration zone not locked", ErrNotBurned)
	case !se608.DataLocked(cfg):
		return nil, fmt.Errorf("%w: data zone not locked", ErrNotBurned)
	}
	k := &SE{dev: dev}
	k.keys.ChipSN = se608.Serial(cfg)
	slots := []struct {
		slot int
		dst  *[64]byte
	}{{se608.SlotSession, &k.keys.Session}, {se608.SlotIdentity, &k.keys.Identity}, {se608.SlotECDH, &k.keys.ECDH}}
	for _, sl := range slots {
		if !se608.SlotLocked(cfg, sl.slot) {
			return nil, fmt.Errorf("%w: key slot %d not locked", ErrNotBurned, sl.slot)
		}
	}
	// the post-burn rule for the configuration: the final image, with the slot-lock bits (bytes 88-89) of the three
	// key slots cleared and of no other slot
	want := se608.Image(false, cfg[17])
	want[88], want[89] = 0xF8, 0xFF
	if bad := se608.DiffImage(cfg, want); len(bad) != 0 {
		return nil, fmt.Errorf("%w: the configuration is not this design's burned image (bytes %v differ)", ErrNotBurned, bad)
	}
	for _, sl := range slots {
		slot, dst := sl.slot, sl.dst
		if err := dev.Do(func(s *se608.Session) (e error) { *dst, e = s.PubKey(slot); return e }); err != nil {
			if se608.IsTransport(err) {
				return nil, lost(fmt.Sprintf("public key of slot %d", slot), err)
			}
			return nil, fmt.Errorf("%w: public key of slot %d: %v", ErrNotBurned, slot, err)
		}
	}
	raw, err := dev.ReadSlot(se608.SlotCert)
	if err != nil {
		return nil, lost("slot 8", err)
	}
	der, err := cutDER(raw)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrChipCert, err)
	}
	if err := secert.Matches(der, k.keys); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrChipCert, err)
	}
	k.cert = der
	k.id = secert.DeviceID(k.keys.Identity)
	return k, nil
}

// cutDER returns the certificate at the start of slot 8: one DER SEQUENCE in the long form with a two-byte length
// (a certificate of this profile is always 256 bytes or more), followed by zeros only.
func cutDER(raw []byte) ([]byte, error) {
	if len(raw) < 4 || raw[0] != 0x30 || raw[1] != 0x82 {
		return nil, errors.New("slot 8 holds no certificate")
	}
	n := 4 + int(raw[2])<<8 + int(raw[3])
	if n > len(raw) {
		return nil, errors.New("the certificate in slot 8 is cut short")
	}
	for _, b := range raw[n:] {
		if b != 0 {
			return nil, errors.New("slot 8 has bytes after the certificate")
		}
	}
	return append([]byte(nil), raw[:n]...), nil
}

// SetFaultHook sets what is called when a chip operation failed and its one immediate retry failed too (§3.4: the
// helper then drops provd-stable for this boot).
func (k *SE) SetFaultHook(f func()) { k.fault = f }

// chip runs one chip operation. A failure is retried once at once; a second failure calls the fault hook and comes
// back as ErrTransient. Nothing is latched: the next request tries the chip again (§3.4).
func (k *SE) chip(what string, fn func() error) error {
	err := fn()
	if err == nil {
		return nil
	}
	if err = fn(); err == nil {
		return nil
	}
	if k.fault != nil {
		k.fault()
	}
	return fmt.Errorf("%w: %s: %v", ErrTransient, what, err)
}

// SN is the node id's 9 bytes (not the chip serial: impl §2.1).
func (k *SE) SN() []byte { return append([]byte(nil), k.id[:]...) }

func (k *SE) DeviceID() string { return hex.EncodeToString(k.id[:]) }

func (k *SE) Cert() []byte { return append([]byte(nil), k.cert...) }

// ChipSN is the chip's serial, the one the chip itself puts into the claim check (it is in the certificate).
func (k *SE) ChipSN() [9]byte { return k.keys.ChipSN }

func sec1(xy [64]byte) []byte { return append([]byte{0x04}, xy[:]...) }

// DACPub is the slot 1 public key, SEC1 uncompressed.
func (k *SE) DACPub() []byte { return sec1(k.keys.Identity) }

// ECDHPub is the slot 2 public key, SEC1 uncompressed.
func (k *SE) ECDHPub() []byte { return sec1(k.keys.ECDH) }

func (k *SE) Backend() string { return "se" }

// ECDH is the x-coordinate shared secret of slot 2 and peerPub65. A peer key that is not a point on the curve is
// refused here, before the chip is asked, so every error from the chip is a chip fault (ErrTransient).
func (k *SE) ECDH(peerPub65 []byte) ([]byte, error) {
	if _, err := ecdh.P256().NewPublicKey(peerPub65); err != nil {
		return nil, err
	}
	var peer [64]byte
	copy(peer[:], peerPub65[1:])
	var z [32]byte
	err := k.chip("ECDH", func() error {
		return k.dev.Do(func(s *se608.Session) (e error) { z, e = s.ECDH(se608.SlotECDH, peer); return e })
	})
	if err != nil {
		return nil, err
	}
	return z[:], nil
}

// CheckMac asks the chip to compare response with its claim secret, clientChal and its own serial. false with a nil
// error is the chip's own "does not match" (status 0x01) or an input of the wrong size; any other failure is a chip
// fault (ErrTransient), which lets nothing through and must not be counted as a wrong response (§3.4).
func (k *SE) CheckMac(clientChal, response []byte) (bool, error) {
	if len(clientChal) != 32 || len(response) != 32 {
		return false, nil
	}
	var chal, resp [32]byte
	copy(chal[:], clientChal)
	copy(resp[:], response)
	ok := false
	err := k.chip("CheckMac", func() error {
		return k.dev.Do(func(s *se608.Session) (e error) {
			ok, e = s.CheckMac(se608.SlotClaim, chal, resp, proto.OtherData)
			return e
		})
	})
	if err != nil {
		return false, err
	}
	return ok, nil
}

var (
	p256N     = elliptic.P256().Params().N
	p256HalfN = new(big.Int).Rsh(p256N, 1)
)

// SignPurpose signs PurposeSession ‖ h (h exactly 32 bytes) with the session key in slot 0 and refuses every other
// purpose: the file backend's purposes are signed by keys this backend does not have (impl §2.1). The signature is
// r ‖ s with a low s, as the file backend's.
func (k *SE) SignPurpose(purpose string, fields ...[]byte) ([]byte, error) {
	if purpose != PurposeSession {
		return nil, fmt.Errorf("keystore: purpose %q is not signable by the chip backend", purpose)
	}
	if len(fields) != 1 || len(fields[0]) != 32 {
		return nil, errors.New("keystore: session wants h(32)")
	}
	digest := sha256.Sum256(append([]byte(purpose), fields[0]...))
	var sig [64]byte
	err := k.chip("Sign", func() (e error) { sig, e = k.dev.SignDigest(se608.SlotSession, digest); return e })
	if err != nil {
		return nil, err
	}
	if s := new(big.Int).SetBytes(sig[32:]); s.Cmp(p256HalfN) > 0 {
		s.Sub(p256N, s).FillBytes(sig[32:])
	}
	return sig[:], nil
}

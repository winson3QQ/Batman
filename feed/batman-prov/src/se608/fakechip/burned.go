package fakechip

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"errors"

	"batman-prov/se608"
	"batman-prov/secert"
)

// NewBurned returns a chip after the burn steps of docs/design/255-608b-config.md §5.2 up to S2: the final image,
// both zones locked (every slot written as zeros, OTP zeros), keys generated in slots 0-2 and each slot locked. It
// returns the three public keys. Slot 8 holds no certificate yet (S3). For tests outside the se608 package.
func NewBurned() (*Chip, [3][64]byte, error) { return newBurned(nil) }

// newBurned: claimSecret (32 bytes, or nil for zeros) goes into slot 5 before the data lock.
func newBurned(claimSecret []byte) (*Chip, [3][64]byte, error) {
	var pub [3][64]byte
	chip := New()
	d := se608.NewBurn(chip)
	if _, err := d.WriteConfigImage(se608.Image(false, chip.Config[17])); err != nil {
		return nil, pub, err
	}
	cfg, err := d.ReadConfig()
	if err != nil {
		return nil, pub, err
	}
	if err := d.Do(func(s *se608.Session) error { return s.LockConfig(se608.ConfigCRC(cfg)) }); err != nil {
		return nil, pub, err
	}
	var data [16][]byte
	for i := range data {
		data[i] = make([]byte, se608.SlotSize[i])
		if i == se608.SlotClaim {
			copy(data[i], claimSecret)
		}
		if se608.SlotIsPrivate(cfg, i) {
			continue
		}
		if err := d.WriteSlot(i, data[i]); err != nil {
			return nil, pub, err
		}
	}
	var otp [se608.OTPLen]byte
	if err := d.Do(func(s *se608.Session) error {
		if err := s.Write(se608.ZoneOTP, 0, otp[:32]); err != nil {
			return err
		}
		return s.Write(se608.ZoneOTP, 1<<3, otp[32:])
	}); err != nil {
		return nil, pub, err
	}
	crc, err := se608.DataCRC(cfg, data, otp)
	if err != nil {
		return nil, pub, err
	}
	if err := d.Do(func(s *se608.Session) error { return s.LockData(crc) }); err != nil {
		return nil, pub, err
	}
	for slot := 0; slot < 3; slot++ {
		if err := d.Do(func(s *se608.Session) (err error) {
			if pub[slot], err = s.GenKeyCreate(slot); err != nil {
				return err
			}
			return s.LockSlot(slot)
		}); err != nil {
			return nil, pub, err
		}
	}
	return chip, pub, nil
}

// NewProvisioned returns a completely burned chip (config §5.2 S4): NewBurned's chip with secret as the claim secret
// in slot 5 and, in slot 8, the certificate for its three keys and serial, issued by a throwaway root. It returns
// what the certificate binds and the certificate's DER.
func NewProvisioned(secret [32]byte) (*Chip, secert.Keys, []byte, error) {
	var k secert.Keys
	chip, pub, err := newBurned(secret[:])
	if err != nil {
		return nil, k, nil, err
	}
	k = secert.Keys{Session: pub[se608.SlotSession], Identity: pub[se608.SlotIdentity], ECDH: pub[se608.SlotECDH], ChipSN: se608.Serial(chip.Config)}
	root, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, k, nil, err
	}
	der, err := secert.Build(k, "T", []byte{0x01}, root)
	if err != nil {
		return nil, k, nil, err
	}
	if err := WriteCert(chip, der); err != nil {
		return nil, k, nil, err
	}
	return chip, k, der, nil
}

// WriteCert writes der, padded with zeros, into slot 8 (what `se-burn cert` does).
func WriteCert(chip *Chip, der []byte) error {
	if len(der) > se608.SlotSize[se608.SlotCert] {
		return errors.New("fakechip: certificate longer than slot 8")
	}
	b := make([]byte, se608.SlotSize[se608.SlotCert])
	copy(b, der)
	return se608.NewBurn(chip).WriteSlot(se608.SlotCert, b)
}

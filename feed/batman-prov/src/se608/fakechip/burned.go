package fakechip

import "batman-prov/se608"

// NewBurned returns a chip after the burn steps of docs/design/255-608b-config.md §5.2 up to S2: the final image,
// both zones locked (every slot written as zeros, OTP zeros), keys generated in slots 0-2 and each slot locked. It
// returns the three public keys. Slot 8 holds no certificate yet (S3). For tests outside the se608 package.
func NewBurned() (*Chip, [3][64]byte, error) {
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

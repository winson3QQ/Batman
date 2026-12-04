//go:build prov_se

// Package seburn is the burn procedure of a bench 608B (docs/design/255-608b-config.md §5.2): it reads which of the
// states S0..S4 a chip is in and performs exactly one step from there, so an interrupted burn is continued by
// running the same command again. Every step that locks something is irreversible. The package talks to the chip
// only; who may run it and on which card is the caller's gate (docs/design/255-chip-backend.md §3.5). Chip builds
// only.
package seburn

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"

	"batman-prov/proto"
	"batman-prov/se608"
	"batman-prov/secert"
)

// States (config §5.2).
const (
	S0      = "S0"      // config zone not locked
	S1      = "S1"      // config locked, data zone not
	S2      = "S2"      // both zones locked, a key slot 0-2 not locked
	S3      = "S3"      // keys made and locked, no matching certificate in slot 8
	S4      = "S4"      // burned
	Foreign = "foreign" // not a chip of this design: refused
)

var chipRevision = [4]byte{0x00, 0x00, 0x60, 0x03}

// Status is what `se-burn status` prints. It never holds a secret.
type Status struct {
	State    string `json:"state"`
	Revision string `json:"revision"`
	Serial   string `json:"serial"`
	Detail   string `json:"detail,omitempty"`
	// the public keys (X ‖ Y, hex) of the key slots that are locked
	Session  string `json:"pub0,omitempty"`
	Identity string `json:"pub1,omitempty"`
	ECDH     string `json:"pub2,omitempty"`
	// Config is the raw config zone (128 bytes, hex): with the serial and the three keys it is the bundle the
	// developer PC checks before it signs (config §5.1). Present from S3 on.
	Config string `json:"config,omitempty"`
}

type chip struct {
	st   Status
	cfg  [se608.ConfigLen]byte
	keys secert.Keys
}

// Read tells the chip's state. It sends nothing that changes the chip.
func Read(dev *se608.Dev) (Status, error) {
	c, err := read(dev)
	return c.st, err
}

func read(dev *se608.Dev) (chip, error) {
	var c chip
	var rev [4]byte
	if err := dev.Do(func(s *se608.Session) (e error) { rev, e = s.Revision(); return e }); err != nil {
		return c, err
	}
	cfg, err := dev.ReadConfig()
	if err != nil {
		return c, err
	}
	c.cfg = cfg
	sn := se608.Serial(cfg)
	c.keys.ChipSN = sn
	c.st = Status{Revision: hex.EncodeToString(rev[:]), Serial: hex.EncodeToString(sn[:])}
	foreign := func(why string) (chip, error) { c.st.State, c.st.Detail = Foreign, why; return c, nil }
	if rev != chipRevision {
		return foreign("revision is not 00006003")
	}
	if !se608.ConfigLocked(cfg) {
		if se608.DataLocked(cfg) {
			return foreign("data zone locked with the config zone open")
		}
		c.st.State = S0
		return c, nil
	}
	// a locked config zone must be the final image; of the slot-lock bits only those of slots 0-2 may be cleared
	want := se608.Image(false, cfg[17])
	want[88], want[89] = cfg[88], cfg[89]
	if bad := se608.DiffImage(cfg, want); len(bad) != 0 {
		return foreign(fmt.Sprintf("locked configuration is not this design's image (bytes %v)", bad))
	}
	if cfg[88]|0x07 != 0xFF || cfg[89] != 0xFF {
		return foreign("a slot other than 0-2 is locked")
	}
	if !se608.DataLocked(cfg) {
		c.st.State = S1
		return c, nil
	}
	slots := []struct {
		slot int
		xy   *[64]byte
		out  *string
	}{{se608.SlotSession, &c.keys.Session, &c.st.Session}, {se608.SlotIdentity, &c.keys.Identity, &c.st.Identity}, {se608.SlotECDH, &c.keys.ECDH, &c.st.ECDH}}
	open := 0
	for _, sl := range slots {
		if !se608.SlotLocked(cfg, sl.slot) {
			open++
			continue
		}
		slot, xy := sl.slot, sl.xy
		if err := dev.Do(func(s *se608.Session) (e error) { *xy, e = s.PubKey(slot); return e }); err != nil {
			return c, fmt.Errorf("public key of slot %d: %w", slot, err)
		}
		*sl.out = hex.EncodeToString(xy[:])
	}
	if open > 0 {
		c.st.State = S2
		return c, nil
	}
	c.st.Config = hex.EncodeToString(cfg[:])
	raw, err := dev.ReadSlot(se608.SlotCert)
	if err != nil {
		return c, fmt.Errorf("slot 8: %w", err)
	}
	c.st.State = S3
	der, err := secert.Cut(raw)
	if err != nil {
		c.st.Detail = err.Error()
		return c, nil
	}
	if err := secert.Matches(der, c.keys); err != nil {
		c.st.Detail = err.Error()
		return c, nil
	}
	c.st.State = S4
	return c, nil
}

// Input is what the developer PC hands over on stdin: the serial it expects and, where the step needs it, the claim
// secret of its burn record.
type Input struct {
	Serial [9]byte
	Secret *[32]byte
}

// ErrInput: the step needs the developer PC's input and did not get it, or the chip is not the one it names.
var ErrInput = errors.New("seburn: input")

// NeedsInput reports whether Step reads an Input in this state (config §5.2: S1 and S3; nowhere else).
func NeedsInput(state string) bool { return state == S1 || state == S3 }

// Step performs the one step that follows the chip's state and returns what it did and the state after it.
//
//	S0: write the configuration image, read it back, lock the config zone             (irreversible)
//	S1: write the claim secret, zeros to every other slot and the OTP, lock the data zone, check the secret
//	    with CheckMac                                                                  (irreversible)
//	S2: for every key slot 0-2 still open: make a key, lock the slot                   (irreversible)
//	S3: nothing on the chip (with a secret in the input: CheckMac once more); the caller prints the bundle
//	S4: nothing
func Step(dev *se608.Dev, in *Input) (did string, after Status, err error) {
	c, err := read(dev)
	if err != nil {
		return "", c.st, err
	}
	if in != nil && in.Serial != c.keys.ChipSN {
		return "", c.st, fmt.Errorf("%w: this chip is %s, the input names %x: nothing done", ErrInput, c.st.Serial, in.Serial)
	}
	if NeedsInput(c.st.State) && in == nil {
		return "", c.st, fmt.Errorf("%w: state %s needs the expected serial on stdin", ErrInput, c.st.State)
	}
	switch c.st.State {
	case S0:
		err = lockConfig(dev, c.cfg)
		did = "configuration image written and config zone locked"
	case S1:
		if in.Secret == nil {
			return "", c.st, fmt.Errorf("%w: state S1 needs the claim secret", ErrInput)
		}
		err = lockData(dev, c.cfg, *in.Secret)
		did = "claim secret written, data zone locked, secret checked"
	case S2:
		err = makeKeys(dev, c.cfg)
		did = "keys made and their slots locked"
	case S3:
		did = "nothing (the bundle is ready to be signed)"
		if in.Secret != nil {
			err = checkSecret(dev, c.keys.ChipSN, *in.Secret)
			did = "claim secret checked (the bundle is ready to be signed)"
		}
	case S4:
		did = "nothing (burned)"
	default:
		return "", c.st, fmt.Errorf("seburn: not a chip of this design (%s): refused", c.st.Detail)
	}
	if err != nil {
		st, _ := Read(dev)
		return "", st, err
	}
	after, err = Read(dev)
	return did, after, err
}

func lockConfig(dev *se608.Dev, cfg [se608.ConfigLen]byte) error {
	img := se608.Image(false, cfg[17])
	if _, err := dev.WriteConfigImage(img); err != nil {
		return fmt.Errorf("writing the configuration image: %w", err)
	}
	got, err := dev.ReadConfig()
	if err != nil {
		return err
	}
	if bad := se608.DiffImage(got, img); len(bad) != 0 {
		return fmt.Errorf("seburn: the configuration read back differs from the image at bytes %v: not locked", bad)
	}
	if err := dev.Do(func(s *se608.Session) error { return s.LockConfig(se608.ConfigCRC(got)) }); err != nil {
		return fmt.Errorf("locking the config zone: %w", err)
	}
	if got, err = dev.ReadConfig(); err != nil {
		return err
	}
	if !se608.ConfigLocked(got) {
		return errors.New("seburn: the chip answered the lock but the config zone is still open")
	}
	return nil
}

func lockData(dev *se608.Dev, cfg [se608.ConfigLen]byte, secret [32]byte) error {
	var data [16][]byte
	for i := range data {
		data[i] = make([]byte, se608.SlotSize[i])
		if i == se608.SlotClaim {
			copy(data[i], secret[:])
		}
		if se608.SlotIsPrivate(cfg, i) {
			continue
		}
		if err := dev.WriteSlot(i, data[i]); err != nil {
			return fmt.Errorf("writing slot %d: %w", i, scrub(err, secret))
		}
	}
	var otp [se608.OTPLen]byte
	if err := dev.Do(func(s *se608.Session) error {
		if err := s.Write(se608.ZoneOTP, 0, otp[:32]); err != nil {
			return err
		}
		return s.Write(se608.ZoneOTP, 1<<3, otp[32:])
	}); err != nil {
		return fmt.Errorf("writing the OTP zone: %w", err)
	}
	crc, err := se608.DataCRC(cfg, data, otp)
	if err != nil {
		return err
	}
	if err := dev.Do(func(s *se608.Session) error { return s.LockData(crc) }); err != nil {
		return fmt.Errorf("locking the data zone: %w", err)
	}
	got, err := dev.ReadConfig()
	if err != nil {
		return err
	}
	if !se608.DataLocked(got) {
		return errors.New("seburn: the chip answered the lock but the data zone is still open")
	}
	return checkSecret(dev, se608.Serial(got), secret)
}

// scrub keeps a secret out of an error text, should a lower layer ever quote what it wrote.
func scrub(err error, secret [32]byte) error {
	if bytes.Contains([]byte(err.Error()), []byte(hex.EncodeToString(secret[:]))) {
		return errors.New("write failed")
	}
	return err
}

// checkSecret proves with CheckMac that slot 5 holds secret (the chip compares; nothing is read out).
func checkSecret(dev *se608.Dev, sn [9]byte, secret [32]byte) error {
	var chal, resp [32]byte
	if _, err := rand.Read(chal[:]); err != nil {
		return err
	}
	in, err := proto.CheckMacInput(secret[:], chal[:], sn[:])
	if err != nil {
		return err
	}
	resp = sha256.Sum256(in)
	ok := false
	if err := dev.Do(func(s *se608.Session) (e error) {
		ok, e = s.CheckMac(se608.SlotClaim, chal, resp, proto.OtherData)
		return e
	}); err != nil {
		return fmt.Errorf("checking the claim secret: %w", err)
	}
	if !ok {
		return errors.New("seburn: the claim secret in the chip is not the one given (CheckMac does not match)")
	}
	return nil
}

func makeKeys(dev *se608.Dev, cfg [se608.ConfigLen]byte) error {
	for slot := se608.SlotSession; slot <= se608.SlotECDH; slot++ {
		if se608.SlotLocked(cfg, slot) {
			continue
		}
		if err := dev.Do(func(s *se608.Session) error {
			if _, err := s.GenKeyCreate(slot); err != nil {
				return err
			}
			return s.LockSlot(slot)
		}); err != nil {
			return fmt.Errorf("key slot %d: %w", slot, err)
		}
	}
	got, err := dev.ReadConfig()
	if err != nil {
		return err
	}
	for slot := se608.SlotSession; slot <= se608.SlotECDH; slot++ {
		if !se608.SlotLocked(got, slot) {
			return fmt.Errorf("seburn: the chip answered the lock but key slot %d is still open", slot)
		}
	}
	return nil
}

// WriteCert writes der into slot 8 (padded with zeros) and reads it back. The chip must have its keys (S3 or S4) and
// der must be a certificate for exactly this chip: subject key = slot 1, the extension names slot 0, slot 2 and the
// serial. The dev root's signature is not checked here (config §2). Slot 8 stays writable on the bench (§5.3).
func WriteCert(dev *se608.Dev, der []byte) (Status, error) {
	c, err := read(dev)
	if err != nil {
		return c.st, err
	}
	if c.st.State != S3 && c.st.State != S4 {
		return c.st, fmt.Errorf("seburn: state %s: the chip has no locked keys to certify", c.st.State)
	}
	if len(der) > secert.MaxLen {
		return c.st, fmt.Errorf("seburn: certificate is %d bytes, slot 8 holds %d", len(der), secert.MaxLen)
	}
	if err := secert.Matches(der, c.keys); err != nil {
		return c.st, fmt.Errorf("seburn: the certificate is not this chip's: %v: slot 8 not written", err)
	}
	b := make([]byte, se608.SlotSize[se608.SlotCert])
	copy(b, der)
	if err := dev.WriteSlot(se608.SlotCert, b); err != nil {
		return c.st, fmt.Errorf("writing slot 8: %w", err)
	}
	raw, err := dev.ReadSlot(se608.SlotCert)
	if err != nil {
		return c.st, err
	}
	if !bytes.Equal(raw, b) {
		return c.st, errors.New("seburn: slot 8 read back differs from the certificate written")
	}
	return Read(dev)
}

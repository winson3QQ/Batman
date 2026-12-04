package main

// prove.go — `provclient node prove` (#255 protocol v2, trace P41): ask the helper for id/prove's signature directly
// (verb sign.session, the read-only half provd uses) and check it against the certificate info.cert returns, by the
// rule of that identity backend. provclient does not speak provd's protocol, so this is how a real node's helper half
// of id/prove is checked on its own: the file backend signs with the certificate's key, the chip backend with slot 0
// (the key named in the certificate's extension), both over "batman-node-session-v1" || h, low-s.

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/sha256"
	"crypto/x509"
	"errors"
	"fmt"
	"math/big"
)

const labelSession = "batman-node-session-v1"

// oidChipKeys: the chip certificate's one extension (2.999.1), deterministic CBOR {0: slot 0, 2: slot 2, 7: serial}.
var oidChipKeys = []int{2, 999, 1}

// sessionProofKey: the key id/prove's signature must verify under, for a certificate of the given backend.
func sessionProofKey(certDER []byte, backend string) (*ecdsa.PublicKey, error) {
	c, err := x509.ParseCertificate(certDER)
	if err != nil {
		return nil, fmt.Errorf("certificate: %v", err)
	}
	switch backend {
	case "file":
		k, ok := c.PublicKey.(*ecdsa.PublicKey)
		if !ok || k.Curve != elliptic.P256() {
			return nil, errors.New("certificate key is not P-256")
		}
		return k, nil
	case "se":
		for _, e := range c.Extensions {
			if !e.Id.Equal(oidChipKeys) {
				continue
			}
			v, rest, err := cDec(e.Value)
			m, _ := v.(cmap)
			if err != nil || len(rest) != 0 || m == nil {
				return nil, errors.New("chip certificate: the key extension is not a CBOR map")
			}
			b, _ := m.get(0).([]byte)
			x, y := elliptic.UnmarshalCompressed(elliptic.P256(), b)
			if x == nil {
				return nil, errors.New("chip certificate: slot 0 key is not a compressed P-256 point")
			}
			return &ecdsa.PublicKey{Curve: elliptic.P256(), X: x, Y: y}, nil
		}
		return nil, errors.New("chip certificate: no key extension")
	}
	return nil, fmt.Errorf("identity backend %q is neither \"file\" nor \"se\"", backend)
}

// verifySession: sig (raw r || s, low-s) over the label and h, under the backend's proof key.
func verifySession(certDER []byte, backend string, h, sig []byte) error {
	k, err := sessionProofKey(certDER, backend)
	if err != nil {
		return err
	}
	if len(h) != 32 || len(sig) != 64 {
		return fmt.Errorf("h of %d bytes, signature of %d bytes", len(h), len(sig))
	}
	r, s := new(big.Int).SetBytes(sig[:32]), new(big.Int).SetBytes(sig[32:])
	if s.Cmp(new(big.Int).Rsh(elliptic.P256().Params().N, 1)) > 0 {
		return errors.New("signature is not low-s")
	}
	d := sha256.Sum256(append([]byte(labelSession), h...))
	if !ecdsa.Verify(k, d[:], r, s) {
		return errors.New("signature does not verify under the certificate's proof key for this h")
	}
	return nil
}

// prove runs the exchange on cl with the 32-byte h and returns the RESULT line.
func prove(cl *client, h []byte) string {
	code, r := cl.call("info.cert", cmap{})
	if code != 0 {
		return fmt.Sprintf("RESULT prove step=info.cert code=%d", code)
	}
	cert, _ := r.get(1).([]byte)
	sn, _ := r.get(2).([]byte)
	backend, _ := r.get(3).(string)
	code, r = cl.call("sign.session", cmap{{uint64(1), h}})
	if code != 0 {
		return fmt.Sprintf("RESULT prove step=sign.session code=%d backend=%s sn=%x", code, backend, sn)
	}
	sig, _ := r.get(1).([]byte)
	if err := verifySession(cert, backend, h, sig); err != nil {
		return fmt.Sprintf("RESULT prove step=verify code=0 backend=%s sn=%x ok=0 why=%q", backend, sn, err.Error())
	}
	return fmt.Sprintf("RESULT prove step=verify code=0 backend=%s sn=%x ok=1 cert_sha=%s", backend, sn, short(cert))
}

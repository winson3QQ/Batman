package node

import (
	"crypto/sha256"
	"crypto/subtle"
	"errors"

	"batman-prov/cbor"
	"batman-prov/cose"
	"batman-prov/keystore"
	"batman-prov/proto"
)

// openStoredSecrets opens the STORED net_secrets: the signature is not re-checked (§2, §9) and neither is the
// net_id / version against the stored net_config (that binding is checked once, when the secrets are applied:
// openSecrets, 254-net-update-members.md §2.2-5); the DAC target and the decryption (net_id / version as the KDF
// context) are as in decryptSecrets. A record written by wsl.24 with mismatched secrets is replaced by the next update.
func (n *Node) openStoredSecrets(raw []byte) (cbor.Map, error) {
	x, err := cbor.Decode(raw)
	if err != nil {
		return nil, nil
	}
	s, err := cose.Sign1Payload(x, cose.CTSecrets, proto.LabelSecrets)
	if err != nil {
		return nil, nil
	}
	return n.decryptSecrets(s)
}

// decryptSecrets is openSecrets' part after the signature: the DAC target and the decryption (net_id / version are the
// KDF context; openSecrets checks they belong to the net_config being applied, 254-net-update-members.md §2.2-5).
//
// It tells two failures apart (#255 chip backend §3.4): nil, nil = the data is not for this node or does not decrypt;
// nil and an error = the identity backend could not do its ECDH right now (keystore.ErrTransient) — the same data
// may open at the next try, so the caller answers "try again" and never "bad object".
func (n *Node) decryptSecrets(s *cose.Sign1) (cbor.Map, error) {
	target, _ := s.Payload.Get(3)
	dacHash := sha256.Sum256(n.KS.DACPub())
	tb, ok := target.([]byte)
	if !ok || subtle.ConstantTimeCompare(tb, dacHash[:]) != 1 {
		return nil, nil
	}
	nid, _ := s.Payload.Get(1)
	ver, _ := s.Payload.Get(2)
	nidB, ok1 := nid.([]byte)
	verU, ok2 := ver.(uint64)
	if !ok1 || !ok2 || verU > 0xffffffff {
		return nil, nil
	}
	other := append(append([]byte(nil), nidB...), byte(verU>>24), byte(verU>>16), byte(verU>>8), byte(verU))
	enc, _ := s.Payload.Get(4)
	var chipErr error
	pt, err := cose.Decrypt(enc, proto.LabelSecrets, dacHash[:], other, func(peer []byte) ([]byte, error) {
		z, err := n.KS.ECDH(peer)
		if errors.Is(err, keystore.ErrTransient) {
			chipErr = err
		}
		return z, err
	})
	if err != nil {
		return nil, chipErr
	}
	m, err := cbor.Decode(pt)
	if err != nil {
		return nil, nil
	}
	mm, _ := m.(cbor.Map)
	return mm, nil
}

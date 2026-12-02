package node

import (
	"crypto/sha256"
	"crypto/subtle"

	"batman-prov/cbor"
	"batman-prov/cose"
	"batman-prov/proto"
)

// openStoredSecrets opens the STORED net_secrets: the signature is not re-checked (§2, §9) and neither is the
// net_id / version against the stored net_config (that binding is checked once, when the secrets are applied:
// openSecrets, 254-net-update-members.md §2.2-5); the DAC target and the decryption (net_id / version as the KDF
// context) are as in decryptSecrets. A record written by wsl.24 with mismatched secrets is replaced by the next update.
func (n *Node) openStoredSecrets(raw []byte) cbor.Map {
	x, err := cbor.Decode(raw)
	if err != nil {
		return nil
	}
	s, err := cose.Sign1Payload(x, cose.CTSecrets, proto.LabelSecrets)
	if err != nil {
		return nil
	}
	return n.decryptSecrets(s)
}

// decryptSecrets is openSecrets' part after the signature: the DAC target and the decryption (net_id / version are the
// KDF context; openSecrets checks they belong to the net_config being applied, 254-net-update-members.md §2.2-5).
func (n *Node) decryptSecrets(s *cose.Sign1) cbor.Map {
	target, _ := s.Payload.Get(3)
	dacHash := sha256.Sum256(n.KS.DACPub())
	tb, ok := target.([]byte)
	if !ok || subtle.ConstantTimeCompare(tb, dacHash[:]) != 1 {
		return nil
	}
	nid, _ := s.Payload.Get(1)
	ver, _ := s.Payload.Get(2)
	nidB, ok1 := nid.([]byte)
	verU, ok2 := ver.(uint64)
	if !ok1 || !ok2 || verU > 0xffffffff {
		return nil
	}
	other := append(append([]byte(nil), nidB...), byte(verU>>24), byte(verU>>16), byte(verU>>8), byte(verU))
	enc, _ := s.Payload.Get(4)
	pt, err := cose.Decrypt(enc, proto.LabelSecrets, dacHash[:], other, n.KS.ECDH)
	if err != nil {
		return nil
	}
	m, err := cbor.Decode(pt)
	if err != nil {
		return nil
	}
	mm, _ := m.(cbor.Map)
	return mm
}

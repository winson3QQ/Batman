package keystore

import "errors"

// ErrTransient: the backend could not do what was asked right now (the chip did not answer, a bus error, a chip
// status that is not an answer to the question). The same request may work later; it says nothing about the data.
// The file backend never returns it.
var ErrTransient = errors.New("keystore: identity backend temporarily unavailable")

// Identity is what the helper needs from a node identity backend (#255 phase 1 PR 1, scope in #255
// issuecomment-7093091698). It has exactly the methods of today's file backend, with today's meaning; a
// secure-element backend will implement the same interface later. Secrets never leave an implementation: only
// public values, signatures over purpose-tagged messages, the ECDH shared secret for the helper's own use, and a
// yes/no claim check.
type Identity interface {
	// SN is the 9-byte serial used in the claim proof (proto.CheckMacOK / proto.CheckMacInput).
	SN() []byte
	// DeviceID is lowercase hex of the device id, 18 characters.
	DeviceID() string
	// Cert is the DER of the identity certificate.
	Cert() []byte
	// DACPub is the SEC1-uncompressed identity public key.
	DACPub() []byte
	// ECDHPub is the SEC1-uncompressed ECDH public key.
	ECDHPub() []byte
	// ECDH returns the x-coordinate shared secret with peerPub65, for the helper's own use only.
	ECDH(peerPub65 []byte) ([]byte, error)
	// CheckMac verifies a claim response for a ClientChal the caller assembled, in constant time. false with a nil
	// error = the response is wrong. An error (ErrTransient) = the backend could not tell: nothing is let through
	// and the caller must not count it as a wrong response (#255 chip backend §3.4). The file backend's is always nil.
	CheckMac(clientChal, response []byte) (bool, error)
	// SignPurpose signs label ‖ fields for one of the fixed purposes and refuses anything else (never a bare
	// value). The field rules are part of the contract, not of one backend (see (*Keystore).SignPurpose):
	// PurposeSession needs exactly h(32), this connection's handshake hash (id/prove; the one purpose the chip
	// backend signs, with its session key); PurposePeer exactly nonce_app(32) ‖ nonce_node(32) ‖ h(32);
	// PurposeECDH ignores the caller's fields and signs the backend's own ECDHPub (file backend only).
	SignPurpose(purpose string, fields ...[]byte) ([]byte, error)
	// Backend names the implementation ("file").
	Backend() string
}

// The file backend is an Identity.
var _ Identity = (*Keystore)(nil)

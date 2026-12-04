package secert_test

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"encoding/hex"
	"encoding/json"
	"os"
	"testing"

	"batman-prov/cbor"
	"batman-prov/secert"
)

// The protocol vectors build the chip certificate a second way (Python cryptography, tests/vectors/219-protocol/
// gen.py "v2"). This is the cross-check of the two implementations (#255 H2): Parse requires the certificate to be
// the canonical encoding of the profile, so a difference in a name's string type, a time's encoding or the
// extension's wrapping fails here, and each certificate the vectors mark as outside the profile, or as not signed by
// the dev root, must be refused for that reason.
func v2(t *testing.T) map[string]any {
	p := os.Getenv("VECTORS")
	if p == "" {
		p = "../../../../tests/vectors/219-protocol/vectors.json"
	}
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("vectors: %v", err)
	}
	var v map[string]any
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	m, ok := v["v2"].(map[string]any)
	if !ok {
		t.Fatal("vectors.json has no v2 section")
	}
	return m
}

func unhex(t *testing.T, x any) []byte {
	s, _ := x.(string)
	b, err := hex.DecodeString(s)
	if err != nil || len(b) == 0 {
		t.Fatalf("not hex: %v", x)
	}
	return b
}

func rootKey(t *testing.T, v map[string]any) *ecdsa.PublicKey {
	k, err := ecdsa.ParseUncompressedPublicKey(elliptic.P256(), unhex(t, v["dev_root_pub"]))
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func TestVectorChipCertIsTheProfile(t *testing.T) {
	v := v2(t)
	chip := v["chip"].(map[string]any)
	der := unhex(t, chip["cert_der"])
	k, cn, err := secert.Parse(der)
	if err != nil {
		t.Fatalf("the vectors' chip certificate is not the canonical profile: %v", err)
	}
	if cn != v["dev_root_cn"] {
		t.Fatalf("issuer CN %q", cn)
	}
	for name, got := range map[string][]byte{"slot0_pub": k.Session[:], "slot1_pub": k.Identity[:], "slot2_pub": k.ECDH[:]} {
		if want := unhex(t, chip[name]); hex.EncodeToString(want[1:]) != hex.EncodeToString(got) {
			t.Errorf("%s: certificate binds another key", name)
		}
	}
	if hex.EncodeToString(k.ChipSN[:]) != chip["chip_sn"] {
		t.Errorf("chip serial %x", k.ChipSN)
	}
	id := secert.DeviceID(k.Identity)
	if hex.EncodeToString(id[:]) != chip["device_id"] || chip["device_id"] == chip["chip_sn"] {
		t.Errorf("node id %x, vectors say %v (and it must not be the chip serial)", id, chip["device_id"])
	}
	if err := secert.VerifyRoot(der, rootKey(t, v)); err != nil {
		t.Errorf("not signed by the vectors' dev root: %v", err)
	}
	if len(der) > secert.MaxLen {
		t.Errorf("%d bytes", len(der))
	}
}

func TestVectorNegativeCertsAreRefused(t *testing.T) {
	v := v2(t)
	root := rootKey(t, v)
	n := map[string]int{}
	for _, x := range v["negative"].([]any) {
		e := x.(map[string]any)
		reason, _ := e["reason"].(string)
		if reason != "profile" && reason != "root-signature" {
			continue // the other reasons are about the node_cert's fields, not the certificate
		}
		nc, err := cbor.Decode(unhex(t, e["node_cert"]))
		if err != nil {
			t.Fatalf("%v: %v", e["name"], err)
		}
		chain, _ := nc.(cbor.Map).Get(1)
		der, _ := chain.([]any)[0].([]byte)
		_, _, perr := secert.Parse(der)
		verr := secert.VerifyRoot(der, root)
		switch reason {
		case "profile":
			if perr == nil {
				t.Errorf("%v: Parse accepted it", e["name"])
			}
			if verr != nil {
				t.Errorf("%v: the vector is meant to be signed by the dev root, so only the profile refuses it: %v", e["name"], verr)
			}
		case "root-signature":
			if verr == nil {
				t.Errorf("%v: VerifyRoot accepted it", e["name"])
			}
		}
		n[reason]++
	}
	if n["profile"] < 5 || n["root-signature"] < 3 {
		t.Fatalf("too few negative certificates were checked: %v", n)
	}
}

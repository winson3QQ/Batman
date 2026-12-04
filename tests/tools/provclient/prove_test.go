package main

import (
	"encoding/hex"
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// The vectors' v2 section: both certificate forms with the id/prove signature of their own connection.
func v2Vectors(t *testing.T) map[string]any {
	t.Helper()
	b, err := os.ReadFile("../../vectors/219-protocol/vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var v map[string]any
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	return v["v2"].(map[string]any)
}

func vx(t *testing.T, m map[string]any, path ...string) []byte {
	t.Helper()
	var cur any = m
	for _, p := range path {
		cur = cur.(map[string]any)[p]
	}
	b, err := hex.DecodeString(cur.(string))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestVerifySessionVectors(t *testing.T) {
	v2 := v2Vectors(t)
	for form, backend := range map[string]string{"file": "file", "chip": "se"} {
		cert, h := vx(t, v2, form, "cert_der"), vx(t, v2, form, "handshake_hash")
		sig := vx(t, v2, form, "id_prove", "sig")
		if err := verifySession(cert, backend, h, sig); err != nil {
			t.Fatalf("%s: the vector's proof refused: %v", form, err)
		}
		for name, c := range map[string]struct {
			h, sig []byte
			word   string
		}{
			"the high-s twin":                {h, vx(t, v2, form, "id_prove", "negative_high_s"), "low-s"},
			"a proof for another connection": {h, vx(t, v2, form, "id_prove", "negative_other_connection"), "does not verify"},
			"another h":                      {make([]byte, 32), sig, "does not verify"},
			"a short signature":              {h, sig[:63], "signature of 63"},
		} {
			if err := verifySession(cert, backend, c.h, c.sig); err == nil || !strings.Contains(err.Error(), c.word) {
				t.Fatalf("%s: %s: got %v, want an error with %q", form, name, err, c.word)
			}
		}
	}
	// the chip signs with slot 0, not with the certificate's own (slot 1) key: checking a chip proof by the file rule fails
	chipCert, chipH, chipSig := vx(t, v2, "chip", "cert_der"), vx(t, v2, "chip", "handshake_hash"), vx(t, v2, "chip", "id_prove", "sig")
	if err := verifySession(chipCert, "file", chipH, chipSig); err == nil {
		t.Fatal("a chip proof verified under the certificate's own key")
	}
	if err := verifySession(vx(t, v2, "file", "cert_der"), "se", vx(t, v2, "file", "handshake_hash"), vx(t, v2, "file", "id_prove", "sig")); err == nil || !strings.Contains(err.Error(), "no key extension") {
		t.Fatalf("a file certificate taken as a chip certificate: %v", err)
	}
	if err := verifySession(chipCert, "", chipH, chipSig); err == nil || !strings.Contains(err.Error(), "neither") {
		t.Fatalf("an unknown backend: %v", err)
	}
}

// prove against a fake helper: the RESULT line for a good proof, a wrong one, and each refused step.
func TestProveResultLines(t *testing.T) {
	v2 := v2Vectors(t)
	cert, h, sig := vx(t, v2, "chip", "cert_der"), vx(t, v2, "chip", "handshake_hash"), vx(t, v2, "chip", "id_prove", "sig")
	sn := vx(t, v2, "chip", "device_id")
	helper := func(certCode, signCode uint64, s []byte, got *[]string) func(string, cmap) (uint64, cmap) {
		return func(verb string, a cmap) (uint64, cmap) {
			*got = append(*got, verb)
			switch verb {
			case "info.cert":
				return certCode, cmap{{uint64(1), cert}, {uint64(2), sn}, {uint64(3), "se"}}
			case "sign.session":
				if b, _ := a.get(1).([]byte); len(a) != 1 || string(b) != string(h) {
					t.Fatalf("sign.session args %v, want exactly {1: h}", a)
				}
				return signCode, cmap{{uint64(1), s}}
			}
			return 20, nil
		}
	}
	for _, c := range []struct {
		name               string
		certCode, signCode uint64
		sig                []byte
		want               string
		verbs              int
	}{
		{"good", 0, 0, sig, "step=verify code=0 backend=se sn=" + hex.EncodeToString(sn) + " ok=1 cert_sha=", 2},
		{"wrong signature", 0, 0, vx(t, v2, "file", "id_prove", "sig"), "step=verify code=0 backend=se sn=" + hex.EncodeToString(sn) + " ok=0 why=", 2},
		{"helper busy", 0, 7, nil, "step=sign.session code=7 backend=se", 2},
		{"no certificate", 7, 0, nil, "step=info.cert code=7", 1},
	} {
		var got []string
		line := prove(&client{fake: helper(c.certCode, c.signCode, c.sig, &got)}, h)
		if !strings.HasPrefix(line, "RESULT prove "+c.want) || len(got) != c.verbs {
			t.Fatalf("%s: %q after %v", c.name, line, got)
		}
	}
}

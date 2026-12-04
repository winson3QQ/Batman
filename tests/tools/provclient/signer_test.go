package main

import (
	"bytes"
	"encoding/hex"
	"os"
	"strings"
	"testing"
)

// the signer signs exactly the COSE objects of a network change (netcfg, secrets, member_list — the last was
// missing until 2026-11-22: every network/update unit got "signer refused" — and the #255 network/switch, missing
// until 2026-12-02 the same way) and nothing else
func TestSignerCoseLabels(t *testing.T) {
	for _, c := range []struct {
		label string
		want  bool
	}{{labelNetcfg, true}, {labelSecrets, true}, {labelMembers, true}, {labelSwitch, true}, {"batman-other-v1", false}, {"", false}} {
		msg := cEnc([]any{"Signature1", []byte{0xa0}, []byte(c.label), []byte("payload")})
		if got := isCoseSigStructure(msg); got != c.want {
			t.Errorf("label %q: %v, want %v", c.label, got, c.want)
		}
	}
	if isCoseSigStructure(cEnc([]any{"Signature2", []byte{0xa0}, []byte(labelMembers), []byte("p")})) {
		t.Error("a non-Signature1 structure was accepted")
	}
}

// #255 H0: the host answers the claim challenge. The answer is the CheckMac-shaped response over the macfile's
// secret and serial; without a macfile, or for anything that is not a 32-byte challenge, the signer refuses.
func TestSignerAnswersMac(t *testing.T) {
	secret, sn := bytes.Repeat([]byte{0x5a}, 32), []byte{1, 2, 3, 4, 5, 6, 7, 8, 9}
	mk, err := parseMacKey("secret=" + hex.EncodeToString(secret) + "\nsn=" + hex.EncodeToString(sn) + "\n")
	if err != nil {
		t.Fatal(err)
	}
	cc := bytes.Repeat([]byte{0xc3}, 32)
	want := "MACR " + hex.EncodeToString(checkMac(secret, cc, sn))
	if got := answer(nil, mk, "MAC "+hex.EncodeToString(cc)+"\r"); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	other, _ := parseMacKey("sn=" + hex.EncodeToString(sn) + "\nsecret=" + strings.Repeat("11", 32))
	if got := answer(nil, other, "MAC "+hex.EncodeToString(cc)); got == want || !strings.HasPrefix(got, "MACR ") {
		t.Fatalf("another secret gave %q", got)
	}
	for name, line := range map[string]string{"no macfile": "MAC " + hex.EncodeToString(cc), "short challenge": "MAC c3c3",
		"not hex": "MAC " + strings.Repeat("zz", 32), "extra field": "MAC " + hex.EncodeToString(cc) + " x", "bare": "MAC"} {
		k := mk
		if name == "no macfile" {
			k = nil
		}
		if got := answer(nil, k, line); got != "ERR" {
			t.Errorf("%s: %q, want ERR", name, got)
		}
	}
}

func TestParseMacKeyRefuses(t *testing.T) {
	s, n := "secret="+strings.Repeat("ab", 32), "sn="+strings.Repeat("cd", 9)
	for name, text := range map[string]string{"no sn": s, "no secret": n, "short secret": "secret=abab\n" + n,
		"long sn": s + "\nsn=" + strings.Repeat("cd", 10), "twice": s + "\n" + s + "\n" + n, "unknown line": s + "\n" + n + "\nx=00",
		"not hex": "secret=" + strings.Repeat("zz", 32) + "\n" + n, "empty": ""} {
		if _, err := parseMacKey(text); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// the node side no longer reads the claim secret: no claim.secret path is left in this client
func TestNoClaimSecretPathOnTheNodeSide(t *testing.T) {
	b, err := os.ReadFile("main.go")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "identity/claim"+".secret") {
		t.Fatal("main.go still names the claim secret file")
	}
}

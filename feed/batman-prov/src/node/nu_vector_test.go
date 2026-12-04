package node

import (
	"batman-prov/rstore"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"batman-prov/cbor"
	"batman-prov/keystore"
)

// The protocol vector (tests/vectors/219-protocol: Python, the reference) applied by the node (docs/design/
// 254-net-update-members.md §6 "跨語言"): join v1 with cose.net_config + cose.net_secrets, then network_update.body_v2
// -> 0 with v2's SAE; network_update.stale_body_v2 (v2 config + v1 secrets) -> E_BAD_OBJECT.

func vecKey(name string) *ecdsa.PrivateKey { // the vectors' private-key rule (gen.py p256 / keystore_test testKey)
	h := sha256.Sum256([]byte("batman-test-vector/" + name))
	n := elliptic.P256().Params().N
	d := new(big.Int).Mod(new(big.Int).SetBytes(h[:]), new(big.Int).Sub(n, big.NewInt(1)))
	d.Add(d, big.NewInt(1))
	b := make([]byte, 32)
	d.FillBytes(b)
	k, err := ecdsa.ParseRawPrivateKey(elliptic.P256(), b)
	if err != nil {
		panic(err)
	}
	return k
}

// vecIdentity writes an identity dir (keystore.Generate's layout) with the vectors' DAC and node-ecdh keys
func vecIdentity(t *testing.T, dir string) {
	dac, ek := vecKey("dac"), vecKey("node-ecdh")
	dacDER, _ := x509.MarshalPKCS8PrivateKey(dac)
	ekDER, _ := x509.MarshalPKCS8PrivateKey(ek)
	cert, err := keystore.DevCert(dac)
	if err != nil {
		t.Fatal(err)
	}
	pubB, _ := dac.PublicKey.Bytes()
	s := sha256.Sum256(pubB)
	secret := make([]byte, 32)
	rand.Read(secret)
	content := map[string][]byte{"node.key": dacDER, "ecdh.key": ekDER, "node.cert": cert, "claim.secret": secret,
		"backend": []byte("file\n"), "sn": []byte(hex.EncodeToString(s[:9]) + "\n")}
	os.MkdirAll(dir, 0o700)
	var sums strings.Builder
	for _, f := range keystore.Files {
		if err := os.WriteFile(filepath.Join(dir, f), content[f], 0o600); err != nil {
			t.Fatal(err)
		}
		h := sha256.Sum256(content[f])
		fmt.Fprintf(&sums, "%x  %s\n", h, f)
	}
	os.WriteFile(filepath.Join(dir, "sha256"), []byte(sums.String()), 0o600)
}

func vecItem(t *testing.T, v map[string]map[string]any, sec, key string) any {
	return vecItemOf(t, v[sec][key].(string))
}

func vecItemOf(t *testing.T, h string) any {
	b, err := hex.DecodeString(h)
	if err != nil {
		t.Fatal(err)
	}
	x, err := cbor.Decode(b)
	if err != nil {
		t.Fatal(err)
	}
	return x
}

// The 219 protocol vector (tests/vectors/219-protocol, Python, the reference) applied by the node on R (SL-3 S7:
// ported from the v1 live join / update): the vector's network/join becomes R's network after the reboot; its stale
// network/update body is refused (E_BAD_OBJECT, R unchanged); body_v2 is stored as the pending network (S5) with the
// vector's sae and net_root.
func TestUpdateProtocolVector(t *testing.T) {
	vp := os.Getenv("VECTORS")
	if vp == "" {
		vp = "../../../../tests/vectors/219-protocol/vectors.json"
	}
	raw, err := os.ReadFile(vp)
	if err != nil {
		t.Fatal(err)
	}
	var v map[string]map[string]any
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	cose := v["cose"]
	r, s := rRigClaimed(t)
	dir := filepath.Join(t.TempDir(), "identity")
	vecIdentity(t, dir)
	ks, err := keystore.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if hex.EncodeToString(ks.DACPub()) != v["keys"]["dac_pub"].(string) {
		t.Fatal("the vector identity is not the vectors' DAC")
	}
	r.ks, r.ksDir, r.n.KS = ks, dir, ks // the secrets are encrypted to the vectors' DAC
	cfg1 := vecItemOf(t, cose["net_config"].(map[string]any)["sign1"].(string))
	sec1 := vecItemOf(t, cose["net_secrets"].(map[string]any)["sign1"].(string))
	if c, _ := r.op("net.apply", "network/join", cbor.M(1, cfg1, 3, sec1), r.owner); c != OK {
		t.Fatalf("join v1 (vector objects): %d", c)
	}
	s.waitReboots(t, 1)
	s.rebooted(t, r)
	_, a, _, _ := s.head(t)
	if a.Mesh == nil || *a.Mesh != (rstore.Mesh{Key: "correct-horse-battery", ID: "batman-test", Channel: "40"}) {
		t.Fatalf("after the join: %+v", a.Mesh)
	}
	nu := v["network_update"]
	if nu == nil {
		t.Fatal("vectors.json has no network_update section (the harness PR adds it, #290)")
	}
	base, _, _, _ := s.head(t)
	stale, _ := vecItem(t, v, "network_update", "stale_body_v2").(cbor.Map)
	if c, _ := r.fwd("network/update", stale); c != EBadObject {
		t.Fatalf("vector stale_body_v2: %d (want E_BAD_OBJECT)", c)
	}
	if b, _, _, _ := s.head(t); b != base {
		t.Fatal("a refused update committed")
	}
	body, ok := vecItem(t, v, "network_update", "body_v2").(cbor.Map)
	if !ok {
		t.Fatal("body_v2 is not a map")
	}
	if c, res := r.fwd("network/update", body); c != OK {
		t.Fatalf("vector body_v2: %d %v", c, res)
	}
	_, a, _, _ = s.head(t)
	p := a.Pending
	if p == nil || p.Version != 2 || p.Mesh == nil || p.Mesh.Key != nu["sae_v2"].(string) || p.Mesh.ID != "batman-test" {
		t.Fatalf("pending after body_v2: %+v", p)
	}
	pt, _ := r.n.openStoredSecrets(p.SecRaw)
	if hex.EncodeToString(secretField(pt, 2)) != nu["net_root_v2"].(string) {
		t.Fatal("the pending net_root is not the vector's v2 root")
	}
}

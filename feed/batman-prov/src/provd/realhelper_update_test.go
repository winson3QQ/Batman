package provd

// network/update end to end against the REAL helper (docs/design/254-net-update-members.md §6 U13 / U15 / U16):
// claim -> join v1 -> update v2 through provd; a wrong shape is E_BAD_OBJECT without a provd CRIT line; after the
// update the node serves psk_member of v2 (and not v1's); a chain that fits 8 chunks applies, one that needs 9 ends
// the session with the record unchanged.

import (
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/sha256"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/chacha20poly1305"

	"batman-prov/cbor"
	"batman-prov/cose"
	"batman-prov/keystore"
	"batman-prov/proto"
)

// wlSys: stubSys with a live wireless the helper can change (the update path needs setkey / current wireless)
type wlSys struct {
	stubSys
	mu sync.Mutex
	wl [3]string
}

func (s *wlSys) SetKeyNoPersist(k, id, ch string) error {
	s.mu.Lock()
	s.wl = [3]string{k, id, ch}
	s.mu.Unlock()
	return nil
}
func (s *wlSys) CurrentWireless() (string, string, string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.wl[0], s.wl[1], s.wl[2], nil
}
func (s *wlSys) RadioState() (bool, bool, error) { return false, false, nil }
func (s *wlSys) ForgetMesh() error               { return nil }

type logCap struct {
	mu    sync.Mutex
	lines []string
	t     *testing.T
	done  bool
}

// newLogCap: the provd log of a test, also echoed to t.Logf until the test's cleanups reach it. provd's Stop does not
// join the helper ctl goroutine, which keeps logging its reconnects to the helper socket the test removes ("Log in
// goroutine after TestRealHelperNetworkUpdate has completed: helper ctl: connect failed", go test -count=40 -cpu 1,2,4
// -run RealHelper ./provd); after that point lines are kept but not passed to t.Logf.
func newLogCap(t *testing.T) *logCap {
	l := &logCap{t: t}
	t.Cleanup(func() { l.mu.Lock(); l.done = true; l.mu.Unlock() })
	return l
}

func (l *logCap) logf(f string, a ...any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.lines = append(l.lines, fmt.Sprintf(f, a...))
	if !l.done {
		l.t.Logf(f, a...)
	}
}

func (l *logCap) has(sub string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, x := range l.lines {
		if strings.Contains(x, sub) {
			return true
		}
	}
	return false
}

// ---- signed network objects (219 §7), as the app builds them --------------------------------------------------------

func tSign1(t *testing.T, k *ecdsa.PrivateKey, ct, label string, pl cbor.Map) any {
	prot, _ := cbor.Encode(cbor.M(1, int64(-7), 3, ct))
	b, _ := cbor.Encode(pl)
	ss, _ := cbor.Encode([]any{"Signature1", prot, []byte(label), b})
	sig, err := proto.SignES256(k, ss)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := cbor.Encode(cbor.Tag{Num: 18, V: []any{prot, cbor.Map{}, b, sig}})
	x, _ := cbor.Decode(raw)
	return x
}

type tNet struct {
	nid       []byte
	ver       uint64
	root      []byte
	cfg, mem  any
	sec       any
	admin     *ecdsa.PrivateKey
	nMembers  int
	prevCfg   any
	meshID    string
	sae       string
	ksTarget  *keystore.Keystore
	adminPubs []any
	cc        string // net_config key 5 ("US" when empty)
}

func (n *tNet) build(t *testing.T) *tNet {
	var prev any
	if n.prevCfg != nil {
		s, err := cose.Sign1Payload(n.prevCfg, cose.CTNetcfg, proto.LabelNetcfg)
		if err != nil {
			t.Fatal(err)
		}
		prev = s.ObjectHash
	}
	cc := n.cc
	if cc == "" {
		cc = "US"
	}
	n.cfg = tSign1(t, n.admin, cose.CTNetcfg, proto.LabelNetcfg, cbor.M(1, n.nid, 2, n.ver, 3, prev, 4, "team", 5, cc,
		6, cbor.M(1, n.meshID, 2, uint64(28), 3, uint64(2)), 8, n.adminPubs))
	var ms []any
	for i := 0; i < n.nMembers; i++ {
		ms = append(ms, cbor.M(1, randB(32), 2, randB(65), 3, fmt.Sprintf("member-%02d", i), 4, randB(65), 5, randB(65)))
	}
	n.mem = tSign1(t, n.admin, cose.CTMembers, proto.LabelMembers, cbor.M(1, n.nid, 2, n.ver, 3, nil, 4, ms, 5, []any{}, 6, []any{}, 7, []any{}))
	dacHash := sha256.Sum256(n.ksTarget.DACPub())
	other := append(append([]byte(nil), n.nid...), byte(n.ver>>24), byte(n.ver>>16), byte(n.ver>>8), byte(n.ver))
	eph, _ := ecdh.P256().GenerateKey(rand.Reader)
	z, err := proto.ECDHX(eph, n.ksTarget.ECDHPub())
	if err != nil {
		t.Fatal(err)
	}
	rprot, _ := cbor.Encode(cbor.M(1, int64(-25)))
	cek := proto.HKDF32(z, cose.KDFContext(dacHash[:], rprot, other))
	prot, _ := cbor.Encode(cbor.M(1, uint64(24)))
	aad, _ := cbor.Encode([]any{"Encrypt", prot, []byte(proto.LabelSecrets)})
	aead, _ := chacha20poly1305.New(cek)
	iv := randB(chacha20poly1305.NonceSize)
	pt, _ := cbor.Encode(cbor.M(1, []byte(n.sae), 2, n.root))
	ep := eph.PublicKey().Bytes()
	enc := cbor.Tag{Num: 96, V: []any{prot, cbor.M(5, iv), aead.Seal(nil, iv, pt, aad),
		[]any{[]any{rprot, cbor.M(int64(-1), cbor.M(1, uint64(2), int64(-1), uint64(1), int64(-2), ep[1:33], int64(-3), ep[33:])), []byte{}}}}}
	n.sec = tSign1(t, n.admin, cose.CTSecrets, proto.LabelSecrets, cbor.M(1, n.nid, 2, n.ver, 3, dacHash[:], 4, enc))
	return n
}

func (n *tNet) next(t *testing.T, members int) *tNet {
	v := n.ver + 1
	return (&tNet{nid: n.nid, ver: v, root: randB(32), admin: n.admin, adminPubs: n.adminPubs, nMembers: members, prevCfg: n.cfg,
		meshID: fmt.Sprintf("m%d", v), sae: fmt.Sprintf("sae-v%d-pass", v), ksTarget: n.ksTarget}).build(t)
}

func updateBody(vs ...*tNet) cbor.Map {
	var chain []any
	for i, v := range vs {
		if i == len(vs)-1 {
			chain = append(chain, cbor.M(1, v.cfg, 2, v.mem, 3, v.sec))
		} else {
			chain = append(chain, cbor.M(1, v.cfg, 2, v.mem))
		}
	}
	return cbor.M(1, chain)
}

// ownerOp appends key 31 for typ over body (op/nonce first)
func ownerOp(t *testing.T, p *phone, sk *ecdsa.PrivateKey, typ string, body cbor.Map) cbor.Map {
	code, b := p.do("op/nonce", cbor.M())
	if code != 0 {
		t.Fatalf("op/nonce %d", code)
	}
	nh, _ := b.Get(1)
	ah, _ := proto.ArgsHash(body)
	in, _ := proto.OwnerOpInput(p.h, nh.([]byte), typ, ah)
	sig, _ := proto.SignES256(sk, in)
	return append(body, cbor.Entry{K: uint64(31), V: cbor.M(1, typ, 2, sig)})
}

// infoVersion: info key 9; info.net is rate-limited in the helper (F16: keys 9-11 absent when refused) -> paced retries
func infoVersion(t *testing.T, p *phone) uint64 {
	for i := 0; i < 15; i++ {
		_, info := p.do("info", cbor.M())
		if v, ok := info.Get(9); ok {
			u, _ := v.(uint64)
			return u
		}
		time.Sleep(300 * time.Millisecond)
	}
	t.Fatal("info without key 9 for 4.5 s")
	return 0
}

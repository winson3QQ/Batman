package node

// SL-3 (docs/design/255-sl3-write-side.md) §4 / §5 step 1 — claim.verify on a #255 helper writes R, not the v1
// record: C4 plan → commit with last_op {claim, pending, this boot} → reboot scheduled → reply {tag, adv, password,
// op, reboot_in_s, expected_down_s = 150}. Nothing of the v1 path runs (no overlay record, no --save, no runtime
// lock: S11 applies the new generation at the next boot). Refusals leave R as it was: C4 (N66 / N67), C5 (N69), a seed
// that cannot be read. The v1 verbs S4 has not moved to R yet are refused on an R helper instead of writing the v1
// record behind R's back. Trace §13 N46 (offline half), N66, N67, N69. Written before the code.

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"batman-prov/cbor"
	"batman-prov/ckeys"
	"batman-prov/provstore"
	"batman-prov/rstore"
	"batman-prov/rwrite"
)

const sl3Boot = "0b6c1c9e-1f3a-4c55-9d8e-2a7b3c4d5e6f"

type rSide struct {
	root     string
	ro       bool
	planErr  error
	seedErr  error
	reboots  atomic.Int32
	mu       sync.Mutex
	store    *rwrite.Store
	seedKeys []string
	// S8: the host key generator
	keygens    int
	keygenErr  error
	keygenNone bool
	keygenName string
}

func sum16(s string) string { h := sha256.Sum256([]byte(s)); return hex.EncodeToString(h[:])[:16] }

// rRig: an unclaimed #255 node on F1 with a factory R.
func rRig(t *testing.T) (*rig, *rSide) {
	t.Helper()
	r := newRig(t, provstore.Unclaimed)
	r.sys.cryptR = true
	r.n.R2Verdict = func() string { return "f1" }
	rs := &rSide{root: t.TempDir(), seedKeys: []string{"ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAILab lab"}}
	v2 := filepath.Join(rs.root, "v2")
	os.MkdirAll(filepath.Join(v2, "identity"), 0o700)
	body := "batman-r 1\nfactory 0\n"
	os.WriteFile(filepath.Join(v2, "HEAD"), []byte(body+"sum "+sum16(body)+"\n"), 0o600)
	never := make(chan time.Time)
	st, err := rwrite.Open(rwrite.Env{
		Root: rs.root, RunDir: r.n.P.RunDir,
		Lock: func() (func(), error) { rs.mu.Lock(); return rs.mu.Unlock, nil },
		MountRW: func() (func(), error) {
			if rs.ro {
				return nil, errors.New("p5 read-only")
			}
			return func() {}, nil
		},
		BootID:     func() string { return sl3Boot },
		Trial:      func() bool { return r.sys.trial },
		OTAArmed:   func() bool { return false },
		ApplyClose: func(*rstore.Auth, rwrite.Close) error { return errors.New("no closes in this test") },
		Reboot:     func() error { rs.reboots.Add(1); return nil },
		After:      func(d time.Duration) <-chan time.Time { armed.note(d); return never },
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Stop)
	rs.store = st
	r.n.SetR(RSource{
		Store: st,
		Plan:  func(a *rstore.Auth, c *rstore.Cfg) error { return rs.planErr },
		Seed: func() (*rstore.Cfg, []string, error) {
			if rs.seedErr != nil {
				return nil, nil, rs.seedErr
			}
			return &rstore.Cfg{Country: "US", Channel: "28"}, rs.seedKeys, nil
		},
		HostKeys: func() ([]rstore.HostKey, error) {
			rs.keygens++
			if rs.keygenErr != nil {
				return nil, rs.keygenErr
			}
			if rs.keygenNone {
				return nil, nil
			}
			n1 := "dropbear_ed25519_host_key"
			if rs.keygenName != "" {
				n1 = rs.keygenName
			}
			return []rstore.HostKey{{Name: n1, Data: []byte(fmt.Sprintf("PRIVATE-ed25519-%d", rs.keygens))},
				{Name: "dropbear_rsa_host_key", Data: []byte(fmt.Sprintf("PRIVATE-rsa-%d", rs.keygens))}}, nil
		},
	})
	return r, rs
}

func (rs *rSide) head(t *testing.T) (string, *rstore.Auth, *rstore.Cfg) {
	t.Helper()
	b, a, c, err := rstore.ReadHead(rs.root)
	if err != nil {
		t.Fatal(err)
	}
	return b, a, c
}

func noV1(t *testing.T, r *rig) {
	t.Helper()
	if rec, _, _ := provstore.LoadOverlay(r.n.P); rec.State != provstore.Unclaimed {
		t.Fatalf("the v1 overlay record changed: %s", rec.State)
	}
	if len(r.sys.persisted) != 0 || r.sys.saves != 0 || r.sys.locked != "" {
		t.Fatalf("v1 path ran: persisted %d saves %d locked %q", len(r.sys.persisted), r.sys.saves, r.sys.locked)
	}
}

func TestSL3ClaimCommitsR(t *testing.T) {
	r, rs := rRig(t)
	c, res := r.claim()
	if c != OK {
		t.Fatalf("claim code %d", c)
	}
	pwv, _ := res.Get(3)
	pw, _ := pwv.(string)
	opv, _ := res.Get(4)
	op, _ := opv.([]byte)
	in, _ := res.Get(5)
	down, _ := res.Get(6)
	tag, _ := res.Get(1)
	if len(pw) != 24 || len(op) != 32 || down != uint64(150) || in == nil || len(tag.([]byte)) != 32 {
		t.Fatalf("reply: pw %d op %d reboot_in %v down %v", len(pw), len(op), in, down)
	}
	base, a, cf := rs.head(t)
	if a == nil || !bytes.HasPrefix([]byte(base), []byte("gen 1 ")) {
		t.Fatalf("HEAD %q", base)
	}
	rec, err := provstore.Decode(a.Record)
	if err != nil || rec.State != provstore.Claimed || len(rec.Owners) != 1 || !bytes.Equal(rec.Owners[0].Pub, pub(r.owner)) ||
		!bytes.Equal(rec.Owners[0].TagKey, tag.([]byte)) || rec.ClaimedCounter != 1 || !rec.RadioManaged {
		t.Fatalf("record %+v %v", rec, err)
	}
	if want, _ := r.sys.CryptPassword(pw); a.Root != want {
		t.Fatal("auth.root is not the hash of the password handed out")
	}
	if a.LastOp == nil || a.LastOp.Kind != "claim" || a.LastOp.Result != "pending" || a.LastOp.Gen != 1 ||
		a.LastOp.CommitBootID != sl3Boot || !bytes.Equal(a.LastOp.Op, op) {
		t.Fatalf("last_op %+v", a.LastOp)
	}
	if cf.Country != "US" || cf.Channel != "28" || len(a.SSHKeys) != 1 || a.SSHKeys[0] != rs.seedKeys[0] {
		t.Fatalf("seed: cfg %+v keys %v", cf, a.SSHKeys)
	}
	deadline := time.Now().Add(2 * time.Second)
	for rs.reboots.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if rs.reboots.Load() != 1 {
		t.Fatalf("reboots %d", rs.reboots.Load())
	}
	noV1(t, r)
	// the first commit wrote the identity stage 1 requires (found on 47ee: without it the claim locks the node)
	if b, err := os.ReadFile(filepath.Join(rs.root, "v2", "identity", "node_id")); err != nil || string(b) != r.ks.DeviceID()+"\n" {
		t.Fatalf("identity/node_id %q %v", b, err)
	}
	if v := rstore.Stage1(rs.root, func() (string, error) { return r.ks.DeviceID(), nil }); v.Code != rstore.Valid || v.Gen != 1 {
		t.Fatalf("stage 1 after the claim: %+v", v)
	}
	// a second claim is refused and changes nothing
	if c, _ := r.claim(); c == OK {
		t.Fatal("a second claim was accepted")
	}
	if b2, _, _ := rs.head(t); b2 != base {
		t.Fatalf("HEAD moved: %q", b2)
	}
}

// C4 (N66 / N67): a generation S11 could not plan is never committed.
func TestSL3ClaimPlanFailure(t *testing.T) {
	r, rs := rRig(t)
	rs.planErr = errors.New("a member node without a mesh interface")
	if c, _ := r.claim(); c != EState {
		t.Fatalf("code %d (want EState)", c)
	}
	if b, a, _ := rs.head(t); a != nil || b != "factory 0" || rs.reboots.Load() != 0 {
		t.Fatalf("R changed or reboot: %q %d", b, rs.reboots.Load())
	}
	noV1(t, r)
}

// C5 (N69): p5 cannot be written → EStorage, no pending, no reboot.
func TestSL3ClaimReadOnlyP5(t *testing.T) {
	r, rs := rRig(t)
	rs.ro = true
	if c, _ := r.claim(); c != EStorage {
		t.Fatalf("code %d (want EStorage)", c)
	}
	if b, a, _ := rs.head(t); a != nil || b != "factory 0" || rs.reboots.Load() != 0 {
		t.Fatalf("R changed or reboot: %q", b)
	}
	noV1(t, r)
}

// The seed (live non-member country / channel) cannot be read: nothing is committed.
func TestSL3ClaimSeedFailure(t *testing.T) {
	r, rs := rRig(t)
	rs.seedErr = errors.New("uci: no morse radio")
	if c, _ := r.claim(); c == OK {
		t.Fatal("claimed without a seed")
	}
	if b, _, _ := rs.head(t); b != "factory 0" {
		t.Fatalf("R changed: %q", b)
	}
}

// #255 (45d7, 2026-12-14: a board without a HaLow module refused the claim with code 21 and the App said 「約一分鐘後再
// 試」): the seed fails because the node has no mesh interface on a HaLow radio — a state that does not go away by
// itself. The reply carries reason 29 (219-protocol.cddl), which provd passes on as E_REJECTED{2: 29}; any other seed
// failure stays without a reason. Negative control: on main 290a333f the body has no reason.
func TestSL3ClaimNoMeshRadioReason(t *testing.T) {
	r, rs := rRig(t)
	rs.seedErr = fmt.Errorf("seed: %w", ckeys.ErrNoMeshRadio)
	c, body := r.claim()
	if why, _ := body.Get(1); c != EApply || why != uint64(ReasonNoMeshRadio) {
		t.Fatalf("code %d body %v (want EApply {1: %d})", c, body, ReasonNoMeshRadio)
	}
	if b, _, _ := rs.head(t); b != "factory 0" {
		t.Fatalf("R changed: %q", b)
	}
	r2, rs2 := rRig(t)
	rs2.seedErr = errors.New("uci: no morse radio")
	if c, body := r2.claim(); c == OK || len(body) != 0 {
		t.Fatalf("another seed failure: code %d body %v (want a failure without a reason)", c, body)
	}
}

// Every state-changing verb is on R (S4): none of them ever takes the v1 path on an R helper — a v1 write would be
// undone by the next S11. A malformed request to each is refused without touching the v1 record.
func TestSL3EveryChangeOnR(t *testing.T) {
	r, _ := rRig(t)
	r.n.R2Verdict = func() string { return "valid" }
	for v := range stateChanging {
		if !rVerbs[v] {
			t.Errorf("%s changes state but is not on R", v)
		}
		if c, _ := r.call(v, cbor.M(1, r.h, 2, []byte{0xa0})); c == OK {
			t.Fatalf("%s: a malformed request was accepted", v)
		}
	}
	noV1(t, r)
	// read-only verbs still answer
	if c, _ := r.call("nonce", cbor.M(1, r.h)); c != OK {
		t.Fatalf("nonce: %d", c)
	}
}

// R not readable yet (the helper retries opening it): the R verbs are refused with EStorage — never the v1 path.
func TestSL3NoStoreRefuses(t *testing.T) {
	r := newRig(t, provstore.Unclaimed)
	r.n.R2Verdict = func() string { return "f1" }
	r.n.SetR(RSource{})
	if c, _ := r.claim(); c != EStorage {
		t.Fatalf("claim without a store: code %d (want EStorage)", c)
	}
	noV1(t, r)
}

package node

// S8 (docs/design/255-s8-carried.md §3; trace §10) — N79, the claim's half: the node's SSH host keys are made by the
// helper inside the claim's commit. A request that fails its checks never runs the generator; a generator failure
// commits nothing; the reply and the helper's log carry no key byte; claim.replay keeps the keys R holds. ("A new
// claim after a factory reset gets new keys" needs T8: not in this release.) Negative control: on main 17bf538 the claim's generation has no host keys
// (TestSL3ClaimCommitsR's auth: HostKeys empty), so every new overlay gets keys dropbear makes itself.

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"testing"

	"batman-prov/cbor"
	"batman-prov/rstore"
)

func TestS8ClaimMakesHostKeys(t *testing.T) {
	r, rs := rRig(t)
	var logs []string
	r.n.Log = func(f string, a ...any) { logs = append(logs, fmt.Sprintf(f, a...)) }
	c, res := r.claim()
	if c != OK {
		t.Fatalf("claim code %d", c)
	}
	if rs.keygens != 1 {
		t.Fatalf("the generator ran %d times", rs.keygens)
	}
	_, a, _ := rs.head(t)
	if len(a.HostKeys) != 2 || a.HostKeys[0].Name != "dropbear_ed25519_host_key" || a.HostKeys[1].Name != "dropbear_rsa_host_key" ||
		!bytes.Equal(a.HostKeys[0].Data, []byte("PRIVATE-ed25519-1")) {
		t.Fatalf("host keys in R: %+v", a.HostKeys)
	}
	// #463 design v3 §5.1: the claim's commit carries the node's address (derived, or random without a MAC); the
	// hostname is still the carried commit's (§9-2)
	if a.Cont == nil || a.Cont.Hostname != "" || a.Cont.Addr == nil {
		t.Fatalf("the claim's commit: cont %+v (want an address group and no hostname)", a.Cont)
	}
	// one commit: the keys are in the claim's own generation, with its last_op
	if a.LastOp == nil || a.LastOp.Kind != "claim" || a.LastOp.Result != "pending" {
		t.Fatalf("last_op %+v", a.LastOp)
	}
	raw, _ := cbor.Encode(res)
	if bytes.Contains(raw, []byte("PRIVATE")) {
		t.Fatal("a host key is in the claim's reply")
	}
	if strings.Contains(strings.Join(logs, "\n"), "PRIVATE") {
		t.Fatal("a host key is in the helper's log")
	}
}

// A generator failure: the claim fails and nothing is committed (no "claimed but without keys" state).
func TestS8ClaimWithoutKeysCommitsNothing(t *testing.T) {
	for name, set := range map[string]func(rs *rSide){
		"generator error": func(rs *rSide) { rs.keygenErr = errors.New("dropbearkey: exit status 1") },
		"no keys":         func(rs *rSide) { rs.keygenNone = true },
		"a bad key name":  func(rs *rSide) { rs.keygenName = "../shadow" },
	} {
		r, rs := rRig(t)
		set(rs)
		if c, _ := r.claim(); c == OK {
			t.Fatalf("%s: the claim succeeded", name)
		}
		if base, a, _ := rs.head(t); a != nil || !strings.HasPrefix(base, "factory") {
			t.Fatalf("%s: R changed: %q", name, base)
		}
		if rs.reboots.Load() != 0 {
			t.Fatalf("%s: a reboot was scheduled", name)
		}
		// the generator works again: the same node can be claimed
		rs.keygenErr, rs.keygenNone, rs.keygenName = nil, false, ""
		if c, _ := r.claim(); c != OK {
			t.Fatalf("%s: the retried claim: %d", name, c)
		}
	}
	// not wired at all: refused, never a claim without keys
	r, rs := rRig(t)
	src := *r.n.r
	src.HostKeys = nil
	r.n.SetR(src)
	if c, _ := r.claim(); c == OK {
		t.Fatal("claimed without a generator")
	}
	if _, a, _ := rs.head(t); a != nil {
		t.Fatal("R changed")
	}
}

// Only a request that passed its checks reaches the generator: a stranger cannot make the node generate keys, and a
// request refused for storage, the seed or an OTA trial does not either. (A request refused by the C4 plan has run
// it: the plan needs the new generation, keys included.)
func TestS8GeneratorOnlyAfterTheChecks(t *testing.T) {
	r, rs := rRig(t)
	if c, _ := r.call("claim.verify", cbor.M(1, r.h, 2, make32(9), 3, pub(r.owner), 4, pub(r.enc), 5, make([]byte, 64))); c == OK {
		t.Fatal("a forged claim was accepted")
	}
	if rs.keygens != 0 {
		t.Fatal("the generator ran for a forged claim")
	}
	rs.ro = true
	if c, _ := r.claim(); c == OK || rs.keygens != 0 {
		t.Fatalf("read-only p5: code %d, generator calls %d", c, rs.keygens)
	}
	rs.ro = false
	rs.seedErr = errors.New("no mesh radio")
	if c, _ := r.claim(); c == OK || rs.keygens != 0 {
		t.Fatalf("seed error: code %d, generator calls %d", c, rs.keygens)
	}
	rs.seedErr = nil
	r.sys.trial = true
	if c, _ := r.claim(); c == OK || rs.keygens != 0 {
		t.Fatalf("OTA trial: code %d, generator calls %d", c, rs.keygens)
	}
	r.sys.trial = false
	rs.planErr = errors.New("S11 would lock down")
	if c, _ := r.claim(); c == OK {
		t.Fatal("a refused plan claimed")
	}
	if _, a, _ := rs.head(t); a != nil {
		t.Fatal("a refused plan left a generation")
	}
}

// claim.replay (the same owner claims again) keeps the keys R holds and does not run the generator.
func TestS8ReplayKeepsHostKeys(t *testing.T) {
	r, s := rRigClaimed(t)
	base, a, c, _ := s.head(t)
	a.HostKeys = []rstore.HostKey{{Name: "dropbear_ed25519_host_key", Data: []byte("PRIVATE-kept")}}
	if _, err := rstore.Commit(s.root, base, a, c); err != nil {
		t.Fatal(err)
	}
	s.reopen(t, r)
	calls := 0
	src := *r.n.r
	src.HostKeys = func() ([]rstore.HostKey, error) { calls++; return nil, errors.New("must not run") }
	r.n.SetR(src)
	if code, _ := r.replayBy(r.owner); code != OK {
		t.Fatalf("replay: %d", code)
	}
	_, a2, _, _ := s.head(t)
	if calls != 0 || len(a2.HostKeys) != 1 || !bytes.Equal(a2.HostKeys[0].Data, []byte("PRIVATE-kept")) {
		t.Fatalf("replay touched the host keys (generator calls %d): %+v", calls, a2.HostKeys)
	}
}

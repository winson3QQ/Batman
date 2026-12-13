//go:build test463

package node

// Trace: docs/design/463-trace.md §1 Z7, §3 W5, §4 R1-R3. Design: docs/design/463-address-plan-design-v3.md §5.5, §7.
// Written before the product code (build tag test463). On main 970a2e91 these do not build (RSource.EthMAC does not
// exist) — and with that field alone added, addr.repick is an unknown verb (ESchema) and a claim writes no address.
//
// The interface these tests fix for the implementation:
//   - RSource.EthMAC func() (net.HardwareAddr, error): eth0's MAC (the derivation's only input).
//   - addr.repick (owner-op, path "addr/repick", empty body): reply key 1 = the new node address (string); R's
//     auth.cont.addr is the new value and passes ckeys.ZoneOK; the hostname in R is kept.
//   - the claim writes auth.cont.addr = ckeys.DeriveAddr(EthMAC()) in the claim's own R write.

import (
	"errors"
	"net"
	"testing"

	"batman-prov/cbor"
	"batman-prov/ckeys"
)

var mac47ee = net.HardwareAddr{0xd8, 0x3a, 0xdd, 0xf8, 0x47, 0xee}

func withMAC(r *rig, m net.HardwareAddr, err error) {
	r.n.mu.Lock()
	r.n.r.EthMAC = func() (net.HardwareAddr, error) { return m, err }
	r.n.mu.Unlock()
}

// R1 + R2: the owner re-picks: R gets a new value that passes ZoneOK, the reply names it; another key is refused and
// R does not move.
func TestRepickOwnerWritesR(t *testing.T) {
	r, s := rRigClaimed(t)
	withMAC(r, mac47ee, nil)
	_, before, _, _ := s.head(t)
	var was string
	if before.Cont != nil && before.Cont.Addr != nil {
		was = before.Cont.Addr.IPAddr
	}
	if c, _ := r.op("addr.repick", "addr/repick", cbor.M(), newKey()); c == OK {
		t.Fatal("a key that is not the owner's re-picked the address")
	}
	if _, a, _, _ := s.head(t); a.Cont != nil && a.Cont.Addr != nil && a.Cont.Addr.IPAddr != was {
		t.Fatal("a refused re-pick changed R")
	}
	c, res := r.op("addr.repick", "addr/repick", cbor.M(), r.owner)
	if c != OK {
		t.Fatalf("owner re-pick: %d %v", c, res)
	}
	_, a, _, _ := s.head(t)
	if a.Cont == nil || a.Cont.Addr == nil || !ckeys.ZoneOK(a.Cont.Addr) {
		t.Fatalf("R after the re-pick: %+v", a.Cont)
	}
	if got := val(res, 1); got != a.Cont.Addr.IPAddr {
		t.Fatalf("the reply names %v, R holds %s", got, a.Cont.Addr.IPAddr)
	}
}

// R3: refused in a trial, while silenced, and after a committed factory reset; R does not move.
func TestRepickRefusals(t *testing.T) {
	r, s := rRigClaimed(t)
	withMAC(r, mac47ee, nil)
	r.sys.trial = true
	if c, _ := r.op("addr.repick", "addr/repick", cbor.M(), r.owner); c == OK {
		t.Fatal("re-pick in a trial")
	}
	r.sys.trial = false

	r2, s2, _ := silenceRig(t)
	withMAC(r2, mac47ee, nil)
	if c, _ := r2.op("silence.enter", "silence/enter", cbor.M(), r2.owner); c != OK {
		t.Fatalf("setup: silence.enter %d", c)
	}
	_, a0, _, _ := s2.head(t)
	if c, _ := r2.op("addr.repick", "addr/repick", cbor.M(), r2.owner); c == OK {
		t.Fatal("re-pick while silenced")
	}
	if _, a1, _, _ := s2.head(t); !a0.Cont.Equal(a1.Cont) {
		t.Fatal("a refused re-pick (silence) changed R")
	}

	if c, _ := r.factoryReset(r.owner); c != OK { // the owner's factory reset (r.reset() is root_password.reset)
		t.Fatalf("setup: factory reset %d", c)
	}
	if c, _ := r.op("addr.repick", "addr/repick", cbor.M(), r.owner); c == OK {
		t.Fatal("re-pick after a committed factory reset (F6 R1)")
	}
	_ = s
}

// W5: the claim (claim.verify on an unclaimed node on R) writes the derived address in the claim's own R write.
// (An earlier draft went through claim.replay, which only resets the root password and writes no claim generation —
// it proved nothing; corrected before the code.)
func TestClaimWritesDerivedAddr(t *testing.T) {
	r, rs := rRig(t)
	withMAC(r, mac47ee, nil)
	if c, _ := r.claim(); c != OK {
		t.Fatalf("claim: %d", c)
	}
	_, a, _ := rs.head(t)
	want, _ := ckeys.DeriveAddr(mac47ee)
	if a == nil || a.Cont == nil || a.Cont.Addr == nil || a.Cont.Addr.IPAddr != want.IPAddr || a.Cont.Addr.DHCPStart != want.DHCPStart {
		t.Fatalf("after the claim R holds %+v, want the derived %+v", a, want)
	}
}

// Z7: no eth0 MAC at the claim -> a random value (the one fail-open), still ZoneOK, and the claim does not fail.
func TestClaimAddrNoMAC(t *testing.T) {
	r, rs := rRig(t)
	withMAC(r, nil, errors.New("no eth0"))
	if c, _ := r.claim(); c != OK {
		t.Fatalf("a claim failed because the MAC could not be read: %d", c)
	}
	_, a, _ := rs.head(t)
	if a == nil || a.Cont == nil || a.Cont.Addr == nil || !ckeys.ZoneOK(a.Cont.Addr) {
		t.Fatalf("no address, or not ZoneOK, after a claim without a MAC: %+v", a)
	}
}

// A1 (node half): status key 17 = the address the kernel has on br-ahwlan (RSource.KernAddr, the same reader the
// applier uses); owner and member both get it (an address is not a secret); a kernel that cannot be read = no key 17
// (the App then shows nothing, never a guess). On main: no RSource.KernAddr, no key 17.
func TestStatusKey17Addr(t *testing.T) {
	r, _ := rRigClaimed(t)
	var addrs []string
	var kerr error
	r.n.mu.Lock()
	r.n.r.KernAddr = func() ([]string, error) { return addrs, kerr }
	r.n.mu.Unlock()
	key17 := func(m cbor.Map) (any, bool) { return m.Get(uint64(17)) }
	addrs = []string{"10.41.72.239"}
	for _, owner := range []bool{true, false} {
		if v, ok := key17(r.n.sl3Status(owner)); !ok || v != "10.41.72.239" {
			t.Fatalf("owner=%v: key 17 = %v %v, want the kernel's address", owner, v, ok)
		}
	}
	addrs = []string{"10.41.167.68", "10.41.72.239"} // during an apply both can be up: the first one is sent
	if v, _ := key17(r.n.sl3Status(true)); v != "10.41.167.68" {
		t.Fatalf("two addresses: key 17 = %v", v)
	}
	addrs, kerr = nil, errors.New("ip failed")
	if v, ok := key17(r.n.sl3Status(true)); ok {
		t.Fatalf("an unreadable kernel still gave key 17 = %v", v)
	}
}

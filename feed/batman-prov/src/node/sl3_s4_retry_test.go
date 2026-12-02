package node

// Found on 47ee (build 52, SL-3 S4): after a close answered persisted=false (p5 busy / read-only, C3), the app's
// remedy is to send the request again. That retry found nothing left to change in the effective state and answered
// persisted=true while R still held the removed key (it would come back at the next reboot); a retried leave or
// owner.remove would be refused ("not a member", "no such owner"). A retry with nothing new to do now writes the
// pending closes (C2) and answers whether R has them. Written before the code.

import (
	"crypto/sha256"
	"strings"
	"testing"

	"batman-prov/cbor"
	"batman-prov/proto"
	"batman-prov/provstore"
)

func TestS4RetryAfterUnpersisted(t *testing.T) {
	r, s := rRigClaimed(t)
	const kA = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIAa a@phone"
	if c, _ := r.op("ssh_keys.set", "ssh_keys/set", cbor.M(1, []any{kA}), r.owner); c != OK {
		t.Fatal("add")
	}
	base, _, _, _ := s.head(t)
	// nothing pending: a no-op answers persisted=true and commits nothing
	if c, res := r.op("ssh_keys.set", "ssh_keys/set", cbor.M(1, []any{kA}), r.owner); c != OK || val(res, 7) != true {
		t.Fatalf("no-op: %d %v", c, res)
	}
	if b, _, _, _ := s.head(t); b != base {
		t.Fatal("a no-op committed")
	}
	s.ro = true
	if c, res := r.op("ssh_keys.set", "ssh_keys/set", cbor.M(1, []any{}), r.owner); c != OK || val(res, 7) != false {
		t.Fatalf("remove read-only: %d %v", c, res)
	}
	// the retry while p5 is still read-only: still not persisted
	if c, res := r.op("ssh_keys.set", "ssh_keys/set", cbor.M(1, []any{}), r.owner); c != OK || val(res, 7) != false {
		t.Fatalf("retry read-only: %d %v (must not claim persisted)", c, res)
	}
	s.ro = false
	c, res := r.op("ssh_keys.set", "ssh_keys/set", cbor.M(1, []any{}), r.owner)
	if c != OK || val(res, 7) != true {
		t.Fatalf("retry writable: %d %v", c, res)
	}
	if _, a, _, _ := s.head(t); strings.Contains(strings.Join(a.SSHKeys, "|"), kA) {
		t.Fatal("persisted=true but R still has the removed key")
	}
}

func TestS4RetryLeaveAndOwnerRemove(t *testing.T) {
	r, s := rRigClaimed(t)
	k2, e2 := newKey(), newKey()
	se, _ := proto.SignES256(k2, append([]byte(proto.LabelOwnerEnc), pub(e2)...))
	if c, _ := r.op("owner.add", "owner/add", cbor.M(1, pub(k2), 2, pub(e2), 3, se), r.owner); c != OK {
		t.Fatal("owner.add")
	}
	if c, _ := r.op("net.apply", "network/join", joinBody(r.v1Net()), r.owner); c != OK {
		t.Fatal("join")
	}
	s.rebooted(t, r)
	s.ro = true
	kid := sha256.Sum256(pub(k2))
	if c, res := r.op("owner.remove", "owner/remove", cbor.M(1, kid[:]), r.owner); c != OK || val(res, 7) != false {
		t.Fatalf("owner.remove read-only: %d %v", c, res)
	}
	if c, res := r.op("network.leave", "network/leave", cbor.M(), r.owner); c != OK || val(res, 7) != false {
		t.Fatalf("leave read-only: %d %v", c, res)
	}
	s.ro = false
	if c, res := r.op("network.leave", "network/leave", cbor.M(), r.owner); c != OK || val(res, 7) != true {
		t.Fatalf("leave retried: %d %v", c, res)
	}
	_, _, _, rec := s.head(t)
	if rec.State != provstore.Claimed || len(rec.Owners) != 1 {
		t.Fatalf("R after the retry: %s, %d owners (want claimed, 1: both closes written)", rec.State, len(rec.Owners))
	}
	// nothing pending any more: an owner already removed (and persisted) is refused as before
	if c, _ := r.op("owner.remove", "owner/remove", cbor.M(1, kid[:]), r.owner); c != EForbidden {
		t.Fatalf("owner.remove with nothing pending: %d", c)
	}
	// a never-member node: leave is still refused
	r2, _ := rRigClaimed(t)
	if c, _ := r2.op("network.leave", "network/leave", cbor.M(), r2.owner); c != EForbidden {
		t.Fatalf("leave on a node that never joined: %d", c)
	}
	// an owner that never was: still refused
	other := sha256.Sum256(pub(newKey()))
	if c, _ := r.op("owner.remove", "owner/remove", cbor.M(1, other[:]), r.owner); c != EForbidden {
		t.Fatalf("removing an unknown owner: %d", c)
	}
}

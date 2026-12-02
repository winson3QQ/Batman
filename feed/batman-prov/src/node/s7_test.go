package node

// SL-3 S7 N73 (pr3-plan "S7 inventory" W3): the v1 path is gone. A helper whose R is not wired — the start-up window
// before SetR, or a helper that never wires it — refuses every state change (EState) and answers nothing that needs
// the record (EStorage); only nonce answers. Nothing is written: no p5, no overlay record. Negative control: on
// 0469e4f the v1 dispatch claimed this node (code 0, overlay record claimed, a p5 persist).

import (
	"os"
	"testing"

	"batman-prov/cbor"
	"batman-prov/provstore"
)

func TestS7NoRNoStateChange(t *testing.T) {
	r := newRig(t, provstore.Unclaimed)
	recBefore, _ := os.ReadFile(r.n.P.Record())
	if c, _ := r.claim(); c != EState {
		t.Fatalf("claim without R: code %d (want EState)", c)
	}
	for _, v := range []struct {
		verb, typ string
		body      cbor.Map
	}{
		{"ssh_keys.set", "ssh_keys/set", cbor.M(1, []any{"ssh-ed25519 AAAAx o"})},
		{"root_password.reset", "root_password/reset", cbor.M()},
		{"network.leave", "network/leave", cbor.M()},
		{"settings.set", "settings/set", cbor.M(10, "US")},
		{"silence.enter", "silence/enter", cbor.M()},
	} {
		if c, _ := r.call(v.verb, cbor.M(1, r.h, 2, r.envelope(v.typ, v.body, r.owner))); c != EState {
			t.Fatalf("%s without R: code %d (want EState)", v.verb, c)
		}
	}
	if c, _ := r.call("info.state", cbor.M()); c != EStorage {
		t.Fatalf("info.state without R: code %d (want EStorage)", c)
	}
	if c, _ := r.call("nonce", cbor.M(1, r.h)); c != OK {
		t.Fatalf("nonce without R: code %d", c)
	}
	if len(r.sys.persisted) != 0 || r.sys.saves != 0 {
		t.Fatalf("written without R: persisted %v, saves %d", r.sys.persisted, r.sys.saves)
	}
	if recAfter, _ := os.ReadFile(r.n.P.Record()); string(recAfter) != string(recBefore) {
		t.Fatal("the overlay record changed")
	}
}

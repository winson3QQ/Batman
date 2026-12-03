package ckeys

// SL-3 S9 (trace N31): the carried settings (address group, hostname, SSH host keys) reach the desired state on a
// production rom exactly as on a bench rom — the rom only decides the lab keys of a node that is not valid.

import (
	"reflect"
	"testing"

	"batman-prov/provstore"
	"batman-prov/rstore"
)

func TestS9CarriedOnProductionRom(t *testing.T) {
	a := auth(t, provstore.Member)
	p, err := Compute(rstore.Valid, a, cfg(), prod)
	if err != nil {
		t.Fatal(err)
	}
	if p.Cont == nil || len(p.HostKeys) != 1 {
		t.Fatalf("production rom: carried settings missing: cont %v, %d host keys", p.Cont, len(p.HostKeys))
	}
	b, err := Compute(rstore.Valid, a, cfg(), bench)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(p.Cont, b.Cont) || !reflect.DeepEqual(p.HostKeys, b.HostKeys) {
		t.Fatalf("carried settings differ by rom: production %+v / %d keys, bench %+v / %d keys", p.Cont, len(p.HostKeys), b.Cont, len(b.HostKeys))
	}
}

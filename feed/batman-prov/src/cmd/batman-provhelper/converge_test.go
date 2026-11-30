package main

// The composition of the carried keys in the helper (design §6.1, §6.3): valid reads the working copy, other verdicts
// never do; uci (doors) before files (root's field last); any failure is returned (converge locks down); the log
// holds no secret. Written before the code (TDD, owner 2026-11-30).

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"batman-prov/ckeys"
	"batman-prov/provstore"
	"batman-prov/rstore"
)

type kcall struct {
	order []string
	logs  []string
}

func testKeys(c *kcall, loadErr, uciErr error) keyAppliers {
	rec := &provstore.Record{Generation: 1, State: provstore.Member, RadioManaged: true, ClaimedCounter: 1,
		Owners: []provstore.Owner{{Pub: make([]byte, 65), EncPub: make([]byte, 65), TagKey: make([]byte, 32)}},
		Net:    &provstore.Net{Config: []byte{0xd2}, Secrets: []byte{0xd2}, Version: 1, NetID: make([]byte, 16)}}
	rb, _ := rec.Encode()
	return keyAppliers{
		load: func() (*rstore.Auth, *rstore.Cfg, error) {
			c.order = append(c.order, "load")
			return &rstore.Auth{Record: rb, Root: "!", Mesh: &rstore.Mesh{Key: "SECRETmeshkey123", ID: "m"}},
				&rstore.Cfg{Country: "US", Channel: "42"}, loadErr
		},
		uci: func(d ckeys.Desired) (ckeys.UCIResult, error) {
			c.order = append(c.order, "uci")
			return ckeys.UCIResult{Changed: []string{"wireless.@wifi-iface[1].key"}}, uciErr
		},
		files: func(d ckeys.Desired) (int, error) { c.order = append(c.order, "files"); return 1, nil },
		log:   func(f string, a ...any) { c.logs = append(c.logs, fmt.Sprintf(f, a...)) },
	}
}

func TestKeysValidOrder(t *testing.T) {
	c := &kcall{}
	if err := testKeys(c, nil, nil).apply(rstore.Verdict{Code: rstore.Valid, Gen: 1}); err != nil {
		t.Fatal(err)
	}
	if strings.Join(c.order, ",") != "load,uci,files" {
		t.Fatalf("order %v", c.order)
	}
	for _, l := range c.logs {
		if strings.Contains(l, "SECRET") {
			t.Fatalf("secret in log: %q", l)
		}
	}
}

func TestKeysNonValidNeverLoads(t *testing.T) {
	for _, code := range []string{rstore.FactoryPending, "f1", rstore.F5, rstore.F7} {
		c := &kcall{}
		if err := testKeys(c, nil, nil).apply(rstore.Verdict{Code: code}); err != nil {
			t.Fatal(err)
		}
		if strings.Join(c.order, ",") != "uci,files" {
			t.Fatalf("%s: order %v", code, c.order)
		}
	}
}

func TestKeysFailuresReturned(t *testing.T) {
	c := &kcall{}
	if err := testKeys(c, errors.New("no work copy"), nil).apply(rstore.Verdict{Code: rstore.Valid}); err == nil || len(c.order) != 1 {
		t.Fatalf("load failure: %v %v", err, c.order)
	}
	c = &kcall{}
	if err := testKeys(c, nil, errors.New("uci")).apply(rstore.Verdict{Code: "f1"}); err == nil || strings.Join(c.order, ",") != "uci" {
		t.Fatalf("uci failure: %v %v", err, c.order)
	}
}

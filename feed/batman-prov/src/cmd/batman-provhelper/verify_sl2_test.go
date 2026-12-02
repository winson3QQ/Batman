package main

import (
	"errors"
	"testing"

	"batman-prov/ckeys"
	"batman-prov/rstore"
)

// SL-2 §6.1 read-back: verify re-plans the same carried keys without writing; anything left to write (uci or files)
// is a failed read-back; a uci read error is a failed read-back too (fail-closed).
func TestVerifyPassesOnlyWhenNothingLeft(t *testing.T) {
	cases := []struct {
		name      string
		uciLeft   []string
		uciErr    error
		filesLeft []string
		wantOK    bool
	}{
		{"nothing left", nil, nil, nil, true},
		{"uci left", []string{"wireless.@wifi-iface[1].key"}, nil, nil, false},
		{"files left", nil, nil, []string{"etc/shadow"}, false},
		{"uci unreadable", nil, errors.New("ckeys: uci wireless unreadable"), nil, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			kc := &kcall{}
			k := testKeys(kc, nil, nil)
			k.verifyUCI = func(d ckeys.Desired) (ckeys.UCIResult, error) { return ckeys.UCIResult{Changed: c.uciLeft}, c.uciErr }
			k.verifyFiles = func(d ckeys.Desired) ([]string, error) { return c.filesLeft, nil }
			for _, v := range []rstore.Verdict{{Code: rstore.Valid, Gen: 1}, {Code: rstore.F5, Reason: "internal"}} {
				err := k.verify(v)
				if (err == nil) != c.wantOK {
					t.Errorf("%s: verify err=%v, want ok=%v", v.Code, err, c.wantOK)
				}
			}
		})
	}
}

// The node's verify must never write: uci through a dry batch, files through Files{Dry: true}.
func TestNodeVerifyIsDry(t *testing.T) {
	k := nodeKeys(t.TempDir())
	if k.verifyUCI == nil || k.verifyFiles == nil {
		t.Fatal("node keys have no read-back wired")
	}
	if !ckeys.NodeDry.Dry {
		t.Fatal("node read-back files are not dry")
	}
}

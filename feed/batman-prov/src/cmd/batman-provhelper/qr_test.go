//go:build !prov_se

package main

import (
	"os"
	"path/filepath"
	"testing"

	"batman-prov/keystore"
	"batman-prov/provstore"
)

// prov-unit-auth (254-p1-impl §5.1) "qr limits": the claim QR (device id + claim secret) is printed only for an
// unclaimed node. SL-3 S7: "unclaimed" is this boot's settled R verdict f1 (the claim window), not the v1 overlay
// record — a claimed (valid), factory-pending, F5 or unsettled boot refuses. The identity loads in every case, so a
// refusal is qr's decision and not a missing identity.
func TestQRLimits(t *testing.T) {
	for _, c := range []struct {
		code string
		want int
	}{{"f1", 0}, {"valid", 1}, {"factory-pending", 1}, {"f5", 1}, {"", 1}} {
		root := t.TempDir()
		p := provstore.Paths{Dir: filepath.Join(root, "prov"), RunDir: filepath.Join(root, "run")}
		if c.code != "" {
			p.RunDir = settledRunDir(t, c.code)
		}
		os.MkdirAll(p.Dir, 0o700)
		if err := keystore.Generate(p.Identity()); err != nil {
			t.Fatal(err)
		}
		if _, err := keystore.Load(p.Identity()); err != nil {
			t.Fatalf("the identity does not load (%v) — the qr verdict would prove nothing", err)
		}
		if got := qr(p); got != c.want {
			t.Errorf("qr on a %q boot: rc %d, want %d", c.code, got, c.want)
		}
	}
	// no identity: refused even in the claim window
	if got := qr(provstore.Paths{Dir: filepath.Join(t.TempDir(), "none"), RunDir: settledRunDir(t, "f1")}); got != 1 {
		t.Errorf("qr without an identity: rc %d, want 1", got)
	}
}

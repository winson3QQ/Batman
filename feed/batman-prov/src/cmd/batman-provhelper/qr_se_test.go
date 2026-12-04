//go:build prov_se

package main

import (
	"testing"

	"batman-prov/provstore"
)

// A chip node's claim secret cannot be read out of the chip, so the `qr` mode has nothing to print: it refuses,
// whatever the verdict and whatever lies in the overlay's identity directory (255-608b-impl.md §2.5).
func TestQRNotSupportedOnAChipBuild(t *testing.T) {
	d := t.TempDir()
	if rc := qr(provstore.Paths{Dir: d, RunDir: d}); rc != 1 {
		t.Fatalf("qr on a chip build: rc %d, want 1", rc)
	}
}

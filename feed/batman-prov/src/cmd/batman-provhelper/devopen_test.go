package main

import (
	"os"
	"path/filepath"
	"testing"
)

// #255 SL-2 (owner's rule 2026-12-01 via #255 ①: "/etc/batman-dev-open 在 v2.0 的處理"): a #255 image (batconverge in
// /rom or /etc) ignores the v1.6 dev-open marker — bench access is the bench rom's lab keys, not a file anyone with
// root can drop. A pre-#255 image keeps honouring it.
func TestDevOpenIgnoredOn255(t *testing.T) {
	d := t.TempDir()
	oldM, oldB := devOpenMarker, batconvergeMarkers
	t.Cleanup(func() { devOpenMarker, batconvergeMarkers = oldM, oldB })
	devOpenMarker = filepath.Join(d, "batman-dev-open")
	rom, etc := filepath.Join(d, "rom-batconverge"), filepath.Join(d, "etc-batconverge")
	batconvergeMarkers = []string{rom, etc}
	stagedMust(t, os.WriteFile(devOpenMarker, nil, 0o644))
	if !devOpen() {
		t.Fatal("pre-#255 image with the marker: not dev-open")
	}
	for _, m := range []string{rom, etc} {
		stagedMust(t, os.WriteFile(m, nil, 0o644))
		if devOpen() {
			t.Fatalf("#255 image (%s): dev-open honoured", filepath.Base(m))
		}
		os.Remove(m)
	}
	// the helper's Sys answers the same (node.go legacy check)
	if !(realSys{}).DevOpen() {
		t.Fatal("realSys.DevOpen: marker on a pre-#255 image not honoured")
	}
	stagedMust(t, os.WriteFile(rom, nil, 0o644))
	if (realSys{}).DevOpen() {
		t.Fatal("realSys.DevOpen honours the marker on a #255 image")
	}
}

//go:build !prov_test

package seam

import "testing"

// A release build carries no marker and says it has no seams. Documentation more than proof: the real guarantee is
// the firmware build gate (check-prov-test-gate.sh: no prov_test tag, no marker in the shipped helper).
func TestReleaseHasNoSeams(t *testing.T) {
	if Marker != "" || Enabled {
		t.Fatalf("release build: Marker %q Enabled %v", Marker, Enabled)
	}
}

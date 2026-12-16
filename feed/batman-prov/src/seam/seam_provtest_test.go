//go:build prov_test

package seam

import (
	"os"
	"testing"
)

func TestMarker(t *testing.T) {
	if Marker != "BATMAN_PROV_TEST_BUILD_7f3a" || !Enabled {
		t.Fatalf("prov_test build: Marker %q Enabled %v", Marker, Enabled)
	}
}

// The seam directory is the root-only tmpfs path the se-fail seam and the harness (scripts/node/prov-p9-254.sh,
// prov-undo-lib-254.sh, prov-wbox-254.sh) agree on.
func TestDirIsTheAgreedPath(t *testing.T) {
	if Dir != "/tmp/run/batman-prov-test" {
		t.Fatalf("Dir = %q", Dir)
	}
}

// The prov_test unit tests run as root (code review r3 B-M1).
func TestMain(m *testing.M) {
	SafeForTests()
	os.Exit(m.Run())
}

// A *.test binary is safe by init alone, before any TestMain (code review r4 A-m2 / B-m1): undo the TestMain call,
// run init's check again, and the switch is back on.
func TestSafeForTestsByInit(t *testing.T) {
	safe = false
	defer func() { safe = true }()
	if IsSafeForTests() {
		t.Fatal("IsSafeForTests with the switch off")
	}
	markTestBinary()
	if !IsSafeForTests() {
		t.Fatalf("init did not make %q safe", os.Args[0])
	}
}

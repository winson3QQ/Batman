//go:build prov_test

// Package seam holds what the test-only seams of batman-provhelper share (docs/design/254-h23-harness.md §4.1, §15).
// This file is compiled ONLY with -tags prov_test; the release build gets seam_release.go, which has no strings.
//
// What is left here: the build marker, the seam directory (the chip backend's one-shot "se-fail" file lives in it,
// cmd/batman-provhelper/sefail_s11_provtest.go) and the unit-test safety switch. The v1.6 killpoints (a file that made
// the helper reboot the node with sysrq "b" at a named point of a transaction) were removed with the v1.6 validation
// units that used them (#255): v2.0's commit is cut by power instead (on the device, and rstore's
// TestCommitCutAtEveryStep offline).
package seam

import (
	"os"
	"strings"
)

// Marker is printed by `batman-provhelper --version` (line 2) and logged first by --boot / the daemon. The build gate
// and preflight grep for it: it must exist only in prov_test builds.
const Marker = "BATMAN_PROV_TEST_BUILD_7f3a"

// Enabled reports whether this binary carries the test seams.
const Enabled = true

// Dir is the seam directory (root 0700 on the root-only run tmpfs, gone with every reboot). A var only so the unit
// tests can point it at a temp dir.
var Dir = "/tmp/run/batman-prov-test"

// safe is set by SafeForTests.
var safe bool

// SafeForTests marks a prov_test unit-test binary. The prov_test unit tests run as root (design §2.2). No seam left
// in this package can reboot the host; a seam that could must check IsSafeForTests and refuse to act on the real
// system when it is set (code review r3 B-M1, which this switch answered for the killpoints). A prov_test test
// package may call it from TestMain; init below already does it for every *.test binary.
func SafeForTests() { safe = true }

// A Go unit-test binary (".test") is made safe before any test runs, in every package that links this one — a
// package without its own TestMain included (code review r4 A-m2 / B-m1). The helper binary is not named *.test.
func init() { markTestBinary() }

func markTestBinary() {
	if strings.HasSuffix(os.Args[0], ".test") || strings.HasSuffix(os.Args[0], ".test.exe") {
		SafeForTests()
	}
}

// IsSafeForTests reports whether SafeForTests is in force (the unit tests of other packages assert it).
func IsSafeForTests() bool { return safe }

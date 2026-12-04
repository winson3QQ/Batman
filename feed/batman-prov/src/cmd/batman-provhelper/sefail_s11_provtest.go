//go:build prov_se && prov_test

package main

import (
	"path/filepath"

	"batman-prov/se608"
	"batman-prov/seam"
)

// seFailS11 is the white-box seam of docs/design/255-chip-backend.md §3.7: a one-shot file in the overlay (it
// survives the reboot, unlike the tmpfs killpoint file) makes this boot's S11 answer "chip not readable".
func seFailS11() bool { return consumeOneShot("/etc/batman-prov-test/se-fail-s11", 0) }

// seFailOwner is who must own the seam directory: root. A variable for the unit test only.
var seFailOwner uint32

// armSEFail is the other white-box seam (docs/design/255-chip-backend.md §3.7 row 3, 255-608b-impl.md §2.2): a
// one-shot file "se-fail" next to the killpoint file (seam.Dir: tmpfs, root 0700, so it is gone after a reboot and
// only the daemon reads it) holding a count makes the next <count> chip sequences of THIS helper process answer "no
// response". It is a file of its own because the killpoint file carries exactly one name. The file is consumed, so
// the helper's next start reads the chip again.
func armSEFail() {
	if b, ok := takeOneShot(filepath.Join(seam.Dir, "se-fail"), seFailOwner); ok {
		if n := seFailCount(b); n > 0 {
			se608.FailSequences(n)
			logf("se-fail seam: the next %d chip sequences fail", n)
		}
	}
}

//go:build prov_se && prov_test

package main

// seFailS11 is the white-box seam of docs/design/255-chip-backend.md §3.7: a one-shot file in the overlay (it
// survives the reboot, unlike the tmpfs killpoint file) makes this boot's S11 answer "chip not readable".
func seFailS11() bool { return consumeOneShot("/etc/batman-prov-test/se-fail-s11", 0) }

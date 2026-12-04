//go:build prov_se

package main

// #255 chip backend, slice 1 (docs/design/255-chip-backend.md §3.2): the live identity of a chip node is what the
// chip says — SHA-256(slot 1 public key, SEC1 65 bytes)[:9] in hex, the same rule as the file backend's node id.
// rstore.Stage1 compares it with R's node_id: equal = as R says, different = f5 identity, not readable = f5
// identity-lost. Only chip builds (prov_se) carry this file: a file image must not link the chip driver at all
// (cmd/deps_test.go).

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"batman-prov/se608"
)

// §3.2 step 3: ten tries one second apart (about 10 s, well inside stage 1's 60 s limit, so the reason never turns
// into "internal"). One try is one open, one lock attempt, one wake and one GenKey(public); the driver's own polling
// caps bound it.
const (
	chipIDTries = 10
	chipIDWait  = time.Second
)

type chipIDDeps struct {
	// open opens the bus and takes the chip lock without blocking (§3.5); release gives both back.
	open  func() (bus se608.Bus, release func(), err error)
	sleep func(time.Duration)
	// fail is the white-box seam (§3.7): true = this boot answers "not readable". nil outside prov_test builds.
	fail func() bool
	log  func(string, ...any)
}

// nodeIDOfPub is the node id of a P-256 public key given as X ‖ Y (what the chip returns).
func nodeIDOfPub(pub [64]byte) string {
	s := sha256.Sum256(append([]byte{0x04}, pub[:]...))
	return hex.EncodeToString(s[:9])
}

// chipNodeID is the liveID of a chip image.
func chipNodeID(d chipIDDeps) func() (string, error) {
	return func() (string, error) {
		if d.fail != nil && d.fail() {
			return "", errors.New("chip: not read (se-fail-s11 test seam)")
		}
		var last error
		for i := 1; i <= chipIDTries; i++ {
			id, err := readChipID(d)
			if err == nil {
				if i > 1 {
					d.log("chip: identity read at try %d (earlier: %v)", i, last)
				}
				return id, nil
			}
			last = err
			if i < chipIDTries {
				d.sleep(chipIDWait)
			}
		}
		return "", fmt.Errorf("chip: no identity after %d tries: %w", chipIDTries, last)
	}
}

func readChipID(d chipIDDeps) (string, error) {
	bus, release, err := d.open()
	if err != nil {
		return "", err
	}
	defer release()
	var pub [64]byte
	err = se608.New(bus).Do(func(s *se608.Session) (e error) {
		pub, e = s.PubKey(se608.SlotIdentity)
		return e
	})
	if err != nil {
		return "", err
	}
	return nodeIDOfPub(pub), nil
}

// consumeOneShot is the body of the se-fail-s11 seam: true when path is a regular file in a directory that only
// owner can write (0700, owned by owner) AND it could be removed. A file that cannot be removed does not count, so
// the seam can never fire on every boot.
func consumeOneShot(path string, owner uint32) bool {
	dir, err := os.Lstat(filepath.Dir(path))
	if err != nil || !dir.IsDir() || dir.Mode().Perm() != 0o700 {
		return false
	}
	if st, ok := dir.Sys().(*syscall.Stat_t); !ok || st.Uid != owner {
		return false
	}
	f, err := os.Lstat(path)
	if err != nil || !f.Mode().IsRegular() {
		return false
	}
	return os.Remove(path) == nil
}

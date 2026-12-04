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
	"strings"
	"syscall"
	"time"

	"batman-prov/se608"
)

// §3.2 step 3: ten tries one second apart, each try given at most two seconds — at worst 10 x 2 s + 9 x 1 s = 29 s,
// inside stage 1's 60 s limit, so a bus that hangs (SCL held low) still ends as f5 identity-lost and never as a
// killed child and "internal". A try that ran out of time is left behind: it still holds the bus and the chip lock,
// so the tries after it fail at the lock, and the process (the --stage1 child) ends right after.
const (
	chipIDTries   = 10
	chipIDWait    = time.Second
	chipIDAttempt = 2 * time.Second
)

var errChipTimeout = errors.New("chip: no answer within the time for one try")

type chipIDDeps struct {
	// open opens the bus and takes the chip lock without blocking (§3.5); release gives both back.
	open  func() (bus se608.Bus, release func(), err error)
	sleep func(time.Duration)
	// after is time.After (tests give a channel that never fires, or one that already has).
	after func(time.Duration) <-chan time.Time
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
			id, err := readChipIDBounded(d)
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

// readChipIDBounded is one try with its time limit.
func readChipIDBounded(d chipIDDeps) (string, error) {
	type result struct {
		id  string
		err error
	}
	done := make(chan result, 1)
	go func() {
		id, err := readChipID(d)
		done <- result{id, err}
	}()
	select {
	case r := <-done:
		return r.id, r.err
	case <-d.after(chipIDAttempt):
		return "", errChipTimeout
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
	_, ok := takeOneShot(path, owner)
	return ok
}

// takeOneShot is consumeOneShot that also returns the file's first bytes (at most 16), read before it is removed.
func takeOneShot(path string, owner uint32) ([]byte, bool) {
	dir, err := os.Lstat(filepath.Dir(path))
	if err != nil || !dir.IsDir() || dir.Mode().Perm() != 0o700 {
		return nil, false
	}
	if st, ok := dir.Sys().(*syscall.Stat_t); !ok || st.Uid != owner {
		return nil, false
	}
	f, err := os.Lstat(path)
	if err != nil || !f.Mode().IsRegular() {
		return nil, false
	}
	var b []byte
	if fh, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW, 0); err == nil {
		buf := make([]byte, 16)
		n, _ := fh.Read(buf)
		fh.Close()
		b = buf[:n]
	}
	if os.Remove(path) != nil {
		return nil, false
	}
	return b, true
}

// seFailCount reads the content of the se-fail seam file: a decimal count of at most six digits (1 to 999999), anything else is 0.
func seFailCount(b []byte) int {
	n := 0
	s := strings.TrimSpace(string(b))
	if s == "" || len(s) > 6 {
		return 0
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return 0
		}
		n = n*10 + int(c-'0')
	}
	return n
}

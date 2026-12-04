//go:build prov_se && prov_test

package main

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"batman-prov/se608"
	"batman-prov/se608/fakechip"
	"batman-prov/seam"
)

// The se-fail seam (docs/design/255-chip-backend.md §3.7 row 3, §18): the count in the one-shot file makes exactly
// that many chip sequences of this process fail with "no response"; the file is consumed; a file in a directory
// that is not the owner's 0700 is neither read nor removed.
func TestArmSEFail(t *testing.T) {
	oldDir, oldOwner := seam.Dir, seFailOwner
	t.Cleanup(func() { seam.Dir, seFailOwner = oldDir, oldOwner; se608.FailSequences(0) })
	seFailOwner = uint32(os.Getuid())
	chip, _, err := fakechip.NewBurned()
	if err != nil {
		t.Fatal(err)
	}
	dev := se608.New(chip)
	ask := func() error { return dev.Do(func(s *se608.Session) error { _, e := s.Revision(); return e }) }

	// a directory others can enter: not trusted, nothing happens
	open := filepath.Join(t.TempDir(), "open")
	if err := os.Mkdir(open, 0o755); err != nil {
		t.Fatal(err)
	}
	seam.Dir = open
	f := filepath.Join(open, "se-fail")
	os.WriteFile(f, []byte("3\n"), 0o600)
	armSEFail()
	if _, err := os.Stat(f); err != nil || ask() != nil {
		t.Fatalf("a file in a 0755 directory was used (stat %v)", err)
	}

	seam.Dir = filepath.Join(t.TempDir(), "closed") // 0700, ours
	if err := os.Mkdir(seam.Dir, 0o700); err != nil {
		t.Fatal(err)
	}
	f = filepath.Join(seam.Dir, "se-fail")
	os.WriteFile(f, []byte("3\n"), 0o600)
	armSEFail()
	if _, err := os.Stat(f); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the seam file is still there: %v", err)
	}
	for i := 1; i <= 3; i++ {
		if err := ask(); !errors.Is(err, se608.ErrNoResponse) {
			t.Fatalf("sequence %d after arming 3: %v, want no response", i, err)
		}
	}
	if err := ask(); err != nil {
		t.Fatalf("the fourth sequence: %v, want the chip's answer", err)
	}
	armSEFail() // no file: nothing armed
	if err := ask(); err != nil {
		t.Fatalf("armed without a file: %v", err)
	}
	// a file that does not hold a count arms nothing, and is consumed all the same
	os.WriteFile(f, []byte("all\n"), 0o600)
	armSEFail()
	if err := ask(); err != nil {
		t.Fatalf("armed by a file without a count: %v", err)
	}
}

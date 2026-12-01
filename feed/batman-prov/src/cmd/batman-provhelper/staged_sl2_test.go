package main

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// SL-2 design §6.1 / trace §8: the staged-changes check is fail-closed. A save dir that cannot be looked at (Lstat
// error other than "does not exist") counts as untrusted, never as "nothing staged"; a 0-byte delta (what uci commit
// leaves: delta.c:341-342, 47ee /tmp/.uci, qemu golden with -t) is not staged.
func TestUCIStagedInFailsClosedOnLookupError(t *testing.T) {
	old := uciOwner
	uciOwner = uint32(os.Getuid())
	t.Cleanup(func() { uciOwner = old })
	d := t.TempDir()
	f := filepath.Join(d, "file")
	stagedMust(t, os.WriteFile(f, nil, 0o600))
	// ENOTDIR: a path through a regular file — not "absent", an error
	if got := uciStagedIn(filepath.Join(f, ".uci")); !reflect.DeepEqual(got, []string{"uci-savedir-untrusted"}) {
		t.Fatalf("Lstat ENOTDIR: got %v, want untrusted", got)
	}
}

func TestUCIStagedInZeroByteIsNotStaged(t *testing.T) {
	old := uciOwner
	uciOwner = uint32(os.Getuid())
	t.Cleanup(func() { uciOwner = old })
	d := filepath.Join(t.TempDir(), ".uci")
	stagedMust(t, os.Mkdir(d, 0o700))
	stagedMust(t, os.WriteFile(filepath.Join(d, "wireless"), nil, 0o644))
	stagedMust(t, os.WriteFile(filepath.Join(d, "firewall"), nil, 0o644))
	if got := uciStagedIn(d); got != nil {
		t.Fatalf("0-byte deltas: got %v, want none staged", got)
	}
}

func stagedMust(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

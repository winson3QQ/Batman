package rstore

// SL-3 S7 D1 (design v7 §3: p5 /v2/identity/ holds a file node's identity, written once at the first boot): the v1 p5
// writers that carried it to a new slot's overlay go, so R holds the whole key set in /v2/identity/file/, written once
// as one directory rename (a cut write leaves no half set), never written over, read with the safe reader.
// Written before the code.

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

var fidNames = []string{"node.key", "ecdh.key", "node.cert", "claim.secret", "backend", "sn", "sha256"}

func fidSet() map[string][]byte {
	m := map[string][]byte{}
	for _, n := range fidNames {
		m[n] = []byte("content of " + n + "\n")
	}
	return m
}

func TestFileIdentityRoundTrip(t *testing.T) {
	r, v2 := factoryRoot(t, 0)
	if _, err := ReadFileIdentity(r, fidNames); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("absent set: %v (want ErrNotExist)", err)
	}
	want := fidSet()
	if err := WriteFileIdentity(r, want); err != nil {
		t.Fatal(err)
	}
	got, err := ReadFileIdentity(r, fidNames)
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range fidNames {
		if string(got[n]) != string(want[n]) {
			t.Fatalf("%s: %q", n, got[n])
		}
		st, _ := os.Stat(filepath.Join(v2, "identity", "file", n))
		if st.Mode().Perm() != 0o600 {
			t.Fatalf("%s mode %v", n, st.Mode())
		}
	}
	dt, _ := os.Stat(filepath.Join(v2, "identity", "file"))
	if dt.Mode().Perm() != 0o700 {
		t.Fatalf("dir mode %v", dt.Mode())
	}
}

func TestFileIdentityNeverWrittenOver(t *testing.T) {
	r, _ := factoryRoot(t, 0)
	if err := WriteFileIdentity(r, fidSet()); err != nil {
		t.Fatal(err)
	}
	other := fidSet()
	other["node.key"] = []byte("another key\n")
	if err := WriteFileIdentity(r, other); err == nil {
		t.Fatal("a second write succeeded")
	}
	got, _ := ReadFileIdentity(r, fidNames)
	if string(got["node.key"]) != "content of node.key\n" {
		t.Fatalf("written over: %q", got["node.key"])
	}
}

func TestFileIdentityCutWriteLeavesNothing(t *testing.T) {
	r, v2 := factoryRoot(t, 0)
	tmp := filepath.Join(v2, "identity", ".file.tmp")
	os.MkdirAll(tmp, 0o700)
	os.WriteFile(filepath.Join(tmp, "node.key"), []byte("half"), 0o600) // a power cut before the rename
	if _, err := ReadFileIdentity(r, fidNames); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("cut write reads as %v (want ErrNotExist)", err)
	}
	if err := WriteFileIdentity(r, fidSet()); err != nil {
		t.Fatalf("write after a cut one: %v", err)
	}
	if _, err := os.Lstat(tmp); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("tmp left: %v", err)
	}
	if _, err := ReadFileIdentity(r, fidNames); err != nil {
		t.Fatal(err)
	}
}

func TestFileIdentityIncompleteIsNotAbsent(t *testing.T) {
	r, v2 := factoryRoot(t, 0)
	WriteFileIdentity(r, fidSet())
	os.Remove(filepath.Join(v2, "identity", "file", "claim.secret"))
	if _, err := ReadFileIdentity(r, fidNames); err == nil || errors.Is(err, os.ErrNotExist) {
		t.Fatalf("incomplete set: %v (want an error that is not ErrNotExist)", err)
	}
	// and it is not "absent" for a writer either: never replaced
	if err := WriteFileIdentity(r, fidSet()); err == nil {
		t.Fatal("an incomplete set was replaced")
	}
}

func TestFileIdentitySymlinkRefused(t *testing.T) {
	r, v2 := factoryRoot(t, 0)
	real := t.TempDir()
	for n, b := range fidSet() {
		os.WriteFile(filepath.Join(real, n), b, 0o600)
	}
	os.MkdirAll(filepath.Join(v2, "identity"), 0o700)
	if err := os.Symlink(real, filepath.Join(v2, "identity", "file")); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadFileIdentity(r, fidNames); err == nil {
		t.Fatal("a symlinked set was read")
	}
	os.Remove(filepath.Join(v2, "identity", "file"))
	os.MkdirAll(filepath.Join(v2, "identity", "file"), 0o700)
	for n, b := range fidSet() {
		os.WriteFile(filepath.Join(v2, "identity", "file", n), b, 0o600)
	}
	os.Remove(filepath.Join(v2, "identity", "file", "sn"))
	os.Symlink(filepath.Join(real, "sn"), filepath.Join(v2, "identity", "file", "sn"))
	if _, err := ReadFileIdentity(r, fidNames); err == nil {
		t.Fatal("a symlinked file was read")
	}
}

func TestFileIdentityWriteRefusesUnknownNames(t *testing.T) {
	r, _ := factoryRoot(t, 0)
	m := fidSet()
	m["../escape"] = []byte("x")
	if err := WriteFileIdentity(r, m); err == nil {
		t.Fatal("a name with a path was written")
	}
}

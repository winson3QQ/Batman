package rstore

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// EnsureIdentity writes /v2/identity/node_id = id (0600, in a 0700 directory, fsynced) when it is absent; an
// existing one is never written over. Stage 1 requires it for any generation (checkIdentity); a new card has only a
// factory HEAD (scripts/r-factory-head.sh), so the first commit (the claim) creates it. The caller holds helper.flock
// with p5 mounted read-write, before the commit point.
func EnsureIdentity(root, id string) error {
	if id == "" || strings.ContainsAny(id, "\n/\x00") {
		return errors.New("rstore: bad identity")
	}
	d := filepath.Join(root, "v2", "identity")
	p := filepath.Join(d, "node_id")
	if _, err := os.Lstat(p); err == nil {
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := os.Mkdir(d, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
		return err
	}
	if st, err := os.Lstat(d); err != nil || !st.IsDir() {
		return errors.New("rstore: identity is not a directory")
	}
	if err := writeNew(p, []byte(id+"\n")); err != nil {
		return err
	}
	if err := fsyncDir(d); err != nil {
		return err
	}
	return fsyncDir(filepath.Join(root, "v2"))
}

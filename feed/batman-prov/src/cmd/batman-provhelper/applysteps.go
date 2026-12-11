package main

// The helper's own small steps of a runtime apply (#255, docs/design/255-radio-owner-design-v3.md §5.1 H2, §5.2).

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"

	"batman-prov/ckeys"
	"batman-prov/rstore"
)

// uciSaveDirClean is H2 (a) and the staged check of A6 / A9 (e): uci's save directory exists as root's own 0700
// directory and holds no staged delta. A directory that does not exist is made first: uciStagedIn takes "missing"
// as clean, which would let another process make it right after the check; once root has made it, the sticky bit of
// its parent keeps anybody else from replacing it. nil = clean.
func uciSaveDirClean(dir string) error {
	if _, err := os.Lstat(dir); errors.Is(err, fs.ErrNotExist) {
		if err := os.Mkdir(dir, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
			return fmt.Errorf("uci save directory: %v", err)
		}
	}
	if _, err := os.Lstat(dir); err != nil {
		return fmt.Errorf("uci save directory: %v", err)
	}
	if st := uciStagedIn(dir); len(st) > 0 {
		return fmt.Errorf("staged uci changes [%s]", strings.Join(st, " ")) // package names only
	}
	return nil
}

// lockAccessFiles is F1: root's password field and authorized_keys as the locked plan has them, through access (the
// node: ckeys.Node.ApplyAccess). No uci: a commit on a failure path would write whatever is staged at that moment.
func lockAccessFiles(rom ckeys.Rom, access func(root string, keys []string) error) error {
	d, err := ckeys.Compute(rstore.F5, nil, nil, rom)
	if err != nil {
		return err
	}
	return access(d.Root, d.SSHKeys)
}

package rstore

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// A file node's identity in R (SL-3 S7 D1; design v7 §3 "p5:/v2/identity/ — file node: written once at the first
// boot"): /v2/identity/file/ holds keystore's files and their sha256 list. It is written once, as one directory
// rename (identity/.file.tmp -> identity/file), so a cut write leaves no half set; it is never written over. The
// overlay's /etc/batman-prov/identity is a copy the helper rewrites from it at every start. Only the helper writes it,
// under helper.flock with p5 mounted read-write.

const fileIdentityDir = "file"

// ReadFileIdentity reads every named file of /v2/identity/file/ with the safe reader. No directory (a cut write's
// .file.tmp does not count) is os.ErrNotExist; a directory that is a symlink, or lacks a file, is another error — an
// incomplete set is never "absent".
func ReadFileIdentity(root string, names []string) (map[string][]byte, error) {
	d := filepath.Join(root, "v2", "identity", fileIdentityDir)
	st, err := os.Lstat(d)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("rstore: no file identity: %w", os.ErrNotExist)
		}
		return nil, err
	}
	if !st.IsDir() {
		return nil, errors.New("rstore: identity/file is not a directory")
	}
	out := map[string][]byte{}
	for _, n := range names {
		b, err := readFile(filepath.Join(d, n))
		if err != nil {
			return nil, fmt.Errorf("rstore: identity/file/%s: %v", n, err) // %v: never ErrNotExist
		}
		out[n] = b
	}
	return out, nil
}

// WriteFileIdentity writes the set once: identity/.file.tmp (any leftover removed) gets every file (0600, fsynced),
// then is renamed to identity/file. An existing identity/file (complete or not) is never replaced.
func WriteFileIdentity(root string, files map[string][]byte) error {
	id := filepath.Join(root, "v2", "identity")
	final := filepath.Join(id, fileIdentityDir)
	if _, err := os.Lstat(final); err == nil {
		return errors.New("rstore: a file identity is already in R")
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	names := make([]string, 0, len(files))
	for n := range files {
		if n == "" || strings.ContainsAny(n, "/\x00") || n == "." || n == ".." {
			return fmt.Errorf("rstore: bad identity file name %q", n)
		}
		names = append(names, n)
	}
	if len(names) == 0 {
		return errors.New("rstore: empty identity")
	}
	sort.Strings(names)
	if err := os.Mkdir(id, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
		return err
	}
	if st, err := os.Lstat(id); err != nil || !st.IsDir() {
		return errors.New("rstore: identity is not a directory")
	}
	tmp := filepath.Join(id, ".file.tmp")
	if err := os.RemoveAll(tmp); err != nil {
		return err
	}
	if err := os.Mkdir(tmp, 0o700); err != nil {
		return err
	}
	for _, n := range names {
		if err := writeNew(filepath.Join(tmp, n), files[n]); err != nil {
			os.RemoveAll(tmp)
			return err
		}
	}
	if err := fsyncDir(tmp); err != nil {
		os.RemoveAll(tmp)
		return err
	}
	if err := os.Rename(tmp, final); err != nil {
		os.RemoveAll(tmp)
		return err
	}
	if err := fsyncDir(id); err != nil {
		return err
	}
	return fsyncDir(filepath.Join(root, "v2"))
}

package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"batman-prov/keystore"
	"batman-prov/rstore"
)

// identityFiles: what /v2/identity/file/ holds — keystore's files and their sha256 list.
var identityFiles = append(append([]string(nil), keystore.Files...), "sha256")

// idDeps is what ensureIdentity touches; nodeIdentityDeps wires the node, tests inject fakes.
type idDeps struct {
	overlay, root    string // /etc/batman-prov/identity; where mountRO / mountRW put p5
	lock             func() (func(), error)
	mountRO, mountRW func() (func(), error)
	trial            func() bool
	generate         func(dir string) error
	log              func(string, ...any)
}

// ensureIdentity (SL-3 S7 D1; design v7 §3 "p5:/v2/identity/ — file node: written once at the first boot") runs at
// every helper start, before keystore.Load, under helper.flock:
//   - R has the set -> it is the identity: checked (keystore.Load, id == R's node_id) and copied over the overlay;
//   - no set, factory HEAD, no node_id, not a trial, not a reset in progress -> a new card: generate once, write the
//     set and node_id into R, then the overlay;
//   - no set, R has a node_id (an R from before S7) -> the overlay's identity moves into R only when it IS node_id
//     (not on a trial, I-4: then it only serves);
//   - anything else (an incomplete set, a mismatch, a claimed R without a matching overlay, F2) -> an error: no
//     identity is made up, the helper serves nothing.
//
// R unreadable -> nothing is written; an overlay copy, if there is one, serves (the verdict refuses state changes).
func ensureIdentity(d idDeps) error {
	unlock, err := d.lock()
	if err != nil {
		return fmt.Errorf("identity: helper.flock: %v", err)
	}
	defer unlock()
	// a new overlay has no /etc/batman-prov at all (found on 02, a freshly flashed card; boot.Run used to make it)
	if err := os.MkdirAll(filepath.Dir(d.overlay), 0o700); err != nil {
		return fmt.Errorf("identity: %v", err)
	}
	rel, err := d.mountRO()
	if err != nil {
		if _, lerr := keystore.Load(d.overlay); lerr == nil {
			d.log("identity: R not readable (%v): the overlay copy serves", err)
			return nil
		}
		return fmt.Errorf("identity: R not readable (%v) and no overlay identity", err)
	}
	set, serr := rstore.ReadFileIdentity(d.root, identityFiles)
	nodeID, nerr := readNodeID(d.root)
	v := rstore.Stage1(d.root, func() (string, error) { return nodeID, nil })
	rel()
	if nerr != nil {
		return fmt.Errorf("identity: R node_id: %v", nerr)
	}
	switch {
	case serr == nil:
		return d.toOverlay(set, nodeID)
	case !errors.Is(serr, os.ErrNotExist):
		return fmt.Errorf("identity: R's set is unusable (%v): not replaced", serr)
	}

	// no set in R
	if nodeID == "" {
		if v.Code != rstore.FactoryPending || v.ResetPending {
			return fmt.Errorf("identity: no identity in R and R is not a new card's (%s %s): none made", v.Code, v.Reason)
		}
		if d.trial() {
			return errors.New("identity: a new card's identity is not made on a trial slot (I-4)")
		}
		gen := d.overlay + ".gen"
		os.RemoveAll(gen)
		if err := d.generate(gen); err != nil {
			return fmt.Errorf("identity: generate: %v", err)
		}
		defer os.RemoveAll(gen)
		k, err := keystore.Load(gen)
		if err != nil {
			return fmt.Errorf("identity: generated identity: %v", err)
		}
		set, err := readSet(gen)
		if err != nil {
			return err
		}
		if err := d.intoR(set, k.DeviceID(), true); err != nil {
			return err
		}
		d.log("identity: new card — identity %s made and written to R", k.DeviceID())
		return d.toOverlay(set, k.DeviceID())
	}
	k, lerr := keystore.Load(d.overlay)
	if lerr != nil || k.DeviceID() != nodeID {
		return fmt.Errorf("identity: R has node_id %s but no key set, and the overlay's identity is not it: identity-lost", nodeID)
	}
	if d.trial() {
		d.log("identity: R has no key set; the overlay's (= node_id) serves this trial boot, R is not written (I-4)")
		return nil
	}
	set, err = readSet(d.overlay)
	if err != nil {
		return err
	}
	if err := d.intoR(set, nodeID, false); err != nil {
		return err
	}
	d.log("identity: the overlay's identity (= R's node_id) moved into R")
	return nil
}

// readNodeID: R's /v2/identity/node_id, "" when absent.
func readNodeID(root string) (string, error) {
	b, err := rstore.ReadFile(filepath.Join(root, "v2", "identity", "node_id"))
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(b)), nil
}

func readSet(dir string) (map[string][]byte, error) {
	m := map[string][]byte{}
	for _, f := range identityFiles {
		b, err := rstore.ReadFile(filepath.Join(dir, f))
		if err != nil {
			return nil, fmt.Errorf("identity: %s: %v", f, err)
		}
		m[f] = b
	}
	return m, nil
}

// intoR writes the set (and node_id when withID) with p5 mounted read-write.
func (d idDeps) intoR(set map[string][]byte, id string, withID bool) error {
	rel, err := d.mountRW()
	if err != nil {
		return fmt.Errorf("identity: p5 cannot be written: %v", err)
	}
	defer rel()
	if err := rstore.WriteFileIdentity(d.root, set); err != nil {
		return fmt.Errorf("identity: write to R: %v", err)
	}
	if withID {
		if err := rstore.EnsureIdentity(d.root, id); err != nil {
			return fmt.Errorf("identity: node_id: %v", err)
		}
	}
	return nil
}

// toOverlay checks the set (a loadable identity whose id is R's node_id when R has one) and makes the overlay copy
// equal to it: written next to it, then swapped in by rename; an equal overlay is left alone.
func (d idDeps) toOverlay(set map[string][]byte, nodeID string) error {
	tmp := d.overlay + ".r"
	os.RemoveAll(tmp)
	if err := os.Mkdir(tmp, 0o700); err != nil {
		return fmt.Errorf("identity: %v", err)
	}
	defer os.RemoveAll(tmp)
	for f, b := range set {
		if err := os.WriteFile(filepath.Join(tmp, f), b, 0o600); err != nil {
			return fmt.Errorf("identity: %v", err)
		}
	}
	k, err := keystore.Load(tmp)
	if err != nil {
		return fmt.Errorf("identity: R's set does not load: %v", err)
	}
	if nodeID != "" && k.DeviceID() != nodeID {
		return fmt.Errorf("identity: R's set is %s, R's node_id is %s: not used", k.DeviceID(), nodeID)
	}
	if cur, err := readSet(d.overlay); err == nil && sameSet(cur, set) {
		return nil
	}
	old := d.overlay + ".old"
	os.RemoveAll(old)
	if err := os.Rename(d.overlay, old); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("identity: %v", err)
	}
	if err := os.Rename(tmp, d.overlay); err != nil {
		os.Rename(old, d.overlay)
		return fmt.Errorf("identity: %v", err)
	}
	os.RemoveAll(old)
	d.log("identity: overlay copy rewritten from R (%s)", k.DeviceID())
	return nil
}

func sameSet(a, b map[string][]byte) bool {
	for _, f := range identityFiles {
		if !bytes.Equal(a[f], b[f]) {
			return false
		}
	}
	return true
}

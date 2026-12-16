//go:build !prov_se

package main

// SL-3 S7 D1 (pr3-plan.md "S7 inventory"; design v7 §3): a file node's identity lives in R /v2/identity/file/ and the
// overlay copy is rewritten from it at every helper start, because the v1 path that carried it to a new slot's
// overlay (boot.Run / 96 restoring p5's v1 identity/) is gone. Written before the code.

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"batman-prov/keystore"
	"batman-prov/rstore"
)

type idRig struct {
	t               *testing.T
	root, overlay   string
	trial, roFail   bool
	rwMounts, lockN int
	generated       int
}

func newIDRig(t *testing.T) *idRig {
	d := t.TempDir()
	r := &idRig{t: t, root: filepath.Join(d, "p5"), overlay: filepath.Join(d, "etc", "identity")}
	os.MkdirAll(filepath.Join(r.root, "v2"), 0o700)
	os.MkdirAll(filepath.Dir(r.overlay), 0o700)
	return r
}

func (r *idRig) head(line2 string) {
	body := "batman-r 1\n" + line2 + "\n"
	s := sha256.Sum256([]byte(body))
	os.WriteFile(filepath.Join(r.root, "v2", "HEAD"), []byte(body+"sum "+hex.EncodeToString(s[:])[:16]+"\n"), 0o600)
}

func (r *idRig) deps() idDeps {
	return idDeps{
		overlay: r.overlay, root: r.root,
		lock: func() (func(), error) { r.lockN++; return func() {}, nil },
		mountRO: func() (func(), error) {
			if r.roFail {
				return nil, os.ErrPermission
			}
			return func() {}, nil
		},
		mountRW:  func() (func(), error) { r.rwMounts++; return func() {}, nil },
		trial:    func() bool { return r.trial },
		generate: func(dir string) error { r.generated++; return keystore.Generate(dir) },
		log:      func(string, ...any) {},
	}
}

func overlayID(t *testing.T, dir string) string {
	t.Helper()
	k, err := keystore.Load(dir)
	if err != nil {
		t.Fatalf("overlay identity: %v", err)
	}
	return k.DeviceID()
}

func rNodeID(r *idRig) string {
	b, _ := os.ReadFile(filepath.Join(r.root, "v2", "identity", "node_id"))
	return strings.TrimSpace(string(b))
}

const zeroSha = "0000000000000000000000000000000000000000000000000000000000000000"

// a new card: factory HEAD, nothing in R -> one identity, in R and in the overlay; the next start changes nothing
func TestS7IdentityGeneratedOnceOnFactory(t *testing.T) {
	r := newIDRig(t)
	r.head("factory 0")
	if err := ensureIdentity(r.deps()); err != nil {
		t.Fatal(err)
	}
	id := overlayID(t, r.overlay)
	if r.generated != 1 || rNodeID(r) != id {
		t.Fatalf("generated %d, node_id %q, overlay %q", r.generated, rNodeID(r), id)
	}
	if _, err := rstore.ReadFileIdentity(r.root, identityFiles); err != nil {
		t.Fatalf("R set: %v", err)
	}
	rw := r.rwMounts
	if err := ensureIdentity(r.deps()); err != nil {
		t.Fatal(err)
	}
	if r.generated != 1 || r.rwMounts != rw || overlayID(t, r.overlay) != id {
		t.Fatalf("second start: generated %d, rw mounts %d->%d", r.generated, rw, r.rwMounts)
	}
}

// an OTA's new slot (empty overlay) and an overlay with another identity both get R's
func TestS7IdentityOverlayRewrittenFromR(t *testing.T) {
	r := newIDRig(t)
	r.head("factory 0")
	ensureIdentity(r.deps())
	id := overlayID(t, r.overlay)
	os.RemoveAll(r.overlay) // the new slot
	r.trial = true          // its first boot is a trial: reading R is fine
	if err := ensureIdentity(r.deps()); err != nil || overlayID(t, r.overlay) != id {
		t.Fatalf("new slot: %v", err)
	}
	os.RemoveAll(r.overlay)
	keystore.Generate(r.overlay) // another identity in the overlay
	if err := ensureIdentity(r.deps()); err != nil || overlayID(t, r.overlay) != id {
		t.Fatalf("other overlay identity kept: %v", err)
	}
	if r.generated != 1 {
		t.Fatalf("generated %d", r.generated)
	}
}

// #255 (2026-12-17, the first-boot power cuts on 47ee could not hit this instant): power lost after the key set is in
// R and before node_id is written (identity.go: intoR = WriteFileIdentity, then EnsureIdentity) and before the overlay
// copy. The next start serves R's set (no second identity), stage 1 still reads a new card, and node_id is left to
// the claim, which writes it when absent (node/sl3.go Identity, rwrite.go; TestSL3ClaimCommitsR starts without one).
func TestS7IdentityCutBetweenSetAndNodeID(t *testing.T) {
	r := newIDRig(t)
	r.head("factory 0")
	if err := ensureIdentity(r.deps()); err != nil {
		t.Fatal(err)
	}
	id := overlayID(t, r.overlay)
	os.Remove(filepath.Join(r.root, "v2", "identity", "node_id")) // the cut: node_id not written yet
	os.RemoveAll(r.overlay)                                         // nor the overlay copy
	if err := ensureIdentity(r.deps()); err != nil {
		t.Fatalf("start after the cut: %v", err)
	}
	if got := overlayID(t, r.overlay); got != id {
		t.Fatalf("overlay %s, R's set is %s", got, id)
	}
	if r.generated != 1 {
		t.Fatalf("a second identity was made (generated %d)", r.generated)
	}
	if n := rNodeID(r); n != "" {
		t.Fatalf("node_id %q written outside the claim", n)
	}
	if v := rstore.Stage1(r.root, func() (string, error) { return id, nil }); v.Code != rstore.FactoryPending {
		t.Fatalf("stage 1 after the cut: %+v (want a new card's factory-pending)", v)
	}
}

// R's set is the identity: a set whose id is not R's node_id is refused, nothing written
func TestS7IdentityRSetMustMatchNodeID(t *testing.T) {
	r := newIDRig(t)
	r.head("factory 0")
	ensureIdentity(r.deps())
	os.WriteFile(filepath.Join(r.root, "v2", "identity", "node_id"), []byte("0123456789abcdef01\n"), 0o600)
	os.RemoveAll(r.overlay)
	if err := ensureIdentity(r.deps()); err == nil {
		t.Fatal("a set that is not node_id's was used")
	}
	if _, err := os.Lstat(r.overlay); err == nil {
		t.Fatal("overlay written")
	}
}

// S3-era R (node_id from the claim, no set): the overlay's own identity moves in only when it IS node_id
func TestS7IdentityClaimedRWithoutSet(t *testing.T) {
	r := newIDRig(t)
	r.head("gen 1 " + zeroSha)
	keystore.Generate(r.overlay)
	id := overlayID(t, r.overlay)
	rstore.EnsureIdentity(r.root, id)
	if err := ensureIdentity(r.deps()); err != nil {
		t.Fatal(err)
	}
	got, err := rstore.ReadFileIdentity(r.root, identityFiles)
	if err != nil || r.generated != 0 {
		t.Fatalf("set not moved in: %v (generated %d)", err, r.generated)
	}
	want, _ := os.ReadFile(filepath.Join(r.overlay, "node.key"))
	if string(got["node.key"]) != string(want) {
		t.Fatal("R set is not the overlay's")
	}

	// another node_id: never generated, never moved in
	r2 := newIDRig(t)
	r2.head("gen 1 " + zeroSha)
	keystore.Generate(r2.overlay)
	rstore.EnsureIdentity(r2.root, "0123456789abcdef01")
	if err := ensureIdentity(r2.deps()); err == nil {
		t.Fatal("identity-lost not refused")
	}
	if _, err := rstore.ReadFileIdentity(r2.root, identityFiles); err == nil || r2.generated != 0 || r2.rwMounts != 0 {
		t.Fatalf("written (generated %d, rw %d)", r2.generated, r2.rwMounts)
	}
}

// generation only on a factory HEAD with no node_id: a claimed or missing R never gets a new identity
func TestS7IdentityNoGenerationOutsideFactory(t *testing.T) {
	for _, tc := range []struct{ name, head string }{
		{"gen", "gen 1 " + zeroSha},
		{"no HEAD, no prov.meta (F2 wipe)", ""},
	} {
		r := newIDRig(t)
		if tc.head != "" {
			r.head(tc.head)
		}
		if err := ensureIdentity(r.deps()); err == nil {
			t.Fatalf("%s: no error", tc.name)
		}
		if r.generated != 0 || r.rwMounts != 0 {
			t.Fatalf("%s: generated %d, rw %d", tc.name, r.generated, r.rwMounts)
		}
	}
	// a factory HEAD that already has a node_id (a reset node keeps its identity): not a new card
	r := newIDRig(t)
	r.head("factory 3")
	rstore.EnsureIdentity(r.root, "0123456789abcdef01")
	if err := ensureIdentity(r.deps()); err == nil || r.generated != 0 {
		t.Fatalf("factory with node_id: generated %d", r.generated)
	}
	// reset in progress (T8 / TF finishing): not a new card either
	r = newIDRig(t)
	r.head("factory 3")
	os.WriteFile(filepath.Join(r.root, "v2", "reset-progress"), []byte("x\n"), 0o600)
	if err := ensureIdentity(r.deps()); err == nil || r.generated != 0 {
		t.Fatalf("reset-pending: generated %d", r.generated)
	}
}

// I-4: a trial slot never writes R -- no generation, no move-in
func TestS7IdentityTrialNeverWritesR(t *testing.T) {
	r := newIDRig(t)
	r.head("factory 0")
	r.trial = true
	if err := ensureIdentity(r.deps()); err == nil {
		t.Fatal("trial: no error without an identity")
	}
	if r.generated != 0 || r.rwMounts != 0 {
		t.Fatalf("trial wrote: generated %d, rw %d", r.generated, r.rwMounts)
	}
	// S3-era R on a trial: the matching overlay serves, R stays as it is
	r2 := newIDRig(t)
	r2.head("gen 1 " + zeroSha)
	keystore.Generate(r2.overlay)
	rstore.EnsureIdentity(r2.root, overlayID(t, r2.overlay))
	r2.trial = true
	if err := ensureIdentity(r2.deps()); err != nil || r2.rwMounts != 0 {
		t.Fatalf("trial with a matching overlay: %v, rw %d", err, r2.rwMounts)
	}
}

// R unreadable: nothing written; an overlay copy serves (state changes are refused by the verdict anyway)
func TestS7IdentityRUnreadable(t *testing.T) {
	r := newIDRig(t)
	r.roFail = true
	if err := ensureIdentity(r.deps()); err == nil {
		t.Fatal("no identity and no R: no error")
	}
	keystore.Generate(r.overlay)
	if err := ensureIdentity(r.deps()); err != nil {
		t.Fatalf("overlay copy refused: %v", err)
	}
	if r.generated != 0 || r.rwMounts != 0 {
		t.Fatalf("generated %d, rw %d", r.generated, r.rwMounts)
	}
}

// an incomplete set in R is never replaced (and never "absent")
func TestS7IdentityIncompleteSetRefused(t *testing.T) {
	r := newIDRig(t)
	r.head("factory 0")
	ensureIdentity(r.deps())
	os.Remove(filepath.Join(r.root, "v2", "identity", "file", "claim.secret"))
	os.RemoveAll(r.overlay)
	if err := ensureIdentity(r.deps()); err == nil || r.generated != 1 {
		t.Fatalf("incomplete set: err %v, generated %d", err, r.generated)
	}
	// an incomplete set on a factory HEAD without node_id (a cut write of a new card's first boot cannot leave this:
	// the set is one rename) is not "a new card": nothing is generated, nothing written
	r2 := newIDRig(t)
	r2.head("factory 0")
	os.MkdirAll(filepath.Join(r2.root, "v2", "identity", "file"), 0o700)
	os.WriteFile(filepath.Join(r2.root, "v2", "identity", "file", "node.key"), []byte("x"), 0o600)
	if err := ensureIdentity(r2.deps()); err == nil || r2.generated != 0 || r2.rwMounts != 0 {
		t.Fatalf("incomplete set, no node_id: err %v, generated %d, rw %d", err, r2.generated, r2.rwMounts)
	}
}

// found on 02 (a freshly flashed S7 card, a6e3c8b): a new overlay has no /etc/batman-prov at all — boot.Run made it;
// ensureIdentity must too, for the generation and for the copy from R (an OTA's new slot)
func TestS7IdentityOverlayParentMissing(t *testing.T) {
	r := newIDRig(t)
	r.head("factory 0")
	os.RemoveAll(filepath.Dir(r.overlay))
	if err := ensureIdentity(r.deps()); err != nil {
		t.Fatalf("new card, no overlay dir: %v", err)
	}
	id := overlayID(t, r.overlay)
	if st, err := os.Stat(filepath.Dir(r.overlay)); err != nil || st.Mode().Perm() != 0o700 {
		t.Fatalf("overlay dir: %v %v", st, err)
	}
	os.RemoveAll(filepath.Dir(r.overlay)) // the next slot's new overlay: R's identity copied in
	if err := ensureIdentity(r.deps()); err != nil || overlayID(t, r.overlay) != id {
		t.Fatalf("new slot, no overlay dir: %v", err)
	}
}

// the whole thing runs under helper.flock
func TestS7IdentityUnderHelperLock(t *testing.T) {
	r := newIDRig(t)
	r.head("factory 0")
	ensureIdentity(r.deps())
	if r.lockN == 0 {
		t.Fatal("helper.flock not taken")
	}
}

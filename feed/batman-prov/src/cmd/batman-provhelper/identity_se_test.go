//go:build prov_se

package main

// #255 chip backend slice 2: docs/design/255-chip-backend.md §3.3's table, row by row (trace T20–T31). The chip is
// the fake one, burned as config §5.2 says; R is a real R on disk. Written before the code it tests.

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"batman-prov/keystore"
	"batman-prov/rstore"
	"batman-prov/se608"
	"batman-prov/se608/fakechip"
)

var seSecret = [32]byte{9, 9, 9}

type seRig struct {
	t               *testing.T
	dir, root       string
	chip            *fakechip.Chip
	trial, roFail   bool
	rwMounts, lockN int
	opens, held     int
	openFail        int // the first openFail opens fail
	flags           int
	sleeps          []time.Duration
	logs            []string
	settled         string // this boot's settled verdict code
}

func newSERig(t *testing.T) *seRig {
	t.Helper()
	chip, _, _, err := fakechip.NewProvisioned(seSecret)
	if err != nil {
		t.Fatal(err)
	}
	d := t.TempDir()
	r := &seRig{t: t, dir: d, root: filepath.Join(d, "p5"), chip: chip}
	if err := os.MkdirAll(filepath.Join(r.root, "v2"), 0o700); err != nil {
		t.Fatal(err)
	}
	return r
}

func (r *seRig) chipID() string {
	pub := r.chip.Keys[se608.SlotIdentity].PublicKey
	b := append([]byte{4}, pub.X.FillBytes(make([]byte, 32))...)
	b = append(b, pub.Y.FillBytes(make([]byte, 32))...)
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:9])
}

// factory makes R a new or unclaimed card's: a factory HEAD.
func (r *seRig) factory() {
	body := "batman-r 1\nfactory 0\n"
	s := sha256.Sum256([]byte(body))
	if err := os.WriteFile(filepath.Join(r.root, "v2", "HEAD"), []byte(body+"sum "+hex.EncodeToString(s[:])[:16]+"\n"), 0o600); err != nil {
		r.t.Fatal(err)
	}
}

// claim makes R a claimed node's: one committed generation, node_id as given.
func (r *seRig) claim(nodeID string) {
	r.t.Helper()
	r.factory()
	if err := rstore.EnsureIdentity(r.root, nodeID); err != nil {
		r.t.Fatal(err)
	}
	b, _ := rstore.HeadBase(r.root)
	a := &rstore.Auth{Record: []byte{0xa0}, Root: "!", SSHKeys: []string{"ssh-ed25519 AAAA owner"}}
	if _, err := rstore.Commit(r.root, b, a, &rstore.Cfg{Country: "US", Channel: "42"}); err != nil {
		r.t.Fatal(err)
	}
}

func (r *seRig) nodeID() string {
	b, _ := os.ReadFile(filepath.Join(r.root, "v2", "identity", "node_id"))
	return strings.TrimSpace(string(b))
}

func (r *seRig) deps() seIDDeps {
	return seIDDeps{
		root: r.root,
		lock: func() (func(), error) { r.lockN++; return func() {}, nil },
		mountRO: func() (func(), error) {
			if r.roFail {
				return nil, os.ErrPermission
			}
			return func() {}, nil
		},
		mountRW: func() (func(), error) { r.rwMounts++; return func() {}, nil },
		trial:   func() bool { return r.trial },
		open: func() (se608.Bus, func(), error) {
			r.opens++
			if r.opens <= r.openFail {
				return nil, nil, se608.ErrBusy
			}
			r.held++
			return r.chip, func() { r.held-- }, nil
		},
		sleep:   func(d time.Duration) { r.sleeps = append(r.sleeps, d) },
		settled: func() string { return r.settled },
		flag:    func() { r.flags++ },
		log:     func(f string, a ...any) { r.logs = append(r.logs, f) },
	}
}

// snapshot is every file under the rig's directory with its content: "nothing was written" is compared with it.
func (r *seRig) snapshot() string {
	var sb strings.Builder
	filepath.Walk(r.dir, func(p string, fi os.FileInfo, err error) error {
		if err == nil && !fi.IsDir() {
			b, _ := os.ReadFile(p)
			sb.WriteString(p + "=" + hex.EncodeToString(b) + "\n")
		}
		return nil
	})
	return sb.String()
}

// served / refused check the two outcomes and what every one of them must leave behind.
func (r *seRig) served(k *keystore.SE, err error) {
	r.t.Helper()
	if err != nil || k == nil {
		r.t.Fatalf("not served: %v", err)
	}
	if k.DeviceID() != r.chipID() || k.Backend() != "se" {
		r.t.Fatalf("identity %s (%s), want the chip's %s", k.DeviceID(), k.Backend(), r.chipID())
	}
	if r.held != 1 {
		r.t.Fatalf("bus opens still held: %d, want 1 (the serving helper holds the chip lock for life, §3.5)", r.held)
	}
}

func (r *seRig) refused(k *keystore.SE, err error) {
	r.t.Helper()
	if err == nil || k != nil {
		r.t.Fatalf("served (identity %v)", k)
	}
	if r.held != 0 {
		r.t.Fatalf("bus opens still held: %d, want 0 (a helper that serves nothing gives the chip lock back, so se-burn can run)", r.held)
	}
}

func TestEnsureIdentitySE(t *testing.T) {
	const other = "0123456789abcdef01"

	// T20, row 1: a new card and a burned chip, not a trial slot -> node_id written once, served
	t.Run("new-card", func(t *testing.T) {
		r := newSERig(t)
		r.factory()
		r.served(ensureIdentitySE(r.deps()))
		if r.nodeID() != r.chipID() || r.rwMounts != 1 || r.flags != 0 || r.lockN != 1 {
			t.Fatalf("node_id %q (chip %s), rw mounts %d, flags %d, lock %d", r.nodeID(), r.chipID(), r.rwMounts, r.flags, r.lockN)
		}
		// the next start: nothing is written again
		before := r.snapshot()
		r2 := *r
		r2.held, r2.opens = 0, 0
		r2.served(ensureIdentitySE(r2.deps()))
		if r2.rwMounts != 1 || r2.snapshot() != before {
			t.Fatalf("second start wrote: rw mounts %d", r2.rwMounts)
		}
	})

	// T21, row 2 (negative 7): a new card on a trial slot -> nothing written, not served
	t.Run("new-card-trial", func(t *testing.T) {
		r := newSERig(t)
		r.factory()
		r.trial = true
		before := r.snapshot()
		r.refused(ensureIdentitySE(r.deps()))
		if r.rwMounts != 0 || r.snapshot() != before || r.flags != 0 {
			t.Fatalf("written on a trial slot (rw mounts %d, flags %d)", r.rwMounts, r.flags)
		}
	})

	// T22, row 3 (negative 5): a new card and a chip that is not burned -> nothing written, not served, not retried
	t.Run("new-card-blank", func(t *testing.T) {
		for name, chip := range map[string]func() *fakechip.Chip{
			"blank":               fakechip.New,
			"keys but no cert S3": func() *fakechip.Chip { c, _, _ := fakechip.NewBurned(); return c },
		} {
			r := newSERig(t)
			r.chip = chip()
			r.factory()
			before := r.snapshot()
			k, err := ensureIdentitySE(r.deps())
			r.refused(k, err)
			if r.rwMounts != 0 || r.snapshot() != before || r.flags != 0 || r.opens != 1 || len(r.sleeps) != 0 {
				t.Fatalf("%s: rw mounts %d, flags %d, opens %d, waits %d (%v)", name, r.rwMounts, r.flags, r.opens, len(r.sleeps), err)
			}
		}
	})

	// T22, row 3: a new card and a chip that does not answer in six tries -> nothing written, not served
	t.Run("new-card-silent", func(t *testing.T) {
		r := newSERig(t)
		r.factory()
		r.chip.DropWakes = 1 << 20
		before := r.snapshot()
		r.refused(ensureIdentitySE(r.deps()))
		if r.opens != 6 || len(r.sleeps) != 5 || r.sleeps[0] != 10*time.Second || r.rwMounts != 0 || r.snapshot() != before {
			t.Fatalf("opens %d, waits %v, rw mounts %d", r.opens, r.sleeps, r.rwMounts)
		}
	})

	// the chip answers at a later try (the lock was held, then the chip was slow to wake): read, served
	t.Run("chip-late", func(t *testing.T) {
		r := newSERig(t)
		r.factory()
		r.openFail = 2
		r.served(ensureIdentitySE(r.deps()))
		if r.opens != 3 || len(r.sleeps) != 2 {
			t.Fatalf("opens %d, waits %v", r.opens, r.sleeps)
		}
	})

	// T23, row 4: unclaimed, node_id is the chip's -> served, nothing written
	t.Run("unclaimed-same", func(t *testing.T) {
		r := newSERig(t)
		r.factory()
		rstore.EnsureIdentity(r.root, r.chipID())
		before := r.snapshot()
		r.served(ensureIdentitySE(r.deps()))
		if r.rwMounts != 0 || r.snapshot() != before || r.flags != 0 {
			t.Fatalf("rw mounts %d, flags %d", r.rwMounts, r.flags)
		}
	})

	// T24, row 5 (negative 2): unclaimed, another node_id -> the flag, not served, R not written
	t.Run("unclaimed-differs", func(t *testing.T) {
		r := newSERig(t)
		r.factory()
		rstore.EnsureIdentity(r.root, other)
		before := r.snapshot()
		r.refused(ensureIdentitySE(r.deps()))
		if r.flags != 1 || r.rwMounts != 0 || r.snapshot() != before || r.nodeID() != other {
			t.Fatalf("flags %d, rw mounts %d, node_id %q", r.flags, r.rwMounts, r.nodeID())
		}
	})

	// row 6: unclaimed with a node_id, the chip silent or not burned -> not served, no flag (the verdict stays f1)
	t.Run("unclaimed-chip-unknown", func(t *testing.T) {
		r := newSERig(t)
		r.factory()
		rstore.EnsureIdentity(r.root, other)
		r.chip = fakechip.New()
		r.refused(ensureIdentitySE(r.deps()))
		if r.flags != 0 || r.rwMounts != 0 {
			t.Fatalf("flags %d, rw mounts %d", r.flags, r.rwMounts)
		}
	})

	// T25, row 7 (negative 4): R holds a file node's key set -> the flag, not served, no identity made, R unchanged
	t.Run("file-node-R", func(t *testing.T) {
		for _, withID := range []bool{false, true} {
			r := newSERig(t)
			r.factory()
			gen := filepath.Join(r.dir, "gen")
			if err := keystore.Generate(gen); err != nil {
				t.Fatal(err)
			}
			set := map[string][]byte{}
			for _, f := range keystore.Files {
				set[f], _ = os.ReadFile(filepath.Join(gen, f))
			}
			os.RemoveAll(gen)
			if err := rstore.WriteFileIdentity(r.root, set); err != nil {
				t.Skipf("cannot seed a file identity set: %v", err)
			}
			if withID {
				rstore.EnsureIdentity(r.root, r.chipID()) // even a node_id equal to the chip's does not make it a chip card
			}
			before := r.snapshot()
			r.refused(ensureIdentitySE(r.deps()))
			if r.flags != 1 || r.rwMounts != 0 || r.snapshot() != before {
				t.Fatalf("node_id present %v: flags %d, rw mounts %d", withID, r.flags, r.rwMounts)
			}
		}
	})

	// T26, row 8: claimed, node_id is the chip's, burned -> served, the chip lock held
	t.Run("claimed-ok", func(t *testing.T) {
		r := newSERig(t)
		r.claim(r.chipID())
		before := r.snapshot()
		r.served(ensureIdentitySE(r.deps()))
		if r.rwMounts != 0 || r.snapshot() != before || r.flags != 0 {
			t.Fatalf("rw mounts %d, flags %d", r.rwMounts, r.flags)
		}
		// T31 (A7): a chip image makes no overlay identity directory, anywhere under what it was given
		filepath.Walk(r.dir, func(p string, fi os.FileInfo, err error) error {
			if err == nil && fi.IsDir() && (fi.Name() == "file" || strings.Contains(p, "batman-prov")) {
				t.Fatalf("directory %s was made", p)
			}
			return nil
		})
	})

	// claimed, the card is another chip's (the card was moved): not served, and no flag — a claimed R's verdict is
	// S11's (f5 identity there), never changed from here
	t.Run("claimed-differs", func(t *testing.T) {
		r := newSERig(t)
		r.claim(other)
		before := r.snapshot()
		r.refused(ensureIdentitySE(r.deps()))
		if r.flags != 0 || r.rwMounts != 0 || r.snapshot() != before {
			t.Fatalf("flags %d, rw mounts %d", r.flags, r.rwMounts)
		}
	})

	// T27, row 9 (S5): claimed, the chip silent for six tries -> not served, nothing changed, no flag
	t.Run("claimed-silent", func(t *testing.T) {
		r := newSERig(t)
		r.claim(r.chipID())
		r.chip.DropWakes = 1 << 20
		before := r.snapshot()
		r.refused(ensureIdentitySE(r.deps()))
		if r.opens != 6 || r.flags != 0 || r.rwMounts != 0 || r.snapshot() != before {
			t.Fatalf("opens %d, flags %d, rw mounts %d", r.opens, r.flags, r.rwMounts)
		}
	})

	// T28, row 10 (S5): claimed, the chip is R's, but slot 8's certificate does not match -> not served; the error
	// names the repair
	t.Run("claimed-bad-cert", func(t *testing.T) {
		r := newSERig(t)
		r.claim(r.chipID())
		_, _, otherCert, err := fakechip.NewProvisioned(seSecret)
		if err != nil {
			t.Fatal(err)
		}
		if err := fakechip.WriteCert(r.chip, otherCert); err != nil {
			t.Fatal(err)
		}
		before := r.snapshot()
		k, err := ensureIdentitySE(r.deps())
		r.refused(k, err)
		if !errors.Is(err, keystore.ErrChipCert) && !strings.Contains(err.Error(), "se-burn cert") {
			t.Fatalf("the error does not point at se-burn cert: %v", err)
		}
		if r.flags != 0 || r.rwMounts != 0 || r.snapshot() != before || r.opens != 1 {
			t.Fatalf("flags %d, rw mounts %d, opens %d", r.flags, r.rwMounts, r.opens)
		}
	})

	// T29, last row: R cannot be read -> not served (a file image would serve from its overlay copy; there is none)
	t.Run("R-unreadable", func(t *testing.T) {
		r := newSERig(t)
		r.claim(r.chipID())
		r.roFail = true
		r.refused(ensureIdentitySE(r.deps()))
		if r.flags != 0 || r.rwMounts != 0 {
			t.Fatalf("flags %d, rw mounts %d", r.flags, r.rwMounts)
		}
	})

	// security review, finding 1: a node_id file that exists and is empty (a power cut between creating it and
	// writing it; an edited card) reads as "no node_id". Nothing can be written over it, so the card names no chip:
	// not served, flagged. Negative control: without the read-back this card is served with any chip, and a claim
	// locks the node at the next boot.
	t.Run("new-card-empty-node-id", func(t *testing.T) {
		for _, content := range []string{"", "\n", "  \n"} {
			r := newSERig(t)
			r.factory()
			os.MkdirAll(filepath.Join(r.root, "v2", "identity"), 0o700)
			os.WriteFile(filepath.Join(r.root, "v2", "identity", "node_id"), []byte(content), 0o600)
			before := r.snapshot()
			r.refused(ensureIdentitySE(r.deps()))
			if r.flags != 1 || r.snapshot() != before {
				t.Fatalf("content %q: flags %d, R changed %v", content, r.flags, r.snapshot() != before)
			}
		}
	})

	// security review, finding 2 (§3.3 row "已認領，S11 判 f5"): S11 judged this boot f5 (the chip did not answer
	// then); the chip answers now and R would read valid. Not served: the boot's verdict stands.
	t.Run("claimed-boot-verdict-f5", func(t *testing.T) {
		r := newSERig(t)
		r.claim(r.chipID())
		r.settled = rstore.F5
		before := r.snapshot()
		r.refused(ensureIdentitySE(r.deps()))
		if r.flags != 0 || r.rwMounts != 0 || r.snapshot() != before {
			t.Fatalf("flags %d, rw mounts %d", r.flags, r.rwMounts)
		}
		r.settled = rstore.Valid // control: the same card and chip in a boot judged valid
		r.served(ensureIdentitySE(r.deps()))
	})

	// not a new card and no node_id (a reset in progress; a wiped R): no node_id is made up
	t.Run("no-node-id-not-new", func(t *testing.T) {
		r := newSERig(t)
		r.factory()
		os.WriteFile(filepath.Join(r.root, "v2", "reset-progress"), []byte("x\n"), 0o600)
		r.refused(ensureIdentitySE(r.deps()))
		r2 := newSERig(t) // no HEAD at all
		r2.refused(ensureIdentitySE(r2.deps()))
		if r.rwMounts != 0 || r2.rwMounts != 0 || r.nodeID() != "" || r.flags+r2.flags != 0 {
			t.Fatalf("rw mounts %d / %d, node_id %q", r.rwMounts, r2.rwMounts, r.nodeID())
		}
	})
}

// The identity the helper serves with is the chip's: the same bytes the chip gives, and the claim check goes to the
// chip (not to anything on the card).
func TestEnsureIdentitySEUsesTheChip(t *testing.T) {
	r := newSERig(t)
	r.claim(r.chipID())
	k, err := ensureIdentitySE(r.deps())
	r.served(k, err)
	before := len(r.chip.Ops)
	if ok, err := k.CheckMac(bytes.Repeat([]byte{1}, 32), bytes.Repeat([]byte{2}, 32)); ok || err != nil {
		t.Fatalf("a wrong claim response: %v %v", ok, err)
	}
	if len(r.chip.Ops) == before {
		t.Fatal("the claim check did not reach the chip")
	}
}

func TestSEFailCount(t *testing.T) {
	for in, want := range map[string]int{"3\n": 3, "100000": 100000, "": 0, "0": 0, "-1": 0, "1e3": 0, "1234567": 0, " 12 ": 12, "12 34": 0} {
		if got := seFailCount([]byte(in)); got != want {
			t.Errorf("%q: %d, want %d", in, got, want)
		}
	}
}

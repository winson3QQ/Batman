//go:build prov_se

package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"batman-prov/se608"
	"batman-prov/se608/fakechip"
)

type chipRig struct {
	chip    *fakechip.Chip
	pub     [3][64]byte
	opens   int
	failFor int   // the first failFor opens fail with openErr
	openErr error // default: a busy chip lock
	held    int   // opens not yet released
	sleeps  []time.Duration
	logs    []string
}

func newChipRig(t *testing.T) *chipRig {
	t.Helper()
	chip, pub, err := fakechip.NewBurned()
	if err != nil {
		t.Fatal(err)
	}
	return &chipRig{chip: chip, pub: pub, openErr: errors.New("se608: flock /dev/i2c-1: resource temporarily unavailable")}
}

func (r *chipRig) deps() chipIDDeps {
	return chipIDDeps{
		open: func() (se608.Bus, func(), error) {
			r.opens++
			if r.opens <= r.failFor {
				return nil, nil, r.openErr
			}
			r.held++
			return r.chip, func() { r.held-- }, nil
		},
		sleep: func(d time.Duration) { r.sleeps = append(r.sleeps, d) },
		after: func(time.Duration) <-chan time.Time { return nil }, // never: no try times out
		log:   func(f string, a ...any) { r.logs = append(r.logs, f) },
	}
}

// T1 (trace): the chip's id is the node id of its slot 1 key, read at the first try, and the lock is given back.
func TestChipNodeIDIsSlot1(t *testing.T) {
	r := newChipRig(t)
	id, err := chipNodeID(r.deps())()
	if err != nil || id != nodeIDOfPub(r.pub[se608.SlotIdentity]) {
		t.Fatalf("id %q err %v, want %q", id, err, nodeIDOfPub(r.pub[se608.SlotIdentity]))
	}
	if len(id) != 18 || r.opens != 1 || len(r.sleeps) != 0 || r.held != 0 {
		t.Fatalf("id %q opens %d sleeps %d held %d", id, r.opens, len(r.sleeps), r.held)
	}
	// not another slot's key: the session and ECDH keys give other ids
	if id == nodeIDOfPub(r.pub[se608.SlotSession]) || id == nodeIDOfPub(r.pub[se608.SlotECDH]) {
		t.Fatal("id equals another slot's")
	}
}

// T2: another chip is another id (rstore.Stage1 turns that into f5 identity: rstore's "identity mismatch" case).
func TestChipNodeIDDiffersPerChip(t *testing.T) {
	a, b := newChipRig(t), newChipRig(t)
	ia, _ := chipNodeID(a.deps())()
	ib, _ := chipNodeID(b.deps())()
	if ia == "" || ia == ib {
		t.Fatalf("two chips, ids %q %q", ia, ib)
	}
}

// T3, T6: a chip that cannot be read (the lock is busy, the bus does not open) is tried again; it answers at the
// third try -> the id, two waits of one second.
func TestChipNodeIDRetries(t *testing.T) {
	r := newChipRig(t)
	r.failFor = 2
	id, err := chipNodeID(r.deps())()
	if err != nil || id != nodeIDOfPub(r.pub[1]) {
		t.Fatalf("id %q err %v", id, err)
	}
	if r.opens != 3 || len(r.sleeps) != 2 || r.sleeps[0] != time.Second || len(r.logs) != 1 {
		t.Fatalf("opens %d sleeps %v logs %d", r.opens, r.sleeps, len(r.logs))
	}
}

// T3, T4: never readable -> an error after exactly ten tries and nine waits (9 s of waiting: inside stage 1's 60 s),
// carrying the last cause; rstore.Stage1 turns the error into f5 identity-lost ("identity unreadable" case there).
func TestChipNodeIDGivesUpAfterTenTries(t *testing.T) {
	r := newChipRig(t)
	r.failFor = 1 << 30
	id, err := chipNodeID(r.deps())()
	if err == nil || id != "" {
		t.Fatalf("id %q err %v, want an error", id, err)
	}
	var total time.Duration
	for _, d := range r.sleeps {
		total += d
	}
	if r.opens != chipIDTries || len(r.sleeps) != chipIDTries-1 || total != 9*time.Second {
		t.Fatalf("opens %d sleeps %d total %v", r.opens, len(r.sleeps), total)
	}
	if !errors.Is(err, r.openErr) || !strings.Contains(err.Error(), "10 tries") {
		t.Fatalf("err %v does not carry the cause", err)
	}
}

// T3: the chip itself does not answer (no wake) -> the same: tried again, then an error; the lock is released each time.
func TestChipNodeIDSilentChip(t *testing.T) {
	r := newChipRig(t)
	r.chip.DropWakes = 1 << 30
	if id, err := chipNodeID(r.deps())(); err == nil {
		t.Fatalf("a silent chip gave id %q", id)
	}
	if r.opens != chipIDTries || r.held != 0 {
		t.Fatalf("opens %d held %d", r.opens, r.held)
	}
}

// A chip with no key in slot 1 (blank, or burned only half way) has no identity: an error, never a made-up id.
func TestChipNodeIDBlankChip(t *testing.T) {
	r := newChipRig(t)
	r.chip = fakechip.New()
	if id, err := chipNodeID(r.deps())(); err == nil {
		t.Fatalf("a blank chip gave id %q", id)
	}
}

// T10: the white-box seam answers "not readable" without touching the chip, once.
func TestChipNodeIDSeam(t *testing.T) {
	r := newChipRig(t)
	d := r.deps()
	fired := false
	d.fail = func() bool { f := !fired; fired = true; return f }
	live := chipNodeID(d)
	if _, err := live(); err == nil || r.opens != 0 {
		t.Fatalf("seam: err %v opens %d", err, r.opens)
	}
	if id, err := live(); err != nil || id == "" {
		t.Fatalf("after the seam fired once: id %q err %v", id, err)
	}
}

// T10, negative 12: the one-shot file counts only when it is a regular file in a 0700 directory of the right owner
// and it could be removed; after it fired it is gone.
func TestConsumeOneShot(t *testing.T) {
	me := uint32(os.Geteuid())
	dir := filepath.Join(t.TempDir(), "batman-prov-test")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, "se-fail-s11")
	if consumeOneShot(p, me) {
		t.Fatal("fired without the file")
	}
	if err := os.WriteFile(p, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if consumeOneShot(p, me+1) {
		t.Fatal("fired in a directory of another owner")
	}
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if consumeOneShot(p, me) {
		t.Fatal("fired in a directory others can enter")
	}
	_ = os.Chmod(dir, 0o700)
	if !consumeOneShot(p, me) {
		t.Fatal("did not fire")
	}
	if _, err := os.Lstat(p); !os.IsNotExist(err) {
		t.Fatal("the file is still there after it fired")
	}
	if consumeOneShot(p, me) {
		t.Fatal("fired twice")
	}
	// a symlink is not the file
	if err := os.Symlink("/etc/hostname", p); err != nil {
		t.Fatal(err)
	}
	if consumeOneShot(p, me) {
		t.Fatal("fired on a symlink")
	}
}

// Security review of PR 472 (LOW 2), trace T4: a bus that hangs must not hang the verdict. Every try that does not
// return is given up after its time limit; ten of them end as an error (f5 identity-lost), not as a stuck child.
func TestChipNodeIDHungBus(t *testing.T) {
	r := newChipRig(t)
	d := r.deps()
	hang := make(chan struct{})
	defer close(hang)
	opens := 0
	d.open = func() (se608.Bus, func(), error) { opens++; <-hang; return nil, nil, errors.New("released") }
	fired := make(chan time.Time)
	close(fired) // every try's time is up at once
	var asked []time.Duration
	d.after = func(x time.Duration) <-chan time.Time { asked = append(asked, x); return fired }
	id, err := chipNodeID(d)()
	if id != "" || !errors.Is(err, errChipTimeout) {
		t.Fatalf("id %q err %v, want the time-out error", id, err)
	}
	if len(asked) != chipIDTries || asked[0] != 2*time.Second || len(r.sleeps) != chipIDTries-1 {
		t.Fatalf("tries %d (limit %v), waits %d", len(asked), asked[0], len(r.sleeps))
	}
	// the worst case stays inside stage 1's 60 s
	if worst := time.Duration(chipIDTries)*chipIDAttempt + time.Duration(chipIDTries-1)*chipIDWait; worst >= 60*time.Second {
		t.Fatalf("worst case %v does not fit stage 1's limit", worst)
	}
}

// Slice 1 only: a chip build's helper must not go on to the file backend's identity handling (it would make a
// software identity on a new card: R101). daemon() stops before it while this is true.
func TestSliceOneChipBuildServesNothing(t *testing.T) {
	if !chipBuildWithoutBackend {
		t.Fatal("a prov_se build must stop the helper before the file backend's identity code until slice 2 replaces it")
	}
}

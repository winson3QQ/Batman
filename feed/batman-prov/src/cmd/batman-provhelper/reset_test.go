package main

// #255 ⑦ owner factory reset on the helper (docs/design/255-owner-reset.md §3.3 start-up, §3.4 finisher, §6; trace
// 255-owner-reset-trace.md R14, R15, R20–R34, R38, R40–R44): the finisher of the boot after a reset, its order with
// stage 2, and what a helper start does with a reset whose reboot never happened.

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"batman-prov/converge"
	"batman-prov/rstore"

	"golang.org/x/sys/unix"
)

const frBoot = "0b6c1c9e-1f3a-4c55-9d8e-2a7b3c4d5e6f"
const frID = "0123456789abcdef01"

type frRig struct {
	t       *testing.T
	root    string // p5
	p6      string
	run     string
	outside string // a directory that is not p6: nothing in it may change
	trial   bool
	crit    bool
	mounted bool
	roFail  int // the next n read-write mounts fail
	rw      int // read-write mounts made
	fakeDev *uint64
	mu      sync.Mutex
	logs    []string
}

func frSum(body string) string {
	h := sha256.Sum256([]byte(body))
	return hex.EncodeToString(h[:])[:16]
}

// newFR: a card whose owner reset it — HEAD "factory 1", reset-progress, gen-1 still on p5 — at the next boot: S11
// wrote RUNDIR reset-pending. p6 holds the old owner's logs, crash records, network markers, and things that stay.
func newFR(t *testing.T) *frRig {
	t.Helper()
	r := &frRig{t: t, root: t.TempDir(), p6: t.TempDir(), run: t.TempDir(), outside: t.TempDir(), mounted: true}
	v2 := filepath.Join(r.root, "v2")
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.MkdirAll(filepath.Join(v2, "identity"), 0o700))
	body := "batman-r 1\nfactory 0\n"
	must(os.WriteFile(filepath.Join(v2, "HEAD"), []byte(body+"sum "+frSum(body)+"\n"), 0o600))
	base, err := rstore.HeadBase(r.root)
	must(err)
	_, err = rstore.Commit(r.root, base, &rstore.Auth{Record: []byte{0xa0}, Root: "!"}, &rstore.Cfg{Country: "US", Channel: "28"})
	must(err)
	must(rstore.EnsureIdentity(r.root, frID))
	base, _ = rstore.HeadBase(r.root)
	_, err = rstore.ResetCommit(r.root, base, frBoot)
	must(err)
	for p, b := range map[string]string{
		"log/boot-reasons.log": "old owner boots\n", "log/join.log": "JOINED net\n", "log/sub/deep/file": "x",
		"crash/1/dmesg": "oops\n", "state/mesh-expected": "1\n", "state/mesh-joined": "1\n", "state/ota-armed.mesh": "1\n",
		// #174 D7: the phone set the time -> NTP off; an owner reset forgets it
		"state/time-phone-set": "1\n",
		"state/update-last":    "keep\n", "state/ble-ok": "keep\n", "containers/ots/db": "keep\n", "p5-backup.img": "keep\n",
	} {
		must(os.MkdirAll(filepath.Dir(filepath.Join(r.p6, p)), 0o755))
		must(os.WriteFile(filepath.Join(r.p6, p), []byte(b), 0o600))
	}
	must(os.WriteFile(filepath.Join(r.outside, "victim"), []byte("do not touch\n"), 0o600))
	must(os.MkdirAll(filepath.Join(r.outside, "dir"), 0o755))
	must(os.WriteFile(filepath.Join(r.outside, "dir", "victim2"), []byte("do not touch\n"), 0o600))
	must(os.WriteFile(filepath.Join(r.run, converge.ResetPendingFile), nil, 0o600))
	return r
}

func (r *frRig) deps() resetFinishDeps {
	return resetFinishDeps{
		trial:   func() bool { return r.trial },
		pending: func() bool { _, err := os.Lstat(filepath.Join(r.run, converge.ResetPendingFile)); return err == nil },
		lock:    func() (func(), error) { r.mu.Lock(); return r.mu.Unlock, nil },
		mountRW: func() (func(), error) {
			if r.roFail > 0 {
				r.roFail--
				return nil, errors.New("p5 cannot be mounted read-write")
			}
			r.rw++
			return func() {}, nil
		},
		root:      r.root,
		crit:      func() bool { return r.crit },
		p6Mounted: func() bool { return r.mounted },
		p6Open: func() (int, uint64, error) {
			fd, err := unix.Open(r.p6, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
			if err != nil {
				return -1, 0, err
			}
			var st unix.Stat_t
			if err := unix.Fstat(fd, &st); err != nil {
				unix.Close(fd)
				return -1, 0, err
			}
			if r.fakeDev != nil {
				return fd, *r.fakeDev, nil
			}
			return fd, uint64(st.Dev), nil
		},
		bootID:       func() string { return "1b6c1c9e-1f3a-4c55-9d8e-2a7b3c4d5e6f" },
		now:          func() time.Time { return time.Date(2026, 12, 5, 8, 0, 0, 0, time.UTC) },
		clearPending: func() error { return os.Remove(filepath.Join(r.run, converge.ResetPendingFile)) },
		log:          func(f string, a ...any) { r.logs = append(r.logs, fmt.Sprintf(f, a...)) },
	}
}

func (r *frRig) has(p string) bool { _, err := os.Lstat(p); return err == nil }

func (r *frRig) tree(dir string) []string {
	var out []string
	filepath.Walk(filepath.Join(r.p6, dir), func(p string, _ os.FileInfo, err error) error {
		if err == nil && p != filepath.Join(r.p6, dir) {
			rel, _ := filepath.Rel(r.p6, p)
			out = append(out, rel)
		}
		return nil
	})
	sort.Strings(out)
	return out
}

func (r *frRig) gens() []string {
	m, _ := filepath.Glob(filepath.Join(r.root, "v2", "gen-*"))
	return m
}

func (r *frRig) progress() bool { return r.has(filepath.Join(r.root, "v2", "reset-progress")) }
func (r *frRig) pending() bool  { return r.has(filepath.Join(r.run, converge.ResetPendingFile)) }

// finished: everything the finisher promises.
func (r *frRig) finished(t *testing.T) {
	t.Helper()
	if g := r.gens(); len(g) != 0 {
		t.Fatalf("generations left on p5: %v", g)
	}
	if r.progress() || r.pending() {
		t.Fatalf("reset-progress %v, RUNDIR reset-pending %v", r.progress(), r.pending())
	}
	if got := r.tree("log"); len(got) != 1 || got[0] != "log/factory-reset.log" {
		t.Fatalf("p6 log/: %v", got)
	}
	if got := r.tree("crash"); len(got) != 0 {
		t.Fatalf("p6 crash/: %v", got)
	}
	if got := strings.Join(r.tree("state"), ","); got != "state/ble-ok,state/update-last" {
		t.Fatalf("p6 state/: %s", got)
	}
	for _, p := range []string{"containers/ots/db", "p5-backup.img", "state/update-last"} {
		if b, _ := os.ReadFile(filepath.Join(r.p6, p)); string(b) != "keep\n" {
			t.Fatalf("%s was touched: %q", p, b)
		}
	}
	if v := rstore.Stage1(r.root, func() (string, error) { return frID, nil }); v.Code != rstore.FactoryPending || v.ResetPending {
		t.Fatalf("stage 1 after the finisher: %+v", v)
	}
	r.untouchedOutside(t)
}

func (r *frRig) untouchedOutside(t *testing.T) {
	t.Helper()
	for _, p := range []string{"victim", "dir/victim2"} {
		if b, err := os.ReadFile(filepath.Join(r.outside, p)); err != nil || string(b) != "do not touch\n" {
			t.Fatalf("a file outside p6 changed: %s %q %v", p, b, err)
		}
	}
}

// nothingCleaned: p6 is exactly as the old owner left it.
func (r *frRig) nothingCleaned(t *testing.T) {
	t.Helper()
	for _, p := range []string{"log/boot-reasons.log", "log/join.log", "log/sub/deep/file", "crash/1/dmesg",
		"state/mesh-expected", "state/mesh-joined", "state/ota-armed.mesh", "state/time-phone-set"} {
		if !r.has(filepath.Join(r.p6, p)) {
			t.Fatalf("%s was removed", p)
		}
	}
}

// R23, R24, R29 (FR-G7): the whole finisher, then stage 2 opens the node.
func TestResetFinish(t *testing.T) {
	r := newFR(t)
	if got := resetFinish(r.deps()); got != finDone {
		t.Fatalf("resetFinish: %v", got)
	}
	r.finished(t)
	b, _ := os.ReadFile(filepath.Join(r.p6, "log", "factory-reset.log"))
	if string(b) != "2026-12-05T08:00:00Z 1b6c1c9e-1f3a-4c55-9d8e-2a7b3c4d5e6f factory-reset kind=owner\n" {
		t.Fatalf("factory-reset.log %q", b)
	}
	if st, _ := os.Stat(filepath.Join(r.p6, "log", "factory-reset.log")); st.Mode().Perm() != 0o600 {
		t.Fatalf("factory-reset.log mode %v", st.Mode())
	}
	if r.rw != 2 {
		t.Fatalf("p5 mounted read-write %d times (want 2: the reclaim, then reset-progress)", r.rw)
	}
	// nothing to finish: a second run does nothing at all
	rw := r.rw
	if got := resetFinish(r.deps()); got != finNone || r.rw != rw {
		t.Fatalf("a second run: %v, %d more mounts", got, r.rw-rw)
	}
}

// R29, R38 (FR-G5, FR-G7): s89Step runs the finisher before stage 2; only a finished reset becomes f1.
func TestS89FinishesTheResetThenOpens(t *testing.T) {
	r := newFR(t)
	rec := &s89rec{}
	d := deps("factory-pending", "", rec)
	fd := r.deps()
	d.resetPending = fd.pending
	d.finish = func() finishResult { return resetFinish(fd) }
	r.mounted = false // p6 not there yet: the round ends, no verdict
	d.p6Mounted = func() bool { return r.mounted }
	if done := s89Step(d); done || len(rec.reconv) != 0 {
		t.Fatalf("p6 not mounted: done %v verdicts %v", done, rec.reconv)
	}
	if !r.progress() || !r.pending() {
		t.Fatal("the marker went before the finisher was done")
	}
	if len(r.gens()) != 0 {
		t.Fatal("step 1 (the reclaim) does not wait for p6")
	}
	r.mounted = true
	if done := s89Step(d); done || strings.Join(rec.reconv, ",") != "f1:" {
		t.Fatalf("p6 mounted: done %v verdicts %v", done, rec.reconv)
	}
	r.finished(t)
}

// R22: an OTA trial slot writes nothing of R (I-4): no finisher, no verdict.
func TestResetFinishNotOnATrialSlot(t *testing.T) {
	r := newFR(t)
	r.trial = true
	rec := &s89rec{}
	d := deps("factory-pending", "", rec)
	fd := r.deps()
	d.resetPending = fd.pending
	d.finish = func() finishResult { return resetFinish(fd) }
	if done := s89Step(d); done || len(rec.reconv) != 0 {
		t.Fatalf("done %v verdicts %v", done, rec.reconv)
	}
	if r.rw != 0 || len(r.gens()) != 1 || !r.progress() || !r.pending() {
		t.Fatalf("a trial slot wrote: mounts %d gens %v progress %v", r.rw, r.gens(), r.progress())
	}
	r.nothingCleaned(t)
}

// R30 (FR-G8): p6 cannot be repaired this boot (crit) -> step 1 is done, p6 is not touched, reset-progress STAYS, and
// stage 2 says f5 p6-broken. At a later boot with a working p6 the finisher completes and the node opens with the
// logs gone. (Removing the marker on crit would open the node at that later boot with the old owner's logs on it.)
func TestResetFinishCritKeepsTheMarker(t *testing.T) {
	r := newFR(t)
	r.crit, r.mounted = true, false
	rec := &s89rec{}
	d := deps("factory-pending", "", rec)
	fd := r.deps()
	d.resetPending, d.crit, d.p6Mounted = fd.pending, fd.crit, fd.p6Mounted
	d.finish = func() finishResult { return resetFinish(fd) }
	if done := s89Step(d); done || strings.Join(rec.reconv, ",") != "f5:p6-broken" {
		t.Fatalf("crit: done %v verdicts %v", done, rec.reconv)
	}
	if !r.progress() {
		t.Fatal("reset-progress was removed on crit")
	}
	if len(r.gens()) != 0 {
		t.Fatal("step 1 (the reclaim) was not done on crit")
	}
	r.nothingCleaned(t)
	// the next boot: S11 sees factory + reset-progress again, p6 is fine
	if v := rstore.Stage1(r.root, func() (string, error) { return frID, nil }); !v.ResetPending {
		t.Fatalf("stage 1 at the next boot: %+v", v)
	}
	os.WriteFile(filepath.Join(r.run, converge.ResetPendingFile), nil, 0o600)
	r.crit, r.mounted = false, true
	rec2 := &s89rec{}
	d2 := deps("factory-pending", "", rec2)
	d2.resetPending, d2.crit, d2.p6Mounted = fd.pending, fd.crit, fd.p6Mounted
	d2.finish = func() finishResult { return resetFinish(fd) }
	if done := s89Step(d2); done || strings.Join(rec2.reconv, ",") != "f1:" {
		t.Fatalf("the boot after: done %v verdicts %v", done, rec2.reconv)
	}
	r.finished(t)
}

// R31 (FR-G8c): crit and p5 cannot even be mounted -> still f5 p6-broken (step 1 is best effort on crit).
func TestResetFinishCritAndNoP5(t *testing.T) {
	r := newFR(t)
	r.crit, r.mounted, r.roFail = true, false, 99
	rec := &s89rec{}
	d := deps("factory-pending", "", rec)
	fd := r.deps()
	d.resetPending, d.crit, d.p6Mounted = fd.pending, fd.crit, fd.p6Mounted
	d.finish = func() finishResult { return resetFinish(fd) }
	if done := s89Step(d); done || strings.Join(rec.reconv, ",") != "f5:p6-broken" {
		t.Fatalf("done %v verdicts %v", done, rec.reconv)
	}
	if !r.progress() || len(r.gens()) != 1 {
		t.Fatal("something was written without p5")
	}
}

// R23, R43 (FR-G7, FR-G8): a round that cannot finish ends without a verdict; the next round does the rest. Stopped
// after each step in turn, the end is the same.
func TestResetFinishEveryStepCanBeDoneAgain(t *testing.T) {
	stops := map[string]func(r *frRig, d *resetFinishDeps){
		"p5 cannot be mounted for the reclaim": func(r *frRig, d *resetFinishDeps) { r.roFail = 1 },
		"p6 not mounted":                       func(r *frRig, d *resetFinishDeps) { r.mounted = false },
		"p5 cannot be mounted for the marker": func(r *frRig, d *resetFinishDeps) {
			n := 0
			inner := d.mountRW
			d.mountRW = func() (func(), error) {
				if n++; n == 2 {
					return nil, errors.New("p5 cannot be mounted read-write")
				}
				return inner()
			}
		},
		"RUNDIR reset-pending cannot be removed": func(r *frRig, d *resetFinishDeps) {
			d.clearPending = func() error { return errors.New("EIO") }
		},
	}
	for name, stop := range stops {
		t.Run(name, func(t *testing.T) {
			r := newFR(t)
			d := r.deps()
			stop(r, &d)
			if got := resetFinish(d); got != finWait {
				t.Fatalf("the stopped round: %v (want wait: no stage 2 this round)", got)
			}
			if !r.pending() {
				t.Fatal("RUNDIR reset-pending went although the finisher did not finish")
			}
			if name != "RUNDIR reset-pending cannot be removed" && !r.progress() {
				t.Fatal("reset-progress went although the finisher did not finish")
			}
			r.mounted, r.roFail = true, 0
			if got := resetFinish(r.deps()); got != finDone {
				t.Fatalf("the next round: %v", got)
			}
			r.finished(t)
		})
	}
}

// R26 (FR-G8c): the directories opened are not on p6 (p6 went away between the mount check and the open) -> as if
// not mounted: nothing deleted, the marker stays.
func TestResetFinishDirsNotOnP6(t *testing.T) {
	r := newFR(t)
	// only plain files, so that nothing but the check on log/, crash/ and state/ themselves can stop the deletes
	os.RemoveAll(filepath.Join(r.p6, "log", "sub"))
	os.RemoveAll(filepath.Join(r.p6, "crash", "1"))
	os.WriteFile(filepath.Join(r.p6, "crash", "dmesg"), []byte("oops"), 0o600)
	other := uint64(0xfeedbeef)
	r.fakeDev = &other
	if got := resetFinish(r.deps()); got != finWait {
		t.Fatalf("resetFinish: %v", got)
	}
	for _, p := range []string{"log/boot-reasons.log", "log/join.log", "crash/dmesg", "state/mesh-expected",
		"state/mesh-joined", "state/ota-armed.mesh"} {
		if !r.has(filepath.Join(r.p6, p)) {
			t.Fatalf("%s was removed from a directory that is not on p6", p)
		}
	}
	if !r.progress() || !r.pending() {
		t.Fatal("the marker went")
	}
	r.fakeDev = nil
	if got := resetFinish(r.deps()); got != finDone {
		t.Fatalf("the next round: %v", got)
	}
	r.finished(t)
}

// R27 (FR-G8b): one delete fails (p6 turned read-only under us) -> the marker stays, no verdict this round.
func TestResetFinishDeleteFails(t *testing.T) {
	r := newFR(t)
	old := p6Unlinkat
	defer func() { p6Unlinkat = old }()
	p6Unlinkat = func(dirfd int, name string, flags int) error {
		if name == "join.log" {
			return syscall.EROFS
		}
		return old(dirfd, name, flags)
	}
	if got := resetFinish(r.deps()); got != finWait {
		t.Fatalf("resetFinish: %v", got)
	}
	if !r.progress() || !r.pending() {
		t.Fatal("the marker went although a delete failed")
	}
	if r.has(filepath.Join(r.p6, "log", "factory-reset.log")) {
		t.Fatal("factory-reset.log written although the cleaning did not finish")
	}
	p6Unlinkat = old
	if got := resetFinish(r.deps()); got != finDone {
		t.Fatalf("the next round: %v", got)
	}
	r.finished(t)
}

// R28 (FR-G8b): the log line cannot be written (p6 full) -> the reset still finishes; a node that could never be
// claimed again would be worse than a missing line.
func TestResetFinishLogLineFails(t *testing.T) {
	r := newFR(t)
	old := p6OpenLog
	defer func() { p6OpenLog = old }()
	p6OpenLog = func(dirfd int, name string) (int, error) { return -1, syscall.ENOSPC }
	if got := resetFinish(r.deps()); got != finDone {
		t.Fatalf("resetFinish: %v", got)
	}
	if r.progress() || r.pending() || len(r.tree("log")) != 0 {
		t.Fatalf("progress %v pending %v log %v", r.progress(), r.pending(), r.tree("log"))
	}
}

// R25 (FR-G10, security): root deletes on p6 by directory descriptor, never through a symbolic link and never
// across a mount point. The old owner (who had root) may have left links pointing out of p6: the links go, their
// targets are not touched — a link inside log/, the log file's own name, a hard link, and log/ or crash/ themselves.
func TestResetFinishFollowsNoLinks(t *testing.T) {
	r := newFR(t)
	victim, vdir := filepath.Join(r.outside, "victim"), filepath.Join(r.outside, "dir")
	mustLink := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	mustLink(os.Symlink(victim, filepath.Join(r.p6, "log", "evil-file")))
	mustLink(os.Symlink(vdir, filepath.Join(r.p6, "log", "evil-dir")))
	mustLink(os.Symlink(victim, filepath.Join(r.p6, "log", "factory-reset.log")))
	mustLink(os.Symlink(vdir, filepath.Join(r.p6, "log", "sub", "deep", "evil-dir")))
	mustLink(os.Link(victim, filepath.Join(r.p6, "log", "hard")))
	mustLink(os.RemoveAll(filepath.Join(r.p6, "crash")))
	mustLink(os.Symlink(vdir, filepath.Join(r.p6, "crash")))
	mustLink(os.Remove(filepath.Join(r.p6, "state", "mesh-joined")))
	mustLink(os.Symlink(victim, filepath.Join(r.p6, "state", "mesh-joined")))
	if got := resetFinish(r.deps()); got != finDone {
		t.Fatalf("resetFinish: %v (%v)", got, r.logs)
	}
	r.untouchedOutside(t)
	if st, err := os.Lstat(filepath.Join(r.p6, "log", "factory-reset.log")); err != nil || !st.Mode().IsRegular() {
		t.Fatalf("factory-reset.log is not a new regular file: %v %v", st, err)
	}
	if b, _ := os.ReadFile(victim); string(b) != "do not touch\n" {
		t.Fatalf("the log line was written through the link: %q", b)
	}
	if got := r.tree("log"); len(got) != 1 {
		t.Fatalf("log/: %v", got)
	}
	if r.has(filepath.Join(r.p6, "crash")) && len(r.tree("crash")) != 0 {
		t.Fatalf("crash: %v", r.tree("crash"))
	}
	if r.has(filepath.Join(r.p6, "state", "mesh-joined")) {
		t.Fatal("state/mesh-joined (a link) is still there")
	}
	if r.progress() {
		t.Fatal("reset-progress left")
	}
}

// R33: the identity flag (a chip image: the card's node_id is not this chip's) raised before the finisher is done ->
// f5 identity and nothing more this boot; the finisher does not run, the marker stays for the card's own node.
func TestS89IdentityFlagBeforeTheFinisher(t *testing.T) {
	r := newFR(t)
	rec := &s89rec{}
	d := deps("factory-pending", "", rec)
	fd := r.deps()
	ran := 0
	d.resetPending = fd.pending
	d.finish = func() finishResult { ran++; return resetFinish(fd) }
	d.identityFlag = func() bool { return true }
	if done := s89Step(d); !done || strings.Join(rec.reconv, ",") != "f5:identity" {
		t.Fatalf("done %v verdicts %v", done, rec.reconv)
	}
	if ran != 0 || !r.progress() || len(r.gens()) != 1 {
		t.Fatalf("the finisher ran on another node's card: ran %d progress %v gens %v", ran, r.progress(), r.gens())
	}
}

// R35 (FR-G3): stage 2 reads no witness — s89Deps has no way to read p6's prov-state any more, so a card that is
// plain factory-pending (after a finished reset, a new card, a v1.6 card without /v2/HEAD) opens whatever that file
// says. Before this change a prov-state saying claimed / member, or a broken line, made it f5 factory-untrusted
// (the removed TestS89PendingToF5Untrusted asserted exactly that).
func TestS89WitnessIsNotRead(t *testing.T) {
	rec := &s89rec{}
	if done := s89Step(deps("factory-pending", "", rec)); done || strings.Join(rec.reconv, ",") != "f1:" {
		t.Fatalf("done %v verdicts %v", done, rec.reconv)
	}
}

// ---- helper start (§3.3 "補排重開", §6) ------------------------------------------------------------------------------

type startRig struct {
	fr      *frRig
	verdict string
	order   []string
	reboots atomic.Int32
	rc      []error
	ticks   chan time.Time
	stop    chan struct{}
	lg      sync.Mutex
	logs    []string
}

func newStart(t *testing.T, verdict string) *startRig {
	return &startRig{fr: newFR(t), verdict: verdict, ticks: make(chan time.Time, 8), stop: make(chan struct{})}
}

func (s *startRig) deps() resetStartDeps {
	return resetStartDeps{
		lock: func() (func(), error) {
			s.order = append(s.order, "lock")
			return func() { s.order = append(s.order, "unlock") }, nil
		},
		clearLeftover: func() error { s.order = append(s.order, "clear-leftover"); return nil },
		mountRO: func() (func(), error) {
			s.order = append(s.order, "mount-ro")
			return func() { s.order = append(s.order, "unmount") }, nil
		},
		root:        s.fr.root,
		verdict:     func() string { return s.verdict },
		pendingPath: filepath.Join(s.fr.run, converge.ResetPendingFile),
		reboot: func() error {
			n := s.reboots.Add(1)
			if int(n) <= len(s.rc) {
				return s.rc[n-1]
			}
			return nil
		},
		delay: 5 * time.Second,
		after: func(time.Duration) <-chan time.Time { return s.ticks },
		stop:  s.stop,
		log: func(f string, a ...any) {
			s.lg.Lock()
			defer s.lg.Unlock()
			s.logs = append(s.logs, fmt.Sprintf(f, a...))
		},
	}
}

func (s *startRig) logged(sub string) bool {
	s.lg.Lock()
	defer s.lg.Unlock()
	for _, l := range s.logs {
		if strings.Contains(l, sub) {
			return true
		}
	}
	return false
}

func waitUntil(t *testing.T, what string, f func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for !f() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out: %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// R14, R41 (FR-G9): the helper died after the reset's commit and before the reboot (HEAD factory, this boot's
// verdict still valid) -> a start schedules the reboot again, after the leftover mount is cleared and HEAD is read
// under the lock. Without this the node would stay up, unclaimed and unclaimable, until someone cut the power.
func TestResetStartupReschedulesTheReboot(t *testing.T) {
	s := newStart(t, "valid")
	defer close(s.stop)
	done := resetStartup(s.deps())
	if got := strings.Join(s.order, ","); got != "lock,clear-leftover,mount-ro,unmount,unlock" {
		t.Fatalf("order: %s", got)
	}
	time.Sleep(30 * time.Millisecond)
	if s.reboots.Load() != 0 {
		t.Fatal("rebooted before the delay")
	}
	s.ticks <- time.Now()
	waitUntil(t, "the reboot", func() bool { return s.reboots.Load() == 1 })
	_ = done
	if !s.fr.pending() || !s.fr.progress() {
		t.Fatal("a start between the commit and the reboot removed a marker")
	}
}

// R15 (FR-G9): both reboots fail -> give up, one log line, no third try.
func TestResetStartupGivesUp(t *testing.T) {
	s := newStart(t, "valid")
	defer close(s.stop)
	s.rc = []error{errors.New("rc 1"), errors.New("rc 1")}
	resetStartup(s.deps())
	for i := 0; i < 3; i++ {
		s.ticks <- time.Now()
	}
	waitUntil(t, "the give-up line", func() bool { return s.logged("giving up") })
	time.Sleep(30 * time.Millisecond)
	if n := s.reboots.Load(); n != 2 {
		t.Fatalf("reboots %d (want 2)", n)
	}
}

// No reboot for anything else: the boot after the reset (factory-pending), an unclaimed node (f1), a claimed node.
func TestResetStartupOnlyBetweenCommitAndReboot(t *testing.T) {
	for _, v := range []string{"factory-pending", "f1", "f5", ""} {
		s := newStart(t, v)
		resetStartup(s.deps())
		s.ticks <- time.Now()
		time.Sleep(30 * time.Millisecond)
		if s.reboots.Load() != 0 {
			t.Fatalf("verdict %q: rebooted", v)
		}
		close(s.stop)
	}
	// a claimed node on a valid boot: HEAD is a generation
	s := newStart(t, "valid")
	defer close(s.stop)
	os.Remove(filepath.Join(s.fr.root, "v2", "reset-progress"))
	base, _ := rstore.HeadBase(s.fr.root)
	if _, err := rstore.Commit(s.fr.root, base, &rstore.Auth{Record: []byte{0xa0}, Root: "!"}, &rstore.Cfg{Country: "US", Channel: "28"}); err != nil {
		t.Fatal(err)
	}
	resetStartup(s.deps())
	s.ticks <- time.Now()
	time.Sleep(30 * time.Millisecond)
	if s.reboots.Load() != 0 {
		t.Fatal("a claimed node was rebooted at helper start")
	}
}

// R44 (§6): the finisher removed reset-progress and died before removing RUNDIR reset-pending -> the start removes
// it (stage 2 would wait for ever on it). With reset-progress still on p5 the RUNDIR file stays.
func TestResetStartupReconcilesRundir(t *testing.T) {
	s := newStart(t, "factory-pending")
	defer close(s.stop)
	resetStartup(s.deps())
	if !s.fr.pending() {
		t.Fatal("RUNDIR reset-pending removed while reset-progress is still on p5")
	}
	os.Remove(filepath.Join(s.fr.root, "v2", "reset-progress"))
	resetStartup(s.deps())
	if s.fr.pending() {
		t.Fatal("RUNDIR reset-pending left although p5 has no reset-progress")
	}
}

// A HEAD that cannot be read (no /v2/HEAD: a v1.6 card; a broken one) is nothing to act on: no reboot, nothing removed.
func TestResetStartupUnreadableHead(t *testing.T) {
	s := newStart(t, "valid")
	defer close(s.stop)
	os.WriteFile(filepath.Join(s.fr.root, "v2", "HEAD"), []byte("garbage\n"), 0o600)
	resetStartup(s.deps())
	s.ticks <- time.Now()
	time.Sleep(30 * time.Millisecond)
	if s.reboots.Load() != 0 || !s.fr.pending() {
		t.Fatalf("reboots %d pending %v", s.reboots.Load(), s.fr.pending())
	}
}

// R42 (FR-G11): a helper killed inside a commit leaves p5 mounted read-write at RUNDIR/p5w. The kernel refuses a
// read-only mount of a device that is mounted read-write (EBUSY), so without clearing it first the new helper could
// not read R at all. clearLeftover unmounts what is there; nothing mounted is not an error.
func TestP5MountLeftoverIsCleared(t *testing.T) {
	kernelRW := true // what the killed helper left
	m := newP5Mount("/dev/none", filepath.Join(t.TempDir(), "p5w"), func(string, ...any) {})
	m.sleep = func(time.Duration) {}
	m.doMount = func(dir string, rw bool) error {
		if kernelRW && !rw {
			return syscall.EBUSY
		}
		return nil
	}
	m.doUnmount = func(dir string, flags int) error {
		if !kernelRW {
			return syscall.EINVAL // not mounted
		}
		kernelRW = false
		return nil
	}
	if _, err := m.mount(false); !errors.Is(err, syscall.EBUSY) {
		t.Fatalf("without clearing: %v (the test's kernel must refuse)", err)
	}
	if err := m.clearLeftover(); err != nil {
		t.Fatalf("clearLeftover: %v", err)
	}
	un, err := m.mount(false)
	if err != nil {
		t.Fatalf("read-only mount after clearing: %v", err)
	}
	un()
	if err := m.clearLeftover(); err != nil {
		t.Fatalf("clearLeftover with nothing mounted: %v", err)
	}
}

// R34 (FR-G14): the finisher and the identity load never hold p5 at the same time — both take RUNDIR helper.flock
// (identity.go, backend_*.go), each through its own helperLock on the same file. While another holder has the lock
// the finisher mounts nothing; once it is released the finisher runs to the end. Negative control: onP5 without
// d.lock -> p5 is mounted while the lock is held -> FAIL.
func TestResetFinishWaitsForHelperFlock(t *testing.T) {
	r := newFR(t)
	d := r.deps()
	node := nodeResetFinish(r.run) // the node's wiring: its lock must be RUNDIR helper.flock
	d.lock = node.lock
	other := &helperLock{path: filepath.Join(r.run, "helper.flock")} // as loadIdentity's own instance
	release, err := other.lock()
	if err != nil {
		t.Fatal(err)
	}
	res := make(chan finishResult, 1)
	go func() { res <- resetFinish(d) }()
	select {
	case got := <-res:
		release()
		t.Fatalf("the finisher ended (%v) while helper.flock was held by the identity load", got)
	case <-time.After(300 * time.Millisecond):
	}
	if r.rw != 0 || !r.progress() || len(r.gens()) != 1 {
		release()
		t.Fatalf("the finisher touched p5 while helper.flock was held: rw mounts %d, progress %v, gens %v", r.rw, r.progress(), r.gens())
	}
	release()
	select {
	case got := <-res:
		if got != finDone || r.progress() || len(r.gens()) != 0 {
			t.Fatalf("after the lock was released: %v, progress %v, gens %v", got, r.progress(), r.gens())
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the finisher did not run after helper.flock was released")
	}
}

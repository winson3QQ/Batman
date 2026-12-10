package main

// The owner factory reset on the helper (docs/design/255-owner-reset.md). The reset makes the node forget its owner;
// it is not a wipe. Three pieces live here:
//
//   - resetStartup (§3.3, §6): once per helper start, before stage 2 and before the identity is loaded — clear a p5
//     mount a killed helper left, schedule the reboot of a reset that was committed but never rebooted, remove a
//     RUNDIR marker the finisher did not get to remove.
//   - resetFinish (§3.4): the boot after a reset (S11 locked the node: HEAD factory + reset-progress), run by the
//     stage-2 loop before stage2.Decide — reclaim every generation on p5, clean the old owner's logs, crash records
//     and network markers on p6, and only then remove reset-progress. Every step can be done again.
//   - cleanP6: the deletes on p6, by directory descriptor: no symbolic link is followed, no mount point crossed.
//
// The finisher does not go through rwrite.Store: the store opens only after the identity loads, and the finisher must
// run on a helper that serves nothing too. Its two pieces on p5 each take helper.flock, as every p5 mount does.

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"batman-prov/converge"
	"batman-prov/rstore"
	"batman-prov/rwrite"

	"golang.org/x/sys/unix"
)

// ---- the finisher ----------------------------------------------------------------------------------------------------

type finishResult int

const (
	finNone finishResult = iota // no reset to finish
	finDone                     // finished this round: stage 2 decides (f1 once p6 is there)
	finWait                     // not finished: no stage 2 this round, look again in 60 s
	finCrit                     // p6 cannot be repaired this boot: reset-progress kept, stage 2 says f5 p6-broken
)

func (r finishResult) String() string { return [...]string{"none", "done", "wait", "crit"}[r] }

type resetFinishDeps struct {
	trial     func() bool            // this is an OTA trial slot (I-4: it writes nothing of R)
	pending   func() bool            // RUNDIR reset-pending (S11 wrote it: HEAD factory + reset-progress)
	lock      func() (func(), error) // helper.flock
	mountRW   func() (func(), error) // p5 read-write at root
	root      string
	crit      func() bool // RUNDIR batman-storage.crit
	p6Mounted func() bool
	// p6Open opens p6's root directory and gives the device it is on; an error when p6 is not a mount of its own
	p6Open       func() (fd int, dev uint64, err error)
	bootID       func() string
	now          func() time.Time
	clearPending func() error // remove RUNDIR reset-pending
	log          func(string, ...any)
}

// onP5 runs f with p5 mounted read-write under helper.flock.
func (d resetFinishDeps) onP5(f func(root string) error) error {
	unlock, err := d.lock()
	if err != nil {
		return err
	}
	defer unlock()
	un, err := d.mountRW()
	if err != nil {
		return err
	}
	defer un()
	return f(d.root)
}

// resetFinish does one round of the finisher (§3.4 steps 0–4).
func resetFinish(d resetFinishDeps) finishResult {
	if !d.pending() {
		return finNone
	}
	if d.trial() {
		return finWait
	}
	crit := d.crit()
	// 1. p5: every generation and every leftover of a cut commit
	if err := d.onP5(rstore.ResetReclaim); err != nil {
		d.log("factory reset: old generations not removed yet: %v", err)
		if !crit {
			return finWait
		}
	}
	// 2. p6
	if crit {
		// crit holds for this boot only; reset-progress stays so that a later boot with a working p6 cleans it
		d.log("factory reset: p6 cannot be repaired this boot: not cleaned, reset-progress kept")
		return finCrit
	}
	if !d.p6Mounted() {
		return finWait
	}
	fd, dev, err := d.p6Open()
	if err != nil {
		d.log("factory reset: p6: %v", err)
		return finWait
	}
	logfd, err := cleanP6(fd, dev)
	unix.Close(fd)
	if err != nil {
		d.log("factory reset: p6 not cleaned yet: %v", err)
		return finWait
	}
	if logfd >= 0 {
		line := fmt.Sprintf("%s %s factory-reset kind=owner\n", d.now().UTC().Format(time.RFC3339), d.bootID())
		if err := writeResetLog(logfd, line); err != nil {
			d.log("factory reset: log line not written (the reset finishes all the same): %v", err)
		}
		unix.Close(logfd)
	}
	// 3. p5: reset-progress, last
	if err := d.onP5(rstore.ResetDone); err != nil {
		d.log("factory reset: reset-progress not removed yet: %v", err)
		return finWait
	}
	// 4. RUNDIR
	if err := d.clearPending(); err != nil && !errors.Is(err, os.ErrNotExist) {
		d.log("factory reset: RUNDIR reset-pending not removed: %v", err)
		return finWait
	}
	d.log("factory reset finished: the node has no owner and can be claimed once stage 2 opens it")
	return finDone
}

// ---- p6 --------------------------------------------------------------------------------------------------------------

// p6Unlinkat and p6OpenLog are the two calls the tests make fail.
var p6Unlinkat = unix.Unlinkat

var p6OpenLog = func(dirfd int, name string) (int, error) {
	return unix.Openat(dirfd, name, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0o600)
}

var errNotOnP6 = errors.New("not on p6")

const dirFlags = unix.O_RDONLY | unix.O_DIRECTORY | unix.O_NOFOLLOW | unix.O_CLOEXEC

// cleanP6 removes everything under log/ and crash/, the three network markers and (#174) time-phone-set in state/, working from p6's root
// directory rootfd (on device dev). It returns log/'s descriptor (-1 when p6 has no log/) for the one new line.
// A name that is a symbolic link is unlinked, never followed; a directory on another device is refused (a mount
// point is not crossed, and p6 itself going away under us is noticed).
func cleanP6(rootfd int, dev uint64) (logfd int, err error) {
	logfd = -1
	defer func() {
		if err != nil && logfd >= 0 {
			unix.Close(logfd)
			logfd = -1
		}
	}()
	for _, name := range []string{"log", "crash"} {
		fd, err := openSubdir(rootfd, name, dev)
		if err != nil {
			return logfd, fmt.Errorf("%s: %w", name, err)
		}
		if fd < 0 {
			continue
		}
		if err := removeContents(fd, dev); err != nil {
			unix.Close(fd)
			return logfd, fmt.Errorf("%s: %w", name, err)
		}
		if err := unix.Fsync(fd); err != nil {
			unix.Close(fd)
			return logfd, fmt.Errorf("%s: %w", name, err)
		}
		if name == "log" {
			logfd = fd
		} else {
			unix.Close(fd)
		}
	}
	fd, err := openSubdir(rootfd, "state", dev)
	if err != nil {
		return logfd, fmt.Errorf("state: %w", err)
	}
	if fd >= 0 {
		defer unix.Close(fd)
		// #174 D7: time-phone-set too — the next owner starts with NTP on until their phone sets the time
		for _, name := range []string{"mesh-expected", "mesh-joined", "ota-armed.mesh", "time-phone-set"} {
			if err := removeEntry(fd, name, dev); err != nil {
				return logfd, fmt.Errorf("state/%s: %w", name, err)
			}
		}
		if err := unix.Fsync(fd); err != nil {
			return logfd, fmt.Errorf("state: %w", err)
		}
	}
	return logfd, nil
}

// openSubdir opens directory name under dirfd: -1 when it is absent or was something else (a link or a file put
// where the directory should be is removed: nothing of the old owner stays under that name).
func openSubdir(dirfd int, name string, dev uint64) (int, error) {
	var st unix.Stat_t
	if err := unix.Fstatat(dirfd, name, &st, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		if errors.Is(err, unix.ENOENT) {
			return -1, nil
		}
		return -1, err
	}
	if st.Mode&unix.S_IFMT != unix.S_IFDIR {
		return -1, p6Unlinkat(dirfd, name, 0)
	}
	fd, err := unix.Openat(dirfd, name, dirFlags, 0)
	if err != nil {
		return -1, err
	}
	if err := unix.Fstat(fd, &st); err != nil {
		unix.Close(fd)
		return -1, err
	}
	if uint64(st.Dev) != dev {
		unix.Close(fd)
		return -1, errNotOnP6
	}
	return fd, nil
}

// removeContents empties the directory fd.
func removeContents(fd int, dev uint64) error {
	names, err := dirNames(fd)
	if err != nil {
		return err
	}
	for _, n := range names {
		if err := removeEntry(fd, n, dev); err != nil {
			return fmt.Errorf("%s: %w", n, err)
		}
	}
	return nil
}

// removeEntry removes name under dirfd: a directory with everything in it, anything else by unlinking the name.
func removeEntry(dirfd int, name string, dev uint64) error {
	var st unix.Stat_t
	if err := unix.Fstatat(dirfd, name, &st, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		if errors.Is(err, unix.ENOENT) {
			return nil
		}
		return err
	}
	if st.Mode&unix.S_IFMT != unix.S_IFDIR {
		return p6Unlinkat(dirfd, name, 0)
	}
	if uint64(st.Dev) != dev {
		return errNotOnP6 // a mount point inside: not ours to empty
	}
	fd, err := unix.Openat(dirfd, name, dirFlags, 0)
	if err != nil {
		return err
	}
	var st2 unix.Stat_t
	if err := unix.Fstat(fd, &st2); err != nil || uint64(st2.Dev) != dev || st2.Ino != st.Ino {
		unix.Close(fd)
		if err == nil {
			err = errNotOnP6 // swapped between the stat and the open
		}
		return err
	}
	err = removeContents(fd, dev)
	unix.Close(fd)
	if err != nil {
		return err
	}
	return p6Unlinkat(dirfd, name, unix.AT_REMOVEDIR)
}

// dirNames lists the directory fd (without . and ..) through a descriptor of its own.
func dirNames(fd int) ([]string, error) {
	dup, err := unix.Openat(fd, ".", dirFlags, 0)
	if err != nil {
		return nil, err
	}
	f := os.NewFile(uintptr(dup), "p6dir")
	defer f.Close()
	return f.Readdirnames(-1)
}

// writeResetLog writes the one line into log/ as a new file: O_CREAT|O_EXCL|O_NOFOLLOW. The directory was just
// emptied; a file already there was put there since — it is removed once and the create tried again.
func writeResetLog(logfd int, line string) error {
	const name = "factory-reset.log"
	fd, err := p6OpenLog(logfd, name)
	if errors.Is(err, unix.EEXIST) {
		if err = p6Unlinkat(logfd, name, 0); err == nil {
			fd, err = p6OpenLog(logfd, name)
		}
	}
	if err != nil {
		return err
	}
	f := os.NewFile(uintptr(fd), name)
	_, err = f.WriteString(line)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

// openP6Root opens the mount point dir and checks it is a mount of its own (its device differs from its parent's):
// with p6 unmounted the same path is an empty directory of the root filesystem.
func openP6Root(dir string) (int, uint64, error) {
	fd, err := unix.Open(dir, dirFlags, 0)
	if err != nil {
		return -1, 0, err
	}
	var st, pst unix.Stat_t
	if err := unix.Fstat(fd, &st); err != nil {
		unix.Close(fd)
		return -1, 0, err
	}
	if err := unix.Fstatat(fd, "..", &pst, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		unix.Close(fd)
		return -1, 0, err
	}
	if st.Dev == pst.Dev {
		unix.Close(fd)
		return -1, 0, fmt.Errorf("%s is not a mount point", dir)
	}
	return fd, uint64(st.Dev), nil
}

const p6Dir = "/opt/batdata"

func nodeResetFinish(rundir string) resetFinishDeps {
	lk := &helperLock{path: filepath.Join(rundir, "helper.flock")}
	mnt := newP5Mount(converge.P5Dev, filepath.Join(rundir, "p5w"), logf)
	exists := func(p string) bool { _, err := os.Lstat(p); return err == nil }
	pending := filepath.Join(rundir, converge.ResetPendingFile)
	return resetFinishDeps{
		trial:   execIsTrial,
		pending: func() bool { return exists(pending) },
		lock:    lk.lock,
		mountRW: func() (func(), error) { return mnt.mount(true) },
		root:    mnt.dir,
		crit:    func() bool { return exists(filepath.Join(rundir, "batman-storage.crit")) },
		p6Mounted: func() bool {
			b, _ := os.ReadFile("/proc/mounts")
			return strings.Contains(string(b), " "+p6Dir+" ")
		},
		p6Open:       func() (int, uint64, error) { return openP6Root(p6Dir) },
		bootID:       bootID,
		now:          time.Now,
		clearPending: func() error { return os.Remove(pending) },
		log:          logf,
	}
}

// ---- helper start ----------------------------------------------------------------------------------------------------

type resetStartDeps struct {
	lock          func() (func(), error)
	clearLeftover func() error // unmount a p5 mount a killed helper left at the helper's mount point
	mountRO       func() (func(), error)
	root          string
	verdict       func() string // this boot's settled verdict code
	pendingPath   string        // RUNDIR reset-pending
	reboot        func() error
	delay         time.Duration
	after         func(time.Duration) <-chan time.Time
	stop          <-chan struct{}
	log           func(string, ...any)
}

// resetStartup runs once at helper start, under helper.flock (§3.3 "補排重開", §6). It reads HEAD read-only; it does
// not need the store or the identity.
//
//   - HEAD factory and this boot's verdict valid: a reset was committed this boot and the helper died before the
//     reboot. The reboot is scheduled again with the same policy (delay, one retry, give up with a log line).
//   - HEAD factory, no reset-progress on p5, RUNDIR reset-pending still there: the finisher was cut after its last
//     write on p5. The RUNDIR file is removed, so stage 2 can open the node.
func resetStartup(d resetStartDeps) (rescheduled bool) {
	unlock, err := d.lock()
	if err != nil {
		d.log("reset start-up: lock: %v", err)
		return false
	}
	factory, progress, err := func() (bool, bool, error) {
		defer unlock()
		if err := d.clearLeftover(); err != nil {
			d.log("reset start-up: a p5 mount left by an earlier helper was not cleared: %v", err)
		}
		un, err := d.mountRO()
		if err != nil {
			return false, false, err
		}
		defer un()
		base, err := rstore.HeadBase(d.root)
		if err != nil {
			return false, false, err
		}
		_, perr := os.Lstat(filepath.Join(d.root, "v2", "reset-progress"))
		return strings.HasPrefix(base, "factory "), !errors.Is(perr, os.ErrNotExist), nil
	}()
	if err != nil {
		d.log("reset start-up: HEAD not read (%v): nothing done", err)
		return false
	}
	if !factory {
		return false
	}
	if d.verdict() == rstore.Valid {
		d.log("a factory reset was committed this boot and has not rebooted yet: rebooting in %s", d.delay)
		go func() {
			if rwrite.RebootOrFail(d.reboot, d.after, d.delay, d.stop, d.log) {
				d.log("the reboot after the factory reset failed twice: giving up; the node finishes the reset at its next boot (reboot it or cut the power)")
			}
		}()
		return true
	}
	if !progress {
		if err := os.Remove(d.pendingPath); err == nil {
			d.log("reset start-up: the reset was finished on p5; RUNDIR reset-pending removed")
		} else if !errors.Is(err, os.ErrNotExist) {
			d.log("reset start-up: RUNDIR reset-pending: %v", err)
		}
	}
	return false
}

func nodeResetStart(rundir string) resetStartDeps {
	lk := &helperLock{path: filepath.Join(rundir, "helper.flock")}
	mnt := newP5Mount(converge.P5Dev, filepath.Join(rundir, "p5w"), logf)
	return resetStartDeps{
		lock:          lk.lock,
		clearLeftover: mnt.clearLeftover,
		mountRO:       func() (func(), error) { return mnt.mount(false) },
		root:          mnt.dir,
		verdict:       settledCode(rundir),
		pendingPath:   filepath.Join(rundir, converge.ResetPendingFile),
		reboot: func() error {
			return exec.Command("/usr/sbin/batman-slot", "reboot", "committed", "factory reset").Run()
		},
		delay: 5 * time.Second,
		after: time.After,
		stop:  make(chan struct{}),
		log:   logf,
	}
}

// clearLeftover unmounts whatever is mounted at the helper's p5 mount point: a helper killed inside a commit leaves p5
// mounted read-write there, and the kernel refuses to mount the same device read-only next to it. Nothing mounted
// (EINVAL), or no directory yet (ENOENT), is not an error. The caller holds helper.flock.
func (m *p5Mount) clearLeftover() error {
	if m.depth > 0 {
		return nil // ours, in use
	}
	err := m.unmount()
	if err == nil {
		m.log("sl3: a p5 mount left by an earlier helper was unmounted")
		return nil
	}
	if errors.Is(err, syscall.EINVAL) || errors.Is(err, syscall.ENOENT) {
		m.stale = false
		return nil
	}
	return err
}

package main

// #174 time.set — the node.TimeOps the helper wires (docs/design/174-rtc-boot-design-v5.md D5, D6, D7; trace
// 174-rtc-trace.md I5, I10, X3, X5): RUNDIR/time.lock, /dev/rtc0, settimeofday, the p6 marker and log, and the
// three tools it runs (batman-faketime, batclock, batman-timesrc — clean environment; the lock file as fd 3).

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/unix"

	"batman-prov/node"
	"batman-prov/provstore"
)

// compiled-in bounds, used only when /usr/share/batman/time-bounds cannot be read (logged)
const (
	timeFloor = int64(1735689600) // 2025-01-01
	timeCeil  = int64(4102444800) // 2100-01-01
	// time.log keeps its last half once it passes this size
	timeLogMax = 64 << 10
)

type timeEnv struct {
	rundir string
	bounds string // /usr/share/batman/time-bounds
	rtcDev string // /dev/rtc0
	p6Open func() (int, uint64, error)
	// run executes a tool with the clean environment; extra (if not nil) becomes the child's fd 3
	run    func(extra *os.File, name string, args ...string) int
	uptime func() uint64
	logf   func(string, ...any)
	// lockWait: how long lock polls (5 s; tests shorten it)
	lockWait time.Duration
}

func nodeTimeEnv(rundir string) *timeEnv {
	return &timeEnv{
		rundir: rundir, bounds: "/usr/share/batman/time-bounds", rtcDev: "/dev/rtc0",
		p6Open: func() (int, uint64, error) { return openP6Root(p6Dir) },
		run: func(extra *os.File, name string, args ...string) int {
			o := provstore.Opts{Timeout: 10 * time.Second, Env: cleanEnv}
			if extra != nil {
				o.ExtraFiles = []*os.File{extra}
			}
			rc, _, se := provstore.ExecSplit(o, name, args...)
			if rc != 0 {
				logf("time.set: %s %v: rc %d %s", name, args, rc, strings.TrimSpace(se))
			}
			return rc
		},
		uptime:   func() uint64 { return uint64(uptime()) },
		logf:     logf,
		lockWait: 5 * time.Second,
	}
}

func (e *timeEnv) ops() *node.TimeOps {
	return &node.TimeOps{
		Lock:       e.lock,
		Bounds:     e.boundsRead,
		V8:         e.v8,
		V8Uptime:   e.v8Uptime,
		NTP:        func() string { return e.word("ntp") },
		HaveRTC:    func() bool { _, err := os.Stat(e.rtcDev); return err == nil },
		ReadRTC:    e.readRTC,
		Rebind:     func() bool { return e.run(nil, "batclock", "rebind") == 0 },
		WriteRTC:   e.writeRTC,
		SetClock:   func(t time.Time) error { tv := unix.NsecToTimeval(t.UnixNano()); return unix.Settimeofday(&tv) },
		Clock:      time.Now,
		SaveFloor:  func() bool { return e.run(nil, "batman-faketime", "save", "--force", "--strict") == 0 },
		Marker:     e.marker,
		MakeMarker: e.makeMarker,
		NTPOff:     func(l *os.File) bool { return e.run(l, "batman-timesrc", "ntp-off", "--locked") == 0 },
		SetV8: func(l *os.File, rtc string) bool {
			return e.run(l, "batman-timesrc", "set", "app", "--locked", "--rtc", rtc) == 0
		},
		Log: e.log,
	}
}

// lock: RUNDIR/time.lock, exclusive, 100 ms polls for at most 5 s. The open file stays the lock (fd 3 of timesrc).
func (e *timeEnv) lock() (func(), *os.File, error) {
	f, err := os.OpenFile(filepath.Join(e.rundir, "time.lock"), os.O_RDWR|os.O_CREATE|unix.O_NOFOLLOW, 0o600)
	if err != nil {
		return nil, nil, err
	}
	deadline := time.Now().Add(e.lockWait)
	for {
		err = unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB)
		if err == nil {
			return func() { f.Close() }, f, nil // closing the last descriptor drops the flock
		}
		if !errors.Is(err, unix.EWOULDBLOCK) || time.Now().After(deadline) {
			f.Close()
			return nil, nil, fmt.Errorf("time.lock: %w", err)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func (e *timeEnv) boundsRead() (int64, int64) {
	b, err := os.ReadFile(e.bounds)
	build, ceil := int64(0), int64(0)
	for _, l := range strings.Split(string(b), "\n") {
		k, v, ok := strings.Cut(strings.TrimSpace(l), "=")
		n, perr := strconv.ParseInt(v, 10, 64)
		if !ok || perr != nil {
			continue
		}
		switch k {
		case "BUILD":
			build = n
		case "CEIL":
			ceil = n
		}
	}
	if err != nil || build == 0 || ceil == 0 {
		e.logf("time.set: %s unreadable (%v) — compiled-in bounds", e.bounds, err)
		return timeFloor, timeCeil
	}
	return build, ceil
}

// word: the first line of a RUNDIR file, trimmed ("" when missing)
func (e *timeEnv) word(name string) string {
	b, err := os.ReadFile(filepath.Join(e.rundir, name))
	if err != nil {
		return ""
	}
	l, _, _ := strings.Cut(string(b), "\n")
	return strings.TrimSpace(l)
}

func (e *timeEnv) v8Field(k string) string {
	for _, f := range strings.Fields(e.word("time")) {
		if a, b, ok := strings.Cut(f, "="); ok && a == k {
			return b
		}
	}
	return ""
}

func (e *timeEnv) v8() (string, string) {
	src, rtc := e.v8Field("source"), e.v8Field("rtc")
	if src == "" {
		src = "unknown"
	}
	if rtc == "" {
		rtc = "unknown"
	}
	return src, rtc
}

func (e *timeEnv) v8Uptime() (uint64, bool) {
	n, err := strconv.ParseUint(e.v8Field("set_uptime"), 10, 64)
	return n, err == nil
}

func (e *timeEnv) readRTC() (time.Time, bool) {
	fd, err := unix.Open(e.rtcDev, unix.O_RDONLY|unix.O_CLOEXEC, 0)
	if err != nil {
		return time.Time{}, false
	}
	defer unix.Close(fd)
	t, err := unix.IoctlGetRTCTime(fd)
	if err != nil {
		return time.Time{}, false // OSF=1 with the backport: -EINVAL
	}
	return time.Date(int(t.Year)+1900, time.Month(t.Mon+1), int(t.Mday), int(t.Hour), int(t.Min), int(t.Sec), 0, time.UTC), true
}

// writeRTC: /dev/rtc0 is opened exclusively by the kernel (dev.c): EBUSY = someone else has it (root, bench) — 3 tries
func (e *timeEnv) writeRTC(t time.Time) error {
	var fd int
	var err error
	for i := 0; i < 3; i++ {
		if fd, err = unix.Open(e.rtcDev, unix.O_WRONLY|unix.O_CLOEXEC, 0); !errors.Is(err, unix.EBUSY) {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if err != nil {
		return err
	}
	defer unix.Close(fd)
	u := t.UTC()
	return unix.IoctlSetRTCTime(fd, &unix.RTCTime{Sec: int32(u.Second()), Min: int32(u.Minute()), Hour: int32(u.Hour()),
		Mday: int32(u.Day()), Mon: int32(u.Month()) - 1, Year: int32(u.Year()) - 1900})
}

// marker (D7, one rule shared with batman-timesrc): p6 mounted AND state/time-phone-set is a regular file
func (e *timeEnv) marker() (bool, bool) {
	root, dev, err := e.p6Open()
	if err != nil {
		return false, false
	}
	defer unix.Close(root)
	st, err := openSubdir(root, "state", dev)
	if err != nil || st < 0 {
		return false, true
	}
	defer unix.Close(st)
	var s unix.Stat_t
	if err := unix.Fstatat(st, "time-phone-set", &s, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		return false, true
	}
	return s.Mode&unix.S_IFMT == unix.S_IFREG, true
}

// makeMarker: a name taken by anything but a regular file is removed (never followed), then created O_EXCL
func (e *timeEnv) makeMarker() error {
	root, dev, err := e.p6Open()
	if err != nil {
		return err
	}
	defer unix.Close(root)
	if err := unix.Mkdirat(root, "state", 0o700); err != nil && !errors.Is(err, unix.EEXIST) {
		return err
	}
	st, err := openSubdir(root, "state", dev)
	if err != nil {
		return err
	}
	if st < 0 {
		return errors.New("p6 state/ is not a directory")
	}
	defer unix.Close(st)
	var s unix.Stat_t
	if err := unix.Fstatat(st, "time-phone-set", &s, unix.AT_SYMLINK_NOFOLLOW); err == nil {
		if s.Mode&unix.S_IFMT == unix.S_IFREG {
			return nil
		}
		flags := 0
		if s.Mode&unix.S_IFMT == unix.S_IFDIR {
			flags = unix.AT_REMOVEDIR
		}
		if err := p6Unlinkat(st, "time-phone-set", flags); err != nil {
			return fmt.Errorf("time-phone-set taken by a non-file: %w", err)
		}
	}
	fd, err := unix.Openat(st, "time-phone-set", unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0o600)
	if err != nil {
		return err
	}
	_, werr := unix.Write(fd, []byte(strconv.FormatUint(e.uptime(), 10)+"\n"))
	if err := unix.Fsync(fd); err != nil && werr == nil {
		werr = err
	}
	unix.Close(fd)
	_ = unix.Fsync(st)
	return werr
}

// log: one line to p6 log/time.log — never through a link; past 64 KiB the last half is kept (O_EXCL tmp + rename)
func (e *timeEnv) log(line string) bool {
	root, dev, err := e.p6Open()
	if err != nil {
		return false
	}
	defer unix.Close(root)
	if err := unix.Mkdirat(root, "log", 0o700); err != nil && !errors.Is(err, unix.EEXIST) {
		return false
	}
	ld, err := openSubdir(root, "log", dev)
	if err != nil || ld < 0 {
		return false
	}
	defer unix.Close(ld)
	var s unix.Stat_t
	if unix.Fstatat(ld, "time.log", &s, unix.AT_SYMLINK_NOFOLLOW) == nil && s.Mode&unix.S_IFMT == unix.S_IFREG && s.Size > timeLogMax {
		e.trimLog(ld, s.Size)
	}
	fd, err := unix.Openat(ld, "time.log", unix.O_WRONLY|unix.O_APPEND|unix.O_CREAT|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0o600)
	if err != nil {
		e.logf("time.set: p6 log/time.log: %v", err)
		return false
	}
	defer unix.Close(fd)
	if err := unix.Fstat(fd, &s); err != nil || s.Mode&unix.S_IFMT != unix.S_IFREG {
		return false
	}
	_, err = unix.Write(fd, []byte(fmt.Sprintf("%d %s\n", e.uptime(), line)))
	return err == nil && unix.Fsync(fd) == nil
}

func (e *timeEnv) trimLog(ld int, size int64) {
	fd, err := unix.Openat(ld, "time.log", unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return
	}
	buf := make([]byte, size/2)
	n, _ := unix.Pread(fd, buf, size-size/2)
	unix.Close(fd)
	keep := buf[:n]
	if i := strings.IndexByte(string(keep), '\n'); i >= 0 {
		keep = keep[i+1:] // whole lines only
	}
	tmp := "time.log.tmp"
	_ = p6Unlinkat(ld, tmp, 0)
	t, err := unix.Openat(ld, tmp, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0o600)
	if err != nil {
		return
	}
	_, werr := unix.Write(t, keep)
	if werr == nil {
		werr = unix.Fsync(t)
	}
	unix.Close(t)
	if werr != nil || unix.Renameat(ld, tmp, ld, "time.log") != nil {
		_ = p6Unlinkat(ld, tmp, 0)
	}
}

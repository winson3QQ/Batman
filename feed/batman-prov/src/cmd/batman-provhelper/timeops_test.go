package main

// #174 time.set's system layer (docs/design/174-rtc-boot-design-v5.md D5, D7; trace 174-rtc-trace.md I5, I10, X5,
// C12): the lock, the p6 marker and log never follow a link, the log keeps its last half, and batman-timesrc --locked
// accepts the lock passed as fd 3 and nothing else (the real script, under busybox). Written before the code.

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"batman-prov/provstore"
)

func tEnv(t *testing.T) (*timeEnv, string, string) {
	t.Helper()
	rd, p6 := t.TempDir(), t.TempDir()
	e := &timeEnv{rundir: rd, bounds: filepath.Join(rd, "bounds"), rtcDev: filepath.Join(rd, "rtc0"),
		p6Open: func() (int, uint64, error) {
			fd, err := unix.Open(p6, dirFlags, 0)
			if err != nil {
				return -1, 0, err
			}
			var st unix.Stat_t
			unix.Fstat(fd, &st)
			return fd, uint64(st.Dev), nil
		},
		uptime: func() uint64 { return 4242 }, logf: func(string, ...any) {}, lockWait: 300 * time.Millisecond}
	return e, rd, p6
}

func TestTimeOpsLock(t *testing.T) {
	e, _, _ := tEnv(t)
	unlock, f, err := e.lock()
	if err != nil || f == nil {
		t.Fatalf("lock: %v", err)
	}
	if _, _, err := e.lock(); err == nil {
		t.Fatal("a second lock while held succeeded")
	}
	unlock()
	u2, _, err := e.lock()
	if err != nil {
		t.Fatalf("lock after unlock: %v", err)
	}
	u2()
}

func TestTimeOpsMarker(t *testing.T) {
	e, _, p6 := tEnv(t)
	st := filepath.Join(p6, "state")
	os.MkdirAll(st, 0o700)
	m := filepath.Join(st, "time-phone-set")
	check := func(want bool, why string) {
		t.Helper()
		if got, mounted := e.marker(); got != want || !mounted {
			t.Fatalf("%s: marker %v mounted %v, want %v", why, got, mounted, want)
		}
	}
	check(false, "absent")
	os.WriteFile(m, nil, 0o600)
	check(true, "regular file")
	os.Remove(m)
	os.Symlink("/etc/passwd", m)
	check(false, "symlink")
	os.Remove(m)
	os.Mkdir(m, 0o700)
	check(false, "directory")
	e.p6Open = func() (int, uint64, error) { return -1, 0, os.ErrNotExist }
	if got, mounted := e.marker(); got || mounted {
		t.Fatalf("p6 not mounted: %v %v", got, mounted)
	}
}

func TestTimeOpsMakeMarkerNeverFollows(t *testing.T) {
	e, _, p6 := tEnv(t)
	outside := filepath.Join(t.TempDir(), "victim")
	os.WriteFile(outside, []byte("keep\n"), 0o600)
	st := filepath.Join(p6, "state")
	os.MkdirAll(st, 0o700)
	m := filepath.Join(st, "time-phone-set")
	os.Symlink(outside, m)
	if err := e.makeMarker(); err != nil {
		t.Fatalf("over a symlink: %v", err)
	}
	if b, _ := os.ReadFile(outside); string(b) != "keep\n" {
		t.Fatalf("the link target was written: %q", b)
	}
	if fi, err := os.Lstat(m); err != nil || !fi.Mode().IsRegular() || fi.Mode().Perm() != 0o600 {
		t.Fatalf("marker %v %v", fi, err)
	}
	os.Remove(m)
	os.Mkdir(m, 0o700)
	if err := e.makeMarker(); err != nil {
		t.Fatalf("over a directory: %v", err)
	}
	if fi, _ := os.Lstat(m); !fi.Mode().IsRegular() {
		t.Fatal("directory not replaced")
	}
	if got, _ := e.marker(); !got {
		t.Fatal("marker() does not see makeMarker's file")
	}
}

func TestTimeOpsLogNeverFollowsAndTrims(t *testing.T) {
	e, _, p6 := tEnv(t)
	outside := filepath.Join(t.TempDir(), "victim")
	os.WriteFile(outside, []byte("keep\n"), 0o600)
	ld := filepath.Join(p6, "log")
	os.MkdirAll(ld, 0o700)
	os.Symlink(outside, filepath.Join(ld, "time.log"))
	if e.log("requested x") {
		t.Fatal("logged through a symlink")
	}
	if b, _ := os.ReadFile(outside); string(b) != "keep\n" {
		t.Fatalf("the link target was written: %q", b)
	}
	os.Remove(filepath.Join(ld, "time.log"))
	big := strings.Repeat("0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcde\n", 1100) // 70400 B
	os.WriteFile(filepath.Join(ld, "time.log"), []byte(big), 0o600)
	if !e.log("result rtc=ok") {
		t.Fatal("log failed")
	}
	b, _ := os.ReadFile(filepath.Join(ld, "time.log"))
	if len(b) > timeLogMax || !strings.HasSuffix(string(b), "4242 result rtc=ok\n") || !strings.HasPrefix(string(b), "0123") {
		t.Fatalf("after trim: %d bytes, tail %q head %q", len(b), string(b[len(b)-30:]), string(b[:4]))
	}
	if !e.log("result again") {
		t.Fatal("second log failed")
	}
}

func TestTimeOpsBoundsAndV8(t *testing.T) {
	e, rd, _ := tEnv(t)
	if b, c := e.boundsRead(); b != timeFloor || c != timeCeil {
		t.Fatalf("missing file: %d %d", b, c)
	}
	os.WriteFile(e.bounds, []byte("FLOOR=1735689600\nCEIL=4102444800\nBUILD=1765324800\n"), 0o644)
	if b, c := e.boundsRead(); b != 1765324800 || c != 4102444800 {
		t.Fatalf("bounds %d %d", b, c)
	}
	if s, r := e.v8(); s != "unknown" || r != "unknown" {
		t.Fatalf("missing V8: %s %s", s, r)
	}
	os.WriteFile(filepath.Join(rd, "time"), []byte("source=app rtc=failed set_uptime=77\n"), 0o600)
	if s, r := e.v8(); s != "app" || r != "failed" {
		t.Fatalf("V8 %s %s", s, r)
	}
	if u, ok := e.v8Uptime(); !ok || u != 77 {
		t.Fatalf("set_uptime %d %v", u, ok)
	}
	os.WriteFile(filepath.Join(rd, "time"), []byte("source=rtc rtc=ok set_uptime=-\n"), 0o600)
	if _, ok := e.v8Uptime(); ok {
		t.Fatal("set_uptime - parsed as a number")
	}
}

// T25 (I5): the real batman-timesrc under busybox, run the way the helper runs it (ExecSplit, clean env, fd 3)
func TestTimeOpsTimesrcLockedFd3(t *testing.T) {
	bb, err := exec.LookPath("busybox")
	if err != nil {
		t.Fatal("busybox is needed for this test (CI installs it)")
	}
	files, _ := filepath.Abs("../../../../batman-provision/files")
	e, rd, _ := tEnv(t)
	os.Chmod(rd, 0o700)
	rundirSh, _ := os.ReadFile(filepath.Join(files, "usr/lib/batman/rundir.sh"))
	rs := filepath.Join(t.TempDir(), "rundir.sh")
	os.WriteFile(rs, []byte(strings.Replace(string(rundirSh), "RUNDIR=/tmp/run/batman", "RUNDIR="+rd, 1)), 0o644) // tmp-trust: ok — a host test: rundir.sh's one definition is pointed at this test's t.TempDir(); nothing runs on a node
	src, err := os.ReadFile(filepath.Join(files, "usr/sbin/batman-timesrc"))
	if err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(t.TempDir(), "timesrc")
	os.WriteFile(script, []byte(strings.ReplaceAll(string(src), "/usr/lib/batman/rundir.sh", rs)), 0o755)
	run := func(extra *os.File) int {
		o := provstore.Opts{Timeout: 10 * time.Second, Env: []string{"PATH=/usr/bin:/bin"}}
		if extra != nil {
			o.ExtraFiles = []*os.File{extra}
		}
		rc, _, _ := provstore.ExecSplit(o, bb, "sh", script, "set", "app", "--locked", "--rtc", "ok")
		return rc
	}
	unlock, lf, err := e.lock()
	if err != nil {
		t.Fatal(err)
	}
	if rc := run(lf); rc != 0 {
		t.Fatalf("with the lock as fd 3: rc %d", rc)
	}
	if s, r := e.v8(); s != "app" || r != "ok" {
		t.Fatalf("V8 after set: %s %s", s, r)
	}
	unlock()
	os.Remove(filepath.Join(rd, "time"))
	if rc := run(nil); rc != 2 {
		t.Fatalf("without fd 3: rc %d, want 2", rc)
	}
	other, _ := os.CreateTemp(t.TempDir(), "other")
	defer other.Close()
	unix.Flock(int(other.Fd()), unix.LOCK_EX)
	if rc := run(other); rc != 2 {
		t.Fatalf("fd 3 another file: rc %d, want 2", rc)
	}
	if _, err := os.Stat(filepath.Join(rd, "time")); err == nil {
		t.Fatal("V8 written without the lock")
	}
}

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

// a real child of this test plays provd: its exe is the sleep binary, its PPid this process; the stub ubus reports
// the "batman-provd instance" pid
func provdChild(t *testing.T, instance string) int {
	t.Helper()
	sl, err := exec.LookPath("sleep")
	if err != nil {
		t.Skip("no sleep")
	}
	c := exec.Command(sl, "30")
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Process.Kill(); c.Wait() })
	exe, _ := os.Readlink("/proc/" + strconv.Itoa(c.Process.Pid) + "/exe")
	oldE := provdExe
	provdExe = exe
	d := t.TempDir()
	write(t, d, "ubus", "#!/bin/sh\ncat "+d+"/svc.json\n", 0o755)
	write(t, d, "svc.json", instance, 0o644)
	old := cleanEnv
	cleanEnv = []string{"PATH=" + d + ":/usr/bin:/bin", "LANG=C"}
	t.Setenv("PATH", d+":"+os.Getenv("PATH"))
	t.Cleanup(func() { cleanEnv, provdExe = old, oldE })
	return c.Process.Pid
}

func svc(pids ...int) string {
	s := `{"batman-provd": {"instances": {`
	for i, p := range pids {
		if i > 0 {
			s += ","
		}
		s += `"instance` + strconv.Itoa(i+1) + `": {"running": true, "pid": ` + strconv.Itoa(p) + `}`
	}
	return s + "}}}"
}

func TestIsProvd(t *testing.T) {
	me := os.Getpid()
	pid := provdChild(t, svc(me))
	if !isProvd(pid) {
		t.Fatal("the child of the instance with the provd exe not recognised")
	}
	if isProvd(me) {
		t.Fatal("a process with another exe recognised")
	}
	other := exec.Command("cat") // a child of the same parent (PPid matches) with another exe
	pr, pw, _ := os.Pipe()
	other.Stdin = pr
	if err := other.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pw.Close(); other.Wait() })
	if isProvd(other.Process.Pid) {
		t.Fatal("a child of the instance with another exe recognised")
	}
	write(t, filepath.Dir(lookUbus(t)), "svc.json", svc(me+1), 0o644)
	if isProvd(pid) {
		t.Fatal("PPid != the instance pid recognised")
	}
	write(t, filepath.Dir(lookUbus(t)), "svc.json", svc(me, me), 0o644) // two instances (even the same pid)
	if isProvd(pid) {
		t.Fatal("two instances: recognised anyway")
	}
	write(t, filepath.Dir(lookUbus(t)), "svc.json", `{"batman-provd": {"instances": {"instance1": {"running": false, "pid": `+strconv.Itoa(me)+`}}}}`, 0o644)
	if isProvd(pid) {
		t.Fatal("an instance that is not running recognised")
	}
	write(t, filepath.Dir(lookUbus(t)), "svc.json", "garbage", 0o644)
	if isProvd(pid) {
		t.Fatal("unreadable ubus answer recognised")
	}
}

func lookUbus(t *testing.T) string {
	p, err := exec.LookPath("ubus")
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestStableWriter(t *testing.T) {
	pid := provdChild(t, svc(os.Getpid()))
	old := stableAfter
	stableAfter = 200 * time.Millisecond
	t.Cleanup(func() { stableAfter = old })
	path := filepath.Join(t.TempDir(), "provd-stable")
	w := &stableWriter{path: path}
	closed := make(chan struct{})
	close(closed)
	w.onPeer(pid, provdUID, closed) // gone before 60 s
	w.onPeer(pid, provdUID+1, make(chan struct{}))
	time.Sleep(400 * time.Millisecond)
	if _, err := os.Stat(path); err == nil {
		t.Fatal("written for a connection that ended early or a wrong uid")
	}
	w.onPeer(pid, provdUID, make(chan struct{}))
	time.Sleep(50 * time.Millisecond)
	if _, err := os.Stat(path); err == nil {
		t.Fatal("written before the connection was open for stableAfter")
	}
	time.Sleep(350 * time.Millisecond)
	b, err := os.ReadFile(path)
	if err != nil || string(b) != bootID()+"\n" {
		t.Fatalf("provd-stable = %q %v, want this boot_id", b, err)
	}
	if !w.done.Load() {
		t.Fatal("not marked done")
	}
}

// provd's three connections (ctl, ro, ops) reach 60 s together: the file is written once, not once per connection
func TestStableWrittenOnceForSeveralConnections(t *testing.T) {
	pid := provdChild(t, svc(os.Getpid()))
	old := stableAfter
	stableAfter = 200 * time.Millisecond
	t.Cleanup(func() { stableAfter = old })
	path := filepath.Join(t.TempDir(), "provd-stable")
	w := &stableWriter{path: path}
	for i := 0; i < 3; i++ {
		w.onPeer(pid, provdUID, make(chan struct{}))
	}
	time.Sleep(900 * time.Millisecond)
	if b, err := os.ReadFile(path); err != nil || string(b) != bootID()+"\n" {
		t.Fatalf("provd-stable = %q %v, want this boot_id", b, err)
	}
	if n := w.writes.Load(); n != 1 {
		t.Fatalf("provd-stable written %d times for three connections of one provd, want 1", n)
	}
}

// a connection of something that is not provd (uid 471 but another exe) never writes it
func TestStableWriterNotProvd(t *testing.T) {
	provdChild(t, svc(os.Getpid()))
	old := stableAfter
	stableAfter = 100 * time.Millisecond
	t.Cleanup(func() { stableAfter = old })
	path := filepath.Join(t.TempDir(), "provd-stable")
	w := &stableWriter{path: path}
	w.onPeer(os.Getpid(), provdUID, make(chan struct{}))
	time.Sleep(300 * time.Millisecond)
	if _, err := os.Stat(path); err == nil {
		t.Fatal("written for a process that is not provd")
	}
}

// #255 chip backend §3.4 (trace T34): a chip fault while serving removes provd-stable and it is not written again
// this boot, whether the fault comes before or after the 60 s. Negative control: without the blocked flag the
// second half finds the file written again.
func TestStableDroppedOnChipFault(t *testing.T) {
	pid := provdChild(t, svc(os.Getpid()))
	old := stableAfter
	stableAfter = 150 * time.Millisecond
	t.Cleanup(func() { stableAfter = old })
	path := filepath.Join(t.TempDir(), "provd-stable")
	w := &stableWriter{path: path}
	w.onPeer(pid, provdUID, make(chan struct{}))
	time.Sleep(400 * time.Millisecond)
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("control: not written without a fault: %v", err)
	}
	w.chipFault()
	if _, err := os.Stat(path); err == nil {
		t.Fatal("provd-stable still there after a chip fault")
	}
	w.done.Store(false) // even a writer that would write again
	w.onPeer(pid, provdUID, make(chan struct{}))
	time.Sleep(400 * time.Millisecond)
	if _, err := os.Stat(path); err == nil {
		t.Fatal("provd-stable written again in the boot of a chip fault")
	}
	// security review, finding 3: "this boot" outlives the process — a helper started again in the same boot (a new
	// stableWriter on the same RUNDIR) does not write the file either
	w3 := &stableWriter{path: path}
	w3.onPeer(pid, provdUID, make(chan struct{}))
	time.Sleep(400 * time.Millisecond)
	if _, err := os.Stat(path); err == nil {
		t.Fatal("provd-stable written by a restarted helper in the boot of a chip fault")
	}
	// a fault before the file was ever written: nothing to remove, and it is never written
	path2 := filepath.Join(t.TempDir(), "provd-stable")
	w2 := &stableWriter{path: path2}
	w2.chipFault()
	w2.chipFault()
	w2.onPeer(pid, provdUID, make(chan struct{}))
	time.Sleep(400 * time.Millisecond)
	if _, err := os.Stat(path2); err == nil {
		t.Fatal("provd-stable written after an earlier chip fault")
	}
}

// a helper that serves nothing still makes the socket dir provd's jail needs (root only: the dir is root:provd 0750)
func TestIdleSockDir(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("needs root (the socket dir is chowned to root:provd)")
	}
	dir := filepath.Join(t.TempDir(), "batman-prov")
	idleSockDir(dir, provdGID)
	fi, err := os.Stat(dir)
	if err != nil || !fi.IsDir() || fi.Mode().Perm() != 0o750 {
		t.Fatalf("socket dir: %v %v, want a 0750 directory", fi, err)
	}
	if ents, _ := os.ReadDir(dir); len(ents) != 0 {
		t.Fatalf("an idle helper left %d entries in the socket dir, want none (no socket: nothing is served)", len(ents))
	}
	idleSockDir(dir, provdGID) // a helper started again finds the dir: kept, not an error
	if _, err := os.Stat(dir); err != nil {
		t.Fatal(err)
	}
}

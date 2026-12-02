package main

// SL-3 §4 (trace N63, helper half): removing a key or an owner, or resetting root's password, ends every root
// dropbear session — a dropbear process whose parent is the dropbear listener and whose real uid is 0 — found from
// /proc, never from a log (a non-root process writing a fake log line ends nothing). The process is pinned with a
// pidfd before it is checked again and signalled, so a pid reused in between is never signalled. Written before the
// code.

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

type fakeProc struct {
	root   string
	opened map[int]bool
	sent   []int
	onOpen func(pid int) // runs between the scan and the re-check (the pid gets reused)
}

func (f *fakeProc) add(t *testing.T, pid, ppid, uid int, exe string) {
	t.Helper()
	d := filepath.Join(f.root, fmt.Sprint(pid))
	os.MkdirAll(d, 0o755)
	os.Remove(filepath.Join(d, "exe"))
	if err := os.Symlink(exe, filepath.Join(d, "exe")); err != nil {
		t.Fatal(err)
	}
	st := fmt.Sprintf("Name:\tx\nState:\tS (sleeping)\nPPid:\t%d\nUid:\t%d\t%d\t%d\t%d\n", ppid, uid, uid, uid, uid)
	os.WriteFile(filepath.Join(d, "status"), []byte(st), 0o644)
}

func (f *fakeProc) procs() procs {
	return procs{root: f.root, self: 999999,
		open: func(pid int) (int, error) {
			f.opened[pid] = true
			if f.onOpen != nil {
				f.onOpen(pid)
			}
			return pid, nil
		},
		send:  func(fd int) error { f.sent = append(f.sent, fd); return nil },
		close: func(int) {}}
}

func TestEndRootSessions(t *testing.T) {
	f := &fakeProc{root: t.TempDir(), opened: map[int]bool{}}
	f.add(t, 1, 0, 0, "/sbin/procd")
	f.add(t, 100, 1, 0, dropbearExe)          // the listener: never
	f.add(t, 200, 100, 0, dropbearExe)        // a root session: ended
	f.add(t, 201, 100, 0, dropbearExe)        // another: ended
	f.add(t, 300, 200, 0, "/bin/ash")         // the session's shell: ends with its session
	f.add(t, 400, 100, 1000, dropbearExe)     // not root: never
	f.add(t, 500, 1, 1000, "/usr/bin/logger") // a non-root process (N63: fakes a log line): never
	f.add(t, 600, 500, 0, dropbearExe)        // a dropbear whose parent is not the listener: never
	os.WriteFile(filepath.Join(f.root, "self"), nil, 0o644)
	k, err := f.procs().endRootSessions()
	if err != nil || k != 2 || len(f.sent) != 2 || f.sent[0]+f.sent[1] != 401 {
		t.Fatalf("ended %d %v sent %v", k, err, f.sent)
	}
	// the pid is reused between the scan and the pidfd: re-checked after the pin → not signalled
	f = &fakeProc{root: t.TempDir(), opened: map[int]bool{}}
	f.add(t, 1, 0, 0, "/sbin/procd")
	f.add(t, 100, 1, 0, dropbearExe)
	f.add(t, 200, 100, 0, dropbearExe)
	f.onOpen = func(pid int) { f.add(t, pid, 1, 0, "/usr/sbin/uhttpd") }
	if k, _ := f.procs().endRootSessions(); k != 0 || len(f.sent) != 0 {
		t.Fatalf("a reused pid was signalled: %v", f.sent)
	}
	// no /proc → an error, never "nothing to end"
	if _, err := (procs{root: filepath.Join(t.TempDir(), "none")}).endRootSessions(); err == nil {
		t.Fatal("an unreadable /proc ended nothing without an error")
	}
}

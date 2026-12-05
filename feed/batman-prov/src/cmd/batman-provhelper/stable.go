package main

// provd-stable (254-p3-impl §3.7.6 (b)): when a connection of THE provd (F11: its PPid is the batman-provd procd
// instance — ujail —, its uid 471, its exe /usr/bin/batman-provd) has been open for 60 s, write
// $RUNDIR/provd-stable = this boot_id. autocommit reads it before it commits a trial.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

var (
	provdExe     = "/usr/bin/batman-provd"
	procDir      = "/proc"
	stableAfter  = 60 * time.Second
	provdService = "batman-provd"
)

type stableWriter struct {
	path string // $RUNDIR/provd-stable
	done atomic.Bool
	// writes counts the writes of the file by this process (one per boot is the rule; the test reads it)
	writes atomic.Int32
	// mu orders a write against chipFault; blocked = a chip fault was seen this boot, the file is never written again
	mu      sync.Mutex
	blocked bool
}

// chipFault (docs/design/255-chip-backend.md §3.4): the chip failed while the helper was serving, and failed again at
// the one immediate retry. provd-stable is removed and not written again this boot, so a trial is not confirmed on
// a node whose chip does not work; on a committed slot the file has no reader left and nothing changes. The helper
// is the file's only writer.
func (w *stableWriter) chipFault() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.blocked {
		return
	}
	w.blocked = true
	// the marker makes "this boot" outlive this process: a helper that procd starts again in the same boot must not
	// write the file either (RUNDIR is tmpfs: the marker is gone at the next boot). Security review of slice 2,
	// finding 3.
	merr := os.WriteFile(w.path+blockedSuffix, nil, 0o600)
	err := os.Remove(w.path)
	logf("chip fault while serving: provd-stable is dropped for this boot (remove: %v, marker: %v)", err, merr)
}

// blockedSuffix: $RUNDIR/provd-stable.chip-fault, written by chipFault.
const blockedSuffix = ".chip-fault"

// faulted: a chip fault was seen in this boot, by this process or an earlier one.
func (w *stableWriter) faulted() bool {
	if w.blocked {
		return true
	}
	_, err := os.Lstat(w.path + blockedSuffix)
	return err == nil
}

// onPeer: sock.Server.OnPeer
func (w *stableWriter) onPeer(pid, uid int, closed <-chan struct{}) {
	if w.done.Load() || uid != provdUID {
		return
	}
	after, exe := stableAfter, provdExe // taken now: the goroutine never reads a setting that may change under it
	go func() {
		select {
		case <-closed:
			return
		case <-time.After(after):
		}
		if w.done.Load() || !isProvdExe(pid, exe) {
			return
		}
		w.mu.Lock()
		defer w.mu.Unlock()
		// provd holds several connections (ctl, ro, ops) opened in the same second: each has its own goroutine here
		// and all of them pass the check above before the first one writes. Looked at again under the lock, so the
		// file is written once (two "written" lines for one boot on the bench nodes, 2026-12-05).
		if w.done.Load() || w.faulted() {
			return
		}
		if err := writeStable(w.path, bootID()); err != nil {
			logf("provd-stable: %v", err)
			return
		}
		w.writes.Add(1)
		w.done.Store(true)
		logf("provd stable for %s: %s written", after, w.path)
	}()
}

// isProvd: exe = /usr/bin/batman-provd and PPid = the batman-provd instance pid procd reports
func isProvd(pid int) bool { return isProvdExe(pid, provdExe) }

func isProvdExe(pid int, want string) bool {
	exe, err := os.Readlink(filepath.Join(procDir, strconv.Itoa(pid), "exe"))
	if err != nil || exe != want {
		return false
	}
	b, err := os.ReadFile(filepath.Join(procDir, strconv.Itoa(pid), "status"))
	if err != nil {
		return false
	}
	ppid := -1
	for _, l := range strings.Split(string(b), "\n") {
		if v, ok := strings.CutPrefix(l, "PPid:"); ok {
			ppid, _ = strconv.Atoi(strings.TrimSpace(v))
		}
	}
	ip := instancePid()
	return ppid > 0 && ip > 0 && ppid == ip
}

// instancePid: ubus call service list {"name": "batman-provd"} -> the running instance's pid (0 = none / unknown)
func instancePid() int {
	rc, out := run(nil, "ubus", "call", "service", "list", `{"name":"`+provdService+`"}`)
	if rc != 0 {
		return 0
	}
	var sl map[string]struct {
		Instances map[string]struct {
			Running bool `json:"running"`
			Pid     int  `json:"pid"`
		} `json:"instances"`
	}
	if json.Unmarshal([]byte(out), &sl) != nil {
		return 0
	}
	pid := 0
	for _, in := range sl[provdService].Instances {
		if in.Running && in.Pid > 0 {
			if pid != 0 {
				return 0 // more than one instance: not the layout F11 describes
			}
			pid = in.Pid
		}
	}
	return pid
}

func writeStable(path, boot string) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(boot+"\n"), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

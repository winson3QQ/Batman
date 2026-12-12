package main

// SL-3 §4: ending root's dropbear sessions (after a key or owner removal, a root password reset). A session is a
// dropbear process whose parent is a dropbear process (the listener forks one per connection) and whose real uid is 0;
// found from /proc only (no log is read: N63). Each one is pinned with a pidfd, checked again (the pid may have been
// reused between the scan and the pin), then sent SIGTERM through the pidfd. Ending the session ends its shell.

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"time"
	"strings"

	"golang.org/x/sys/unix"

	"batman-prov/ckeys"
)

const dropbearExe = "/usr/sbin/dropbear"

type procs struct {
	root  string
	self  int
	open  func(pid int) (int, error)
	send  func(fd int) error
	close func(fd int)
}

var nodeProcs = procs{root: "/proc", self: os.Getpid(),
	open:  func(pid int) (int, error) { return unix.PidfdOpen(pid, 0) },
	send:  func(fd int) error { return unix.PidfdSendSignal(fd, unix.SIGTERM, nil, 0) },
	close: func(fd int) { unix.Close(fd) }}

// status: PPid and the real uid from /proc/<pid>/status.
func (p procs) status(pid int) (ppid, uid int, ok bool) {
	b, err := os.ReadFile(filepath.Join(p.root, strconv.Itoa(pid), "status"))
	if err != nil {
		return 0, 0, false
	}
	ppid, uid = -1, -1
	for _, l := range strings.Split(string(b), "\n") {
		f := strings.Fields(l)
		switch {
		case len(f) >= 2 && f[0] == "PPid:":
			ppid, _ = strconv.Atoi(f[1])
		case len(f) >= 2 && f[0] == "Uid:":
			uid, _ = strconv.Atoi(f[1])
		}
	}
	return ppid, uid, ppid >= 0 && uid >= 0
}

func (p procs) exe(pid int) string {
	s, _ := os.Readlink(filepath.Join(p.root, strconv.Itoa(pid), "exe"))
	return s
}

func (p procs) isSession(pid int) bool {
	if pid == p.self || p.exe(pid) != dropbearExe {
		return false
	}
	ppid, uid, ok := p.status(pid)
	return ok && uid == 0 && ppid > 1 && p.exe(ppid) == dropbearExe
}

func (p procs) endRootSessions() (int, error) {
	ents, err := os.ReadDir(p.root)
	if err != nil {
		return 0, err
	}
	n := 0
	var errs []error
	for _, e := range ents {
		pid, err := strconv.Atoi(e.Name())
		if err != nil || !p.isSession(pid) {
			continue
		}
		fd, err := p.open(pid)
		if err != nil {
			continue // gone already
		}
		if p.isSession(pid) { // pinned: this is the process the pidfd refers to, or it is gone and the signal fails
			if err := p.send(fd); err == nil {
				n++
			} else if !errors.Is(err, unix.ESRCH) {
				errs = append(errs, fmt.Errorf("pid %d: %w", pid, err))
			}
		}
		p.close(fd)
	}
	return n, errors.Join(errs...)
}

// silenceDownFor: how long silence waits for `wifi down` (it took 1–2 s on 47ee and 6c89) before the link-down.
const silenceDownFor = 8 * time.Second

// radioDown: §4 — silence takes every radio down, a leave the HaLow mesh radio; uci is not written (S11 applies R
// at the next boot).
func radioDown(all bool) error {
	args := []string{"down"}
	if !all {
		r, err := ckeys.MeshRadio(ckeys.NodeUCI)
		if err != nil {
			return err
		}
		args = append(args, r)
	}
	// bounded (code review MAJOR-1): a netifd that does not answer must not hold the node's mutex for ever
	// silence (all): a shorter limit. The links are already down when this runs (Node.RadiosOff); a netifd that
	// does not answer still holds this call for about half a minute (the limit, then the group's TERM and KILL waits)
	limit := applyRadioFor
	if all {
		limit = silenceDownFor
	}
	if out, err := runT(limit, "/sbin/wifi", args...); err != nil {
		return fmt.Errorf("wifi %s: %v (%s)", strings.Join(args, " "), err, strings.TrimSpace(out))
	}
	return nil
}

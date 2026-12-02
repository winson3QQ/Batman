package node

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
)

// otaBusy: a batman-slot holds the slot lock — a kernel flock on $RUNDIR/batman-slot.flock (254-p3-impl §3.7.3).
// A shared, non-blocking try on a fresh fd that is closed again at once (never kept: a held shared lock would make
// batman-slot's own exclusive lock fail). No lock file = no writer this boot; cannot tell = busy (fail-closed).
func (n *Node) otaBusy() bool {
	if n.upd != nil && (n.upd.isWorking() || n.upd.windowOpen()) { // §3.1-5 / -7: the worker writes the other slot,
		return true // or a 126 MB upload is under way (a network reload would cut it)
	}
	return SlotLockHeld(n.P.RunDir)
}

// SlotLockHeld: the flock half of otaBusy (the worker's orphan check uses it without counting itself).
func SlotLockHeld(runDir string) bool {
	f, err := os.OpenFile(filepath.Join(runDir, "batman-slot.flock"), os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
	if err != nil {
		return !errors.Is(err, os.ErrNotExist)
	}
	defer f.Close()
	if syscall.Flock(int(f.Fd()), syscall.LOCK_SH|syscall.LOCK_NB) != nil {
		return true
	}
	_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
	return false
}

package rstore

// The owner factory reset's writes of R (docs/design/255-owner-reset.md §3.3, §3.4). As Commit: only the helper calls
// these, holding helper.flock, on a read-write mount of p5 at root. The reset forgets the owner; it is not a wipe.
//
//	ResetCommit   this boot: reset-progress, then HEAD "gen N <sha>" -> "factory N" (the single commit point)
//	ResetReclaim  next boot: every generation and every leftover of a cut commit
//	ResetDone     next boot, last: reset-progress
//
// A cut anywhere leaves either the claimed node (before the HEAD rename) or a factory HEAD with reset-progress
// (after it); every step can be done again.

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// ResetSteps are the fault points of ResetCommit, in order (tests stop it at each one).
var ResetSteps = []string{"reset-progress-tmp", "reset-progress-rename", "reset-head-tmp", "reset-head-rename"}

const resetProgressName = "reset-progress"

// ResetCommit turns HEAD's generation into "factory N" (N = that generation's number), only if HEAD is still base and
// is a generation. reset-progress is in place before HEAD changes, so the next boot's S11 always sees a reset to
// finish (rstore.resetPending). It returns N. bootID goes into reset-progress; nothing of the owner does.
func ResetCommit(root, base, bootID string) (uint64, error) {
	v2 := filepath.Join(root, "v2")
	hs, err := readHeadForWrite(v2)
	if err != nil {
		return 0, err
	}
	if hs.line2 != base {
		return 0, ErrStale
	}
	if !hs.isGen {
		return 0, errors.New("rstore: HEAD holds no generation: nothing to reset")
	}
	rp := filepath.Join(v2, resetProgressName)
	if err := step("reset-progress-tmp"); err != nil {
		return 0, err
	}
	if err := writeFileSync(rp+".tmp", []byte("batman-reset 1\nkind owner\nboot "+bootID+"\n")); err != nil {
		os.Remove(rp + ".tmp")
		return 0, err
	}
	if err := step("reset-progress-rename"); err != nil {
		return 0, err
	}
	if err := os.Rename(rp+".tmp", rp); err != nil {
		return 0, err
	}
	if err := fsyncDir(v2); err != nil {
		return 0, err
	}
	if err := step("reset-head-tmp"); err != nil {
		return 0, err
	}
	body := fmt.Sprintf("batman-r %d\nfactory %d\n", FormatVersion, hs.gen)
	if err := writeFileSync(filepath.Join(v2, "HEAD.tmp"), []byte(body+"sum "+sha256Hex([]byte(body))[:16]+"\n")); err != nil {
		return 0, err
	}
	if err := step("reset-head-rename"); err != nil {
		return 0, err
	}
	if err := os.Rename(filepath.Join(v2, "HEAD.tmp"), filepath.Join(v2, "HEAD")); err != nil {
		return 0, err
	}
	if err := fsyncDir(v2); err != nil {
		return hs.gen, fmt.Errorf("%w: %w", ErrAfterCommitPoint, err)
	}
	return hs.gen, nil
}

// factoryHeadForReset: the finisher's two writes run only on a readable factory HEAD.
func factoryHeadForReset(v2 string) error {
	hs, err := readHeadForWrite(v2)
	if err != nil {
		return err
	}
	if hs.isGen {
		return errors.New("rstore: HEAD holds a generation: not a reset to finish")
	}
	return nil
}

// ResetReclaim removes every generation (the keep set is empty) and what a cut commit left: .stage, HEAD.tmp,
// reset-progress.tmp. identity/, HEAD and reset-progress stay.
func ResetReclaim(root string) error {
	v2 := filepath.Join(root, "v2")
	if err := factoryHeadForReset(v2); err != nil {
		return err
	}
	if err := os.RemoveAll(filepath.Join(v2, ".stage")); err != nil {
		return err
	}
	for _, n := range []string{"HEAD.tmp", resetProgressName + ".tmp"} {
		if err := removeIfExists(filepath.Join(v2, n)); err != nil {
			return err
		}
	}
	if err := reclaim(v2, nil); err != nil {
		return err
	}
	return fsyncDir(v2)
}

// ResetDone removes reset-progress (absent already is done) and syncs the directory: the reset is finished.
func ResetDone(root string) error {
	v2 := filepath.Join(root, "v2")
	if err := factoryHeadForReset(v2); err != nil {
		return err
	}
	if err := removeIfExists(filepath.Join(v2, resetProgressName)); err != nil {
		return err
	}
	return fsyncDir(v2)
}

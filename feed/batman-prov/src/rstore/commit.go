package rstore

// The write side of R (docs/design/255-state-layout.md §7): only the helper calls this, holding helper.flock, on a
// read-write mount of p5 at root. The single commit point is the rename of HEAD.tmp onto HEAD; a power cut anywhere
// leaves the old or the new generation, and the next commit removes what a cut left behind (step 2).

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// CommitSteps are the fault points of a commit, in order (tests stop a commit at each one).
var CommitSteps = []string{"clean", "stage-files", "stage-manifest", "gen-rename", "head-tmp", "head-rename", "reclaim"}

// faultAt is nil in production; tests return an error to stop the commit before that step.
var faultAt func(step string) error

func step(s string) error {
	if faultAt != nil {
		return faultAt(s)
	}
	return nil
}

// headState is what a writer needs from HEAD: it must be readable and verified, else nothing is written.
type headState struct {
	line2   string // "factory <n>" | "gen <N> <sha>"
	gen     uint64 // HEAD's generation (0 when factory)
	lastGen uint64 // factory's last_gen
	isGen   bool
}

func readHeadForWrite(v2 string) (headState, error) {
	h, err := readFile(filepath.Join(v2, "HEAD"))
	if err != nil {
		return headState{}, fmt.Errorf("rstore: HEAD: %w", err)
	}
	lines := strings.Split(strings.TrimSuffix(string(h), "\n"), "\n")
	if len(lines) != 3 || lines[2] != "sum "+sha256Hex([]byte(lines[0] + "\n" + lines[1] + "\n"))[:16] {
		return headState{}, errors.New("rstore: HEAD is broken: not written over")
	}
	if lines[0] != fmt.Sprintf("batman-r %d", FormatVersion) {
		return headState{}, fmt.Errorf("rstore: HEAD format %q is not %d: not written over", lines[0], FormatVersion)
	}
	f := strings.Fields(lines[1])
	switch {
	case len(f) == 2 && f[0] == "factory":
		lg, err := strconv.ParseUint(f[1], 10, 64)
		if err != nil {
			return headState{}, errors.New("rstore: HEAD factory line broken")
		}
		return headState{line2: lines[1], lastGen: lg}, nil
	case len(f) == 3 && f[0] == "gen":
		g, err := strconv.ParseUint(f[1], 10, 64)
		if err != nil {
			return headState{}, errors.New("rstore: HEAD gen line broken")
		}
		if v := checkGen(v2, g, f[2]); v.Code != Valid {
			return headState{}, fmt.Errorf("rstore: HEAD generation %d does not verify (%s): not written over", g, v.Reason)
		}
		return headState{line2: lines[1], gen: g, isGen: true}, nil
	}
	return headState{}, errors.New("rstore: HEAD line 2 broken")
}

// genNumbers lists every gen-<n> directory on disk.
func genNumbers(v2 string) []uint64 {
	m, _ := filepath.Glob(filepath.Join(v2, "gen-*"))
	var out []uint64
	for _, p := range m {
		if n, err := strconv.ParseUint(strings.TrimPrefix(filepath.Base(p), "gen-"), 10, 64); err == nil {
			out = append(out, n)
		}
	}
	return out
}

// ErrStale: HEAD on disk is not the one the caller computed from (SL-3 C2); nothing was written. The caller rereads.
var ErrStale = errors.New("rstore: HEAD moved since it was read")

// ErrAfterCommitPoint wraps an error after HEAD was renamed (the reclaim): the new generation IS HEAD (SL-3 I4).
var ErrAfterCommitPoint = errors.New("rstore: committed; cleanup after the commit point failed")

// HeadBase is HEAD's line 2 ("factory <n>" | "gen <N> <sha>") after the same checks a writer makes: the base a caller
// passes to Commit.
func HeadBase(root string) (string, error) {
	hs, err := readHeadForWrite(filepath.Join(root, "v2"))
	return hs.line2, err
}

// ReadHead is C1's read: HEAD's base and, when HEAD is a generation, its auth and cfg (nil on a factory HEAD), with
// the checks of a writer (HEAD verified, files against the MANIFEST).
func ReadHead(root string) (string, *Auth, *Cfg, error) {
	v2 := filepath.Join(root, "v2")
	hs, err := readHeadForWrite(v2)
	if err != nil {
		return "", nil, nil, err
	}
	if !hs.isGen {
		return hs.line2, nil, nil, nil
	}
	_, a, c, err := readGen(root, hs.gen, strings.Fields(hs.line2)[2])
	if err != nil {
		return "", nil, nil, err
	}
	return hs.line2, a, c, nil
}

// NextGen is the number the next Commit will use while nothing else writes (the caller holds helper.flock).
func NextGen(root string) (uint64, error) {
	v2 := filepath.Join(root, "v2")
	hs, err := readHeadForWrite(v2)
	if err != nil {
		return 0, err
	}
	return nextGen(v2, hs), nil
}

// nextGen: §3 numbers only go up — HEAD's N, last_gen, every generation on disk (orphans included), plus one.
func nextGen(v2 string, hs headState) uint64 {
	n := hs.gen
	if hs.lastGen > n {
		n = hs.lastGen
	}
	for _, g := range genNumbers(v2) {
		if g > n {
			n = g
		}
	}
	return n + 1
}

// Commit writes a and c as a new generation and makes it HEAD (design §7 steps 2–7), only if HEAD is still base
// (SL-3 C2: compare and swap; the caller holds helper.flock across read, compute and commit). Returns the new number.
// SL-3 keeps no lkg: after the commit only HEAD's generation remains.
func Commit(root, base string, a *Auth, c *Cfg) (uint64, error) {
	if err := Pair(a, c); err != nil {
		return 0, err
	}
	ab, err := a.Encode()
	if err != nil {
		return 0, err
	}
	cb, err := c.Encode()
	if err != nil {
		return 0, err
	}
	v2 := filepath.Join(root, "v2")
	hs, err := readHeadForWrite(v2)
	if err != nil {
		return 0, err
	}
	if hs.line2 != base {
		return 0, ErrStale
	}
	keep := map[uint64]bool{}
	if hs.isGen {
		keep[hs.gen] = true
	}
	n := nextGen(v2, hs)

	// 2. clean what a cut commit left: .stage, HEAD.tmp, generations outside the keep set; with HEAD on a
	// generation a leftover reset-progress too. identity/, wtxn and .t16-progress are never touched (lkg and v1
	// .txn are T8's to remove).
	if err := step("clean"); err != nil {
		return 0, err
	}
	if err := os.RemoveAll(filepath.Join(v2, ".stage")); err != nil {
		return 0, err
	}
	if err := removeIfExists(filepath.Join(v2, "HEAD.tmp")); err != nil {
		return 0, err
	}
	if err := reclaim(v2, keep); err != nil {
		return 0, err
	}
	if hs.isGen {
		for _, n := range []string{"reset-progress", "reset-progress.tmp"} { // a reset cut before its commit point
			if err := removeIfExists(filepath.Join(v2, n)); err != nil {
				return 0, err
			}
		}
	}

	// 4. the new generation in .stage: every file tmp -> fsync -> rename, MANIFEST last, then the directory
	if err := step("stage-files"); err != nil {
		return 0, err
	}
	sd := filepath.Join(v2, ".stage", fmt.Sprintf("gen-%d", n))
	if err := os.MkdirAll(sd, 0o700); err != nil {
		return 0, err
	}
	os.Chmod(filepath.Join(v2, ".stage"), 0o700)
	if err := writeSync(filepath.Join(sd, "auth.cbor"), ab); err != nil {
		return 0, err
	}
	if err := writeSync(filepath.Join(sd, "cfg.cbor"), cb); err != nil {
		return 0, err
	}
	if err := step("stage-manifest"); err != nil {
		return 0, err
	}
	man := []byte("parent " + sha256Hex([]byte(hs.line2)) + "\n" + sha256Hex(ab) + " auth.cbor\n" + sha256Hex(cb) + " cfg.cbor\n")
	if err := writeSync(filepath.Join(sd, "MANIFEST"), man); err != nil {
		return 0, err
	}
	if err := fsyncDir(sd); err != nil {
		return 0, err
	}

	// 5. .stage/gen-n -> gen-n
	if err := step("gen-rename"); err != nil {
		return 0, err
	}
	gd := filepath.Join(v2, fmt.Sprintf("gen-%d", n))
	if err := os.Rename(sd, gd); err != nil {
		return 0, err
	}
	if err := fsyncDir(v2); err != nil {
		return 0, err
	}

	// 6. HEAD.tmp -> HEAD: the single commit point
	if err := step("head-tmp"); err != nil {
		return 0, err
	}
	body := fmt.Sprintf("batman-r %d\ngen %d %s\n", FormatVersion, n, sha256Hex(man))
	if err := writeFileSync(filepath.Join(v2, "HEAD.tmp"), []byte(body+"sum "+sha256Hex([]byte(body))[:16]+"\n")); err != nil {
		return 0, err
	}
	if err := step("head-rename"); err != nil {
		return 0, err
	}
	if err := os.Rename(filepath.Join(v2, "HEAD.tmp"), filepath.Join(v2, "HEAD")); err != nil {
		return 0, err
	}
	if err := fsyncDir(v2); err != nil {
		return 0, err
	}

	// 7. reclaim every generation but the new HEAD's; a plain unlink (design v5, U-e)
	if err := step("reclaim"); err != nil {
		return n, fmt.Errorf("%w: %w", ErrAfterCommitPoint, err)
	}
	if err := reclaim(v2, map[uint64]bool{n: true}); err != nil {
		return n, fmt.Errorf("%w: %w", ErrAfterCommitPoint, err)
	}
	return n, nil
}

func reclaim(v2 string, keep map[uint64]bool) error {
	for _, g := range genNumbers(v2) {
		if !keep[g] {
			if err := os.RemoveAll(filepath.Join(v2, fmt.Sprintf("gen-%d", g))); err != nil {
				return err
			}
		}
	}
	return nil
}

func removeIfExists(p string) error {
	if err := os.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// writeFileSync writes p (0600, truncating) and fsyncs it.
func writeFileSync(p string, b []byte) error {
	f, err := os.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

// writeSync: p.tmp -> fsync -> rename onto p.
func writeSync(p string, b []byte) error {
	tmp := p + ".tmp"
	if err := writeFileSync(tmp, b); err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, p)
}

func fsyncDir(d string) error {
	f, err := os.Open(d)
	if err != nil {
		return err
	}
	err = f.Sync()
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

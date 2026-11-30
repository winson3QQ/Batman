// Package rstore reads R, the single source of truth on p5 (/v2/), and gives the stage-1 boot verdict.
// Design: docs/design/255-state-layout.md §3–§5. Stage 1 reads R only (never p6, never the overlay) and never
// writes. A read error is never treated as "absent": only ENOENT is absence; anything else is F5 unreadable.
package rstore

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"batman-prov/provstore"
)

// Verdict codes (RUNDIR `verdict`, design §12).
const (
	Valid          = "valid"
	FactoryPending = "factory-pending"
	F7             = "f7"
	F5             = "f5"
)

// F5 reasons (coarse codes; design §5.2 / lifecycle §3).
const (
	ReasonUnreadable       = "unreadable"
	ReasonMissing          = "missing"
	ReasonBroken           = "broken"
	ReasonTooNew           = "too-new"
	ReasonIdentity         = "identity"
	ReasonIdentityLost     = "identity-lost"
	ReasonConversionBroken = "conversion-broken"
)

// FormatVersion is the R format this code reads (HEAD line 1 "batman-r <n>"). Any change to R's format raises it.
const FormatVersion = 1

// Verdict is the stage-1 result.
type Verdict struct {
	Code      string
	Reason    string // set when Code == F5
	Gen       uint64 // Valid: the generation HEAD points at
	Sha       string // Valid: the MANIFEST sha HEAD names (CopyGen checks it again; not in the child line)
	LastGen   uint64 // FactoryPending: last_gen from the factory line
	ResumeT16 bool   // /v2/.t16-progress exists: the v1.6 conversion must be resumed
	// ResetPending: FactoryPending with /v2/reset-progress present (or unreadable): T8 / TF is finishing, stage 2
	// must not run (design §5.2).
	ResetPending bool
}

// MaxFile bounds every file read from p5. R's files are small (host keys ≤ 8 KiB each, the record well under that);
// a bigger one is not ours.
const MaxFile = 1 << 20

// readFile is swapped by tests to inject read errors.
var readFile = safeRead

// ReadFile is the one way to read a file of the mounted p5 (regular file, no symlink, no block, at most MaxFile).
func ReadFile(p string) ([]byte, error) { return readFile(p) }

// safeRead reads a regular file of at most MaxFile bytes without following a symlink in the last component and
// without blocking on a FIFO or device (security re-review #455: p5 is attacker-controlled under physical capture;
// the mount itself is nosymfollow, converge.MountP5). ENOENT stays ENOENT (absence); anything else is an error.
func safeRead(p string) ([]byte, error) {
	f, err := os.OpenFile(p, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() {
		return nil, fmt.Errorf("%s: not a regular file", p)
	}
	b, err := io.ReadAll(io.LimitReader(f, MaxFile+1))
	if err != nil {
		return nil, err
	}
	if len(b) > MaxFile {
		return nil, fmt.Errorf("%s: over %d bytes", p, MaxFile)
	}
	return b, nil
}

func f5(reason string) Verdict { return Verdict{Code: F5, Reason: reason} }

// absent reports whether err means "the file does not exist" (and nothing else).
func absent(err error) bool { return errors.Is(err, fs.ErrNotExist) }

// Stage1 gives the verdict for the p5 root mounted at root. liveID returns the node's live identity (chip or file
// identity); it is consulted only for a valid generation.
func Stage1(root string, liveID func() (string, error)) Verdict {
	v2 := filepath.Join(root, "v2")
	resume := false
	if _, err := readFile(filepath.Join(v2, ".t16-progress")); err == nil {
		resume = true
	} else if !absent(err) {
		return f5(ReasonUnreadable)
	}
	h, err := readFile(filepath.Join(v2, "HEAD"))
	if err != nil {
		if !absent(err) {
			return f5(ReasonUnreadable)
		}
		v := noHead(root)
		v.ResumeT16 = resume && v.Code == F7
		return v
	}
	v := parseHead(v2, h, liveID)
	v.ResumeT16 = resume && v.Code == Valid
	return v
}

// noHead: no /v2/HEAD. A valid v1.6 layout is F7 (conversion); the v=2 stub without HEAD is a broken conversion.
func noHead(root string) Verdict {
	m, err := readFile(filepath.Join(root, "prov.meta"))
	if err != nil {
		if absent(err) {
			return f5(ReasonMissing)
		}
		return f5(ReasonUnreadable)
	}
	if _, perr := provstore.ParseMeta(m); perr != nil {
		if errors.Is(perr, provstore.ErrTooNew) {
			return f5(ReasonConversionBroken)
		}
		return f5(ReasonBroken)
	}
	return Verdict{Code: F7}
}

func parseHead(v2 string, h []byte, liveID func() (string, error)) Verdict {
	lines := strings.Split(strings.TrimSuffix(string(h), "\n"), "\n")
	if len(lines) != 3 {
		return f5(ReasonBroken)
	}
	ver, ok := strings.CutPrefix(lines[0], "batman-r ")
	if !ok {
		return f5(ReasonBroken)
	}
	n, err := strconv.Atoi(ver)
	if err != nil || strconv.Itoa(n) != ver || n < 1 {
		return f5(ReasonBroken)
	}
	body := lines[0] + "\n" + lines[1] + "\n"
	if lines[2] != "sum "+sha256Hex([]byte(body))[:16] {
		return f5(ReasonBroken)
	}
	if n > FormatVersion {
		return f5(ReasonTooNew)
	}
	f := strings.Fields(lines[1])
	switch {
	case len(f) == 2 && f[0] == "factory":
		lg, err := strconv.ParseUint(f[1], 10, 64)
		if err != nil {
			return f5(ReasonBroken)
		}
		return Verdict{Code: FactoryPending, LastGen: lg, ResetPending: resetPending(v2)}
	case len(f) == 3 && f[0] == "gen":
		g, err := strconv.ParseUint(f[1], 10, 64)
		if err != nil {
			return f5(ReasonBroken)
		}
		if v := checkGen(v2, g, f[2]); v.Code == F5 {
			return v
		}
		if v := checkIdentity(v2, liveID); v.Code == F5 {
			return v
		}
		return Verdict{Code: Valid, Gen: g, Sha: f[2]}
	}
	return f5(ReasonBroken)
}

// checkGen verifies gen-<g>/MANIFEST against HEAD's sha and every listed file against the MANIFEST.
func checkGen(v2 string, g uint64, want string) Verdict {
	d := filepath.Join(v2, fmt.Sprintf("gen-%d", g))
	man, err := readFile(filepath.Join(d, "MANIFEST"))
	if err != nil {
		if absent(err) {
			return f5(ReasonBroken) // HEAD points at a generation that is not there
		}
		return f5(ReasonUnreadable)
	}
	if sha256Hex(man) != want {
		return f5(ReasonBroken)
	}
	lines := strings.Split(strings.TrimSuffix(string(man), "\n"), "\n")
	if len(lines) < 2 || !strings.HasPrefix(lines[0], "parent ") {
		return f5(ReasonBroken)
	}
	for _, l := range lines[1:] {
		f := strings.Fields(l)
		if len(f) != 2 || strings.ContainsAny(f[1], "/\x00") || f[1] == "." || f[1] == ".." {
			return f5(ReasonBroken)
		}
		b, err := readFile(filepath.Join(d, f[1]))
		if err != nil {
			if absent(err) {
				return f5(ReasonBroken)
			}
			return f5(ReasonUnreadable)
		}
		if sha256Hex(b) != f[0] {
			return f5(ReasonBroken)
		}
	}
	return Verdict{Code: Valid}
}

// checkIdentity compares R's identity with the live one. A live identity that cannot be read is its own reason.
func checkIdentity(v2 string, liveID func() (string, error)) Verdict {
	b, err := readFile(filepath.Join(v2, "identity", "node_id"))
	if err != nil {
		if absent(err) {
			return f5(ReasonIdentity)
		}
		return f5(ReasonUnreadable)
	}
	id, err := liveID()
	if err != nil {
		return f5(ReasonIdentityLost)
	}
	if !bytes.Equal(bytes.TrimSpace(b), []byte(id)) {
		return f5(ReasonIdentity)
	}
	return Verdict{Code: Valid}
}

// resetPending: reset-progress exists; a read error other than absence counts as present (stage 2 waits).
func resetPending(v2 string) bool {
	_, err := readFile(filepath.Join(v2, "reset-progress"))
	return err == nil || !absent(err)
}

func sha256Hex(b []byte) string { s := sha256.Sum256(b); return hex.EncodeToString(s[:]) }

package ckeys

// The non-uci carried keys (design §6.3): /etc/shadow root's field, /etc/dropbear/authorized_keys, openmanetd's
// access keys in /etc/openmanetd/config.yml, the dropbear host keys (valid only: R wins), and root 0600 on every
// secret file. Rule: compute the wanted content, equal → no write, different → tmp in the same directory → fsync →
// rename. Symlinks are refused (an error makes converge lock down).

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// Files is the root of the tree to write (/ on the node) and the owner every secret file gets (root on the node).
type Files struct {
	Root     string
	UID, GID int
	// Dry: report what would change, write nothing (the S11 read-back, SL-2 §6.1).
	Dry bool
}

// Node is the real tree.
var Node = Files{Root: "/", UID: 0, GID: 0}

// NodeDry is the real tree for the S11 read-back: reports, never writes (SL-2 §6.1).
var NodeDry = Files{Root: "/", UID: 0, GID: 0, Dry: true}

const (
	pShadow   = "etc/shadow"
	pAuthKeys = "etc/dropbear/authorized_keys"
	pOMConfig = "etc/openmanetd/config.yml"
	pWireless = "etc/config/wireless"
	// tailscale's node key (the tailnet identity): a secret file, 0600 (security re-review r3 B MINOR-4)
	pTailscale = "etc/tailscale/tailscaled.state"
	pDropbear  = "etc/dropbear"
)

// omManaged is the openmanetd access block (key names from the binary: auth.enable, setup.enabled, setup.complete,
// terminal.enable). Same for every verdict: login required, no web terminal, no wizard (A14: the wizard sets the
// admin password without a login while setup is open).
//
// #439 (docs/design/439-web-services.md §4.3): the web UI (8080), the TLS UI (8081) and the API (8087) listen on
// loopback only — key names from openmanetd 1.3.10 internal/config/config.go:554-582. This is the first layer only:
// openmanetd falls back to 0.0.0.0 when it cannot read the file, so the rom's batman-input.nft is what enforces it.
//
// #41 (docs/design/41-volatile-design-v7.md): dbFile puts openmanetd's SQLite in the dedicated 16 MB tmpfs that
// batman-omd-db mounts at S88 (db/ exists only inside that mount, so openmanetd cannot open a database anywhere else).
// Upstream default /etc/openmanetd/openmanetd.db (config.go:15) is the rootfs overlay: flash writes every 15 s (#104).
const omManaged = "auth:\n  enable: true\nsetup:\n  enabled: false\n  complete: true\nterminal:\n  enable: false\n" +
	"openmanetFrontendHostPort: \"127.0.0.1:8080\"\nopenmanetAPIAddress: \"127.0.0.1:8087\"\n" +
	"frontend:\n  tlsHostPort: \"127.0.0.1:8081\"\n" +
	"dbFile: /tmp/run/openmanetd/db/openmanetd.db\n"

// omKeys: the managed top-level keys, lower case (viper reads keys case-insensitively, so every spelling is ours).
var omKeys = []string{"auth", "setup", "terminal", "openmanetfrontendhostport", "openmanetapiaddress", "frontend", "dbfile"}

func (f Files) p(rel string) string { return filepath.Join(f.Root, rel) }

// read returns the file's content; missing → nil, false; a symlink or non-regular file → error.
func (f Files) read(rel string) ([]byte, bool, error) {
	p := f.p(rel)
	st, err := os.Lstat(p)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	if !st.Mode().IsRegular() {
		return nil, false, fmt.Errorf("ckeys: %s is not a regular file", p)
	}
	b, err := os.ReadFile(p)
	return b, err == nil, err
}

// put writes want to rel when it differs (or rel is missing); returns whether it wrote.
// chownFile is (*os.File).Chown; the tests make it fail (a failed write must leave no temp file, as root too).
var chownFile = func(t *os.File, uid, gid int) error { return t.Chown(uid, gid) }

func (f Files) put(rel string, want []byte) (bool, error) {
	cur, ok, err := f.read(rel)
	if err != nil {
		return false, err
	}
	if ok && bytes.Equal(cur, want) {
		return false, nil
	}
	if f.Dry {
		return true, nil
	}
	p := f.p(rel)
	t, err := os.CreateTemp(filepath.Dir(p), ".ck-"+filepath.Base(p)+".")
	if err != nil {
		return false, err
	}
	tmp := t.Name()
	_, err = t.Write(want) // CreateTemp makes it 0600
	if err == nil {
		err = chownFile(t, f.UID, f.GID)
	}
	if err == nil {
		err = t.Sync()
	}
	if cerr := t.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp, p)
	}
	if err != nil {
		os.Remove(tmp)
		return false, err
	}
	return true, nil
}

// tempDirs are the directories put writes into (shadow, authorized_keys and the host keys, config.yml).
var tempDirs = []string{"etc", pDropbear, "etc/openmanetd"}

// SweepTemps removes put's temp files that a cut between CreateTemp and rename left behind (#255 ②, 2026-12-17):
// every `.ck-*` in tempDirs that is a regular file or a symlink (the link itself, never its target); a directory or
// any other name is left alone. Returns the removed paths relative to Root (names only: they are logged). Dry
// removes nothing. Only the S11 boot run may call it: no other writer is inside put then (the helper starts at S89).
func (f Files) SweepTemps() ([]string, error) {
	if f.Dry {
		return nil, nil
	}
	var gone []string
	var errs []error
	for _, d := range tempDirs {
		m, err := filepath.Glob(filepath.Join(f.p(d), ".ck-*"))
		if err != nil {
			errs = append(errs, err)
			continue
		}
		for _, p := range m {
			st, err := os.Lstat(p)
			if err != nil {
				if !errors.Is(err, fs.ErrNotExist) {
					errs = append(errs, err)
				}
				continue
			}
			if !st.Mode().IsRegular() && st.Mode()&fs.ModeSymlink == 0 {
				continue
			}
			if err := os.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
				errs = append(errs, err)
				continue
			}
			rel, _ := filepath.Rel(f.Root, p)
			gone = append(gone, rel)
		}
	}
	return gone, errors.Join(errs...)
}

// secure makes an existing rel owner UID:GID mode 0600 (no change → no write); a missing file is left missing.
func (f Files) secure(rel string) (bool, error) {
	p := f.p(rel)
	st, err := os.Lstat(p)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !st.Mode().IsRegular() {
		return false, fmt.Errorf("ckeys: %s is not a regular file", p)
	}
	s, ok := st.Sys().(*syscall.Stat_t)
	changed := false
	if f.Dry {
		return !ok || int(s.Uid) != f.UID || int(s.Gid) != f.GID || st.Mode().Perm() != 0o600, nil
	}
	if !ok || int(s.Uid) != f.UID || int(s.Gid) != f.GID {
		if err := os.Lchown(p, f.UID, f.GID); err != nil {
			return false, err
		}
		changed = true
	}
	if st.Mode().Perm() != 0o600 {
		if err := os.Chmod(p, 0o600); err != nil {
			return false, err
		}
		changed = true
	}
	return changed, nil
}

// shadowWith returns shadow with root's password field set to field; exactly one root line is required.
func shadowWith(cur []byte, field string) ([]byte, error) {
	lines := strings.SplitAfter(string(cur), "\n")
	n := 0
	for i, l := range lines {
		if !strings.HasPrefix(l, "root:") {
			continue
		}
		n++
		parts := strings.SplitN(l, ":", 3)
		if len(parts) != 3 {
			return nil, errors.New("ckeys: malformed root line in shadow")
		}
		lines[i] = "root:" + field + ":" + parts[2]
	}
	if n != 1 {
		return nil, fmt.Errorf("ckeys: shadow has %d root lines, want 1", n)
	}
	return []byte(strings.Join(lines, "")), nil
}

// omWith returns config.yml with the managed top-level entries (omKeys; block or flow style, with their indented and
// comment lines) replaced by omManaged at the end.
func omWith(cur []byte) []byte {
	var out []string
	skip := false
	for _, l := range strings.SplitAfter(string(cur), "\n") {
		if l == "" {
			continue
		}
		top := l[0] != ' ' && l[0] != '\t' && l[0] != '#' && l != "\n"
		if top {
			skip = false
			for _, k := range omKeys {
				if strings.HasPrefix(strings.ToLower(l), k+":") {
					skip = true
				}
			}
		}
		if !skip {
			if !strings.HasSuffix(l, "\n") {
				l += "\n"
			}
			out = append(out, l)
		}
	}
	return []byte(strings.Join(out, "") + omManaged)
}

// fileStep is one carried-keys file write: name (relative path, logged as drift) and the write itself.
type fileStep struct {
	name string
	do   func() (changed bool, err error)
}

// ApplyAccess is SL-3 §7: the helper's runtime write of root's authorized_keys and root's shadow field — exactly
// these two, from R's effective state, by put's rule (equal → no write, tmp → fsync → rename, no symlink). Keys
// first: a close takes a key away before anything else; the field last (prov_apply_lock's order).
func (f Files) ApplyAccess(root string, keys []string) error {
	k := ""
	if len(keys) > 0 {
		k = strings.Join(keys, "\n") + "\n"
	}
	if _, err := f.put(pAuthKeys, []byte(k)); err != nil {
		return err
	}
	sh, ok, err := f.read(pShadow)
	if err != nil {
		return err
	}
	if !ok {
		return errors.New("ckeys: no /etc/shadow")
	}
	want, err := shadowWith(sh, root)
	if err != nil {
		return err
	}
	_, err = f.put(pShadow, want)
	return err
}

// Apply writes the non-uci carried keys of d. Returns the files it changed (relative paths: logged as drift).
//
// Valid (opening): doors before the password — authorized_keys, openmanetd, host keys, permissions, then root's field
// last (prov_apply_lock's rule); the first error stops (the caller locks down). Locking (any other verdict): root's
// field first, then every other step, each tried whatever the others did (best effort, security re-review #455
// A M3 / B MINOR-3); the errors are returned together.
func (f Files) Apply(d Desired) ([]string, error) {
	keys := ""
	if len(d.SSHKeys) > 0 {
		keys = strings.Join(d.SSHKeys, "\n") + "\n"
	}
	shadow := []fileStep{
		{pShadow, func() (bool, error) {
			sh, ok, err := f.read(pShadow)
			if err != nil {
				return false, err
			}
			if !ok {
				return false, errors.New("ckeys: no /etc/shadow")
			}
			want, err := shadowWith(sh, d.Root)
			if err != nil {
				return false, err
			}
			return f.put(pShadow, want)
		}},
		{pShadow + " (mode)", func() (bool, error) { return f.secure(pShadow) }},
	}
	steps := []fileStep{
		{pAuthKeys, func() (bool, error) { return f.put(pAuthKeys, []byte(keys)) }},
		{pOMConfig, func() (bool, error) {
			om, _, err := f.read(pOMConfig)
			if err != nil {
				return false, err
			}
			return f.put(pOMConfig, omWith(om))
		}},
	}
	for _, h := range d.HostKeys { // valid only (Compute leaves them nil otherwise): R wins
		p, data := filepath.Join(pDropbear, h.Name), h.Data
		steps = append(steps, fileStep{p, func() (bool, error) { return f.put(p, data) }})
	}
	secret := []string{pWireless, pAuthKeys, pOMConfig, pTailscale}
	for _, rel := range secret {
		steps = append(steps, fileStep{rel + " (mode)", func() (bool, error) { return f.secure(rel) }})
	}
	// host keys are listed when their step runs (a valid apply may just have written one)
	steps = append(steps, fileStep{"host keys (mode)", nil})

	var n []string
	run := func(s fileStep) error {
		if s.do == nil {
			hk, _ := filepath.Glob(filepath.Join(f.p(pDropbear), "dropbear_*_host_key"))
			var errs []error
			for _, p := range hk {
				rel, _ := filepath.Rel(f.Root, p)
				ch, err := f.secure(rel)
				if ch {
					n = append(n, rel+" (mode)")
				}
				errs = append(errs, err)
			}
			return errors.Join(errs...)
		}
		ch, err := s.do()
		if ch {
			n = append(n, s.name)
		}
		return err
	}
	if d.Wireless == FromR {
		for _, s := range append(steps, shadow...) {
			if err := run(s); err != nil {
				return n, err
			}
		}
		return n, nil
	}
	var errs []error
	for _, s := range append(shadow, steps...) {
		if err := run(s); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", s.name, err))
		}
	}
	return n, errors.Join(errs...)
}

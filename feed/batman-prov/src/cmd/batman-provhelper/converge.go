package main

// `batman-provhelper --converge` (init batconverge, S11) and its child `--stage1 <root> <work>` (design §6.1).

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
	"regexp"
	"strings"
	"syscall"

	"batman-prov/ckeys"
	"batman-prov/converge"
	"batman-prov/rstore"
)

const helperBin = "/usr/bin/batman-provhelper"

// keyAppliers composes the carried keys for one verdict; the parts are injected for the tests.
type keyAppliers struct {
	load  func() (*rstore.Auth, *rstore.Cfg, error) // the RUNDIR working copy
	rom   ckeys.Rom
	uci   func(ckeys.Desired) (ckeys.UCIResult, error)
	files func(ckeys.Desired) ([]string, error)
	log   func(string, ...any)
	// the S11 read-back (SL-2 §6.1): the same plan, dry
	verifyUCI   func(ckeys.Desired) (ckeys.UCIResult, error)
	verifyFiles func(ckeys.Desired) ([]string, error)
	// S8: the kernel hostname, when S11 wrote a carried one into uci (nil: not set — tests)
	hostname func(string) error
	// #255 runtime apply: told the uci keys a successful apply changed (names only; nil: nobody asks)
	onChanged func([]string)
	// #255 ② boot only (S11, before the helper at S89): remove put's temp files a cut left (nil: never — the runtime
	// appliers, where a live helper may be inside put)
	sweep func() ([]string, error)
}

// verify re-plans the carried keys of v without writing: nil only when nothing is left to write. Key names only in
// the error, never a value.
func (k keyAppliers) verify(v rstore.Verdict) error {
	if k.verifyUCI == nil || k.verifyFiles == nil {
		return errors.New("read-back not wired")
	}
	var a *rstore.Auth
	var c *rstore.Cfg
	if v.Code == rstore.Valid {
		var err error
		if a, c, err = k.load(); err != nil {
			return err
		}
	}
	d, err := ckeys.Compute(v.Code, a, c, k.rom)
	if err != nil {
		return err
	}
	ur, err := k.verifyUCI(d)
	if errors.Is(err, ckeys.ErrPlanNotEmpty) {
		return fmt.Errorf("read-back: uci still differs [%s]", strings.Join(ur.Changed, " ")) // names only
	}
	if err != nil {
		return fmt.Errorf("read-back uci: %w", err)
	}
	if len(ur.Changed) > 0 {
		return fmt.Errorf("read-back: uci still differs [%s]", strings.Join(ur.Changed, " "))
	}
	fc, err := k.verifyFiles(d)
	if err != nil {
		return fmt.Errorf("read-back files: %w", err)
	}
	if len(fc) > 0 {
		return fmt.Errorf("read-back: files still differ [%s]", strings.Join(fc, " "))
	}
	return nil
}

// apply: uci first (the doors: dropbear password auth off, wireless secrets), then the files (root's field last).
// The log carries key names and counts only, never a value.
func (k keyAppliers) apply(v rstore.Verdict) error {
	if k.sweep != nil {
		gone, err := k.sweep()
		if len(gone) > 0 {
			k.log("carried keys: removed temp files a cut left [%s]", strings.Join(gone, " ")) // names only
		}
		if err != nil {
			k.log("carried keys: temp-file sweep: %v (the keys go on)", err)
		}
	}
	var a *rstore.Auth
	var c *rstore.Cfg
	if v.Code == rstore.Valid {
		var err error
		if a, c, err = k.load(); err != nil {
			return err
		}
	}
	d, err := ckeys.Compute(v.Code, a, c, k.rom)
	if err != nil {
		return err
	}
	ur, uerr := k.uci(d)
	if uerr != nil && v.Code == rstore.Valid {
		return uerr // valid stops here; converge then locks down
	}
	if uerr == nil && k.onChanged != nil {
		k.onChanged(ur.Changed) // #255 runtime apply: the radio step needs the names of the keys that changed
	}
	if uerr == nil && ur.Hostname != "" && k.hostname != nil {
		// S8 §5: S10 set the kernel's hostname from the overlay's old value; the one R carried takes effect now
		if err := k.hostname(ur.Hostname); err != nil {
			k.log("carried hostname: kernel hostname not set (%v): it follows at the next boot", err)
		}
	}
	// on a locked verdict the files (root's field, authorized_keys) are written even when uci failed (security
	// review #455 S3): a failed lock-down must not leave the old doors open
	fc, err := k.files(d)
	if err != nil {
		return errors.Join(uerr, err) // both, in the log (security re-review r3 B MINOR-5)
	}
	if uerr != nil {
		k.log("carried keys for %s: uci failed (%v); files applied", v.Code, uerr)
		return uerr
	}
	if len(ur.Changed) > 0 || len(fc) > 0 {
		// design §6.3 漂移紀錄 / N5: names only — never a value
		k.log("drift: carried keys for %s rewritten: uci [%s] files [%s]", v.Code, strings.Join(ur.Changed, " "), strings.Join(fc, " "))
	}
	k.log("carried keys for %s applied: wireless %s; continuity kept for commit [%s]", v.Code, d.Wireless, strings.Join(ur.ContDrift, " "))
	return nil
}

func verifyWithLog(rundir string, log func(string, ...any)) func(rstore.Verdict) error {
	k := nodeKeys(rundir)
	k.log = log
	return func(v rstore.Verdict) error {
		if st := uciStagedIn("/tmp/.uci"); len(st) > 0 {
			return fmt.Errorf("read-back: staged uci changes [%s]", strings.Join(st, " "))
		}
		if err := checkHooks(); err != nil {
			return fmt.Errorf("read-back: %w", err)
		}
		return k.verify(v)
	}
}

// hookFiles: the files that carry the wireless gate, with their /rom copy (SL-2 implementation security review F4).
// An overlay copy that differs from /rom (an opkg upgrade, a stray write) would remove the gate unnoticed.
var hookFiles = [][2]string{
	{"/lib/netifd/netifd-wireless.sh", "/rom/lib/netifd/netifd-wireless.sh"},
	{"/usr/lib/batman/gate.sh", "/rom/usr/lib/batman/gate.sh"},
}

// checkHooks: each live hook must equal its /rom copy; no /rom copy = nothing to compare (not a #255 rom).
func checkHooks() error {
	for _, h := range hookFiles {
		want, err := os.ReadFile(h[1])
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return fmt.Errorf("%s: %v", h[1], err)
		}
		got, err := os.ReadFile(h[0])
		if err != nil || !bytes.Equal(got, want) {
			return fmt.Errorf("%s differs from %s (the wireless gate may be gone)", h[0], h[1])
		}
	}
	return nil
}

// fileSHA256: hex sha256 of a regular file (never through a symlink).
func fileSHA256(p string) (string, error) {
	f, err := os.OpenFile(p, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return "", err
	}
	defer f.Close()
	st, err := f.Stat() // of the file that is open: nothing can be swapped in between
	if err != nil {
		return "", err
	}
	if !st.Mode().IsRegular() {
		return "", fmt.Errorf("%s is not a regular file", p)
	}
	b, err := io.ReadAll(f)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:]), nil
}

// bootKeys is the S11 run's applier: nodeKeys plus the sweep of put's leftover temp files (#255 ②). Only S11 sweeps:
// it runs before the helper starts (S89), so no other writer can be inside put. A manual second --converge does not
// sweep either: converge.Boot refuses before Keys while this boot's verdict exists (converge.go Boot).
func bootKeys(rundir string, log func(string, ...any)) keyAppliers {
	k := nodeKeys(rundir)
	k.log = log
	k.sweep = ckeys.Node.SweepTemps
	return k
}

func nodeKeys(rundir string) keyAppliers {
	rom, err := ckeys.LoadRom("/rom")
	if err != nil {
		logf("rom: %v", err)
	}
	return keyAppliers{
		load: func() (*rstore.Auth, *rstore.Cfg, error) {
			return rstore.LoadWork(filepath.Join(rundir, converge.WorkDir))
		},
		rom:   rom,
		uci:   func(d ckeys.Desired) (ckeys.UCIResult, error) { return ckeys.ApplyUCI(ckeys.NodeUCI, d) },
		files: ckeys.Node.Apply,
		log:   logf,
		verifyUCI: func(d ckeys.Desired) (ckeys.UCIResult, error) {
			return ckeys.ApplyUCI(ckeys.DryUCI{Inner: ckeys.NodeUCI}, d)
		},
		verifyFiles: ckeys.NodeDry.Apply,
		hostname: func(h string) error {
			return os.WriteFile("/proc/sys/kernel/hostname", []byte(h+"\n"), 0)
		},
	}
}

// fileLogger appends each line to path (0600, never through a symlink) and, when kmsg is not nil, to the kernel
// log: converge runs at S11, before logd, so syslog is not there yet (design §6.3: the S11 record is in RUNDIR).
func fileLogger(path string, kmsg func(string)) func(string, ...any) {
	return func(format string, a ...any) {
		line := fmt.Sprintf(format, a...)
		if f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND|os.O_CREATE|syscall.O_NOFOLLOW, 0o600); err == nil {
			f.WriteString(line + "\n")
			f.Close()
		}
		if kmsg != nil {
			kmsg(line)
		}
	}
}

func kmsgWrite(line string) {
	if f, err := os.OpenFile("/dev/kmsg", os.O_WRONLY, 0); err == nil {
		f.WriteString("batconverge: " + line + "\n")
		f.Close()
	}
}

// runConverge never fails the boot: every outcome is a verdict (or, with an unusable RUNDIR, no `converged`, which
// keeps the gate closed).
func runConverge(rundir string) int {
	log := fileLogger(filepath.Join(rundir, "converge.log"), kmsgWrite)
	e := converge.Env{
		RunDir:  rundir,
		BootID:  bootID,
		Mount:   converge.MountP5(converge.P5Dev),
		Unmount: converge.UnmountP5,
		Stage1:  converge.ChildStage1(helperBin, log), // the child's stderr: no syslog at S11 (#255 H1 T12)
		Keys:    bootKeys(rundir, log).apply,
		Bypass:  bootBypass,
		Log:     log,
		Timeout: converge.DefaultTimeout,
		Verify:  verifyWithLog(rundir, log),
		// the file netifd reads (its uci view adds /tmp/.uci, which the read-back requires empty: uciStagedIn)
		WirelessHash: func() (string, error) { return fileSHA256("/etc/config/wireless") },
	}
	v, err := converge.Boot(e)
	if errors.Is(err, converge.ErrVerdictExists) {
		// S11 ran: a second run would be a second writer of the verdict (#255 runtime apply, design v3 §5.3)
		log("converge: refused, this boot already has a verdict (%s); nothing written", v.Code)
		return 0
	}
	if err != nil {
		log("converge: %v (gate stays closed)", err)
		return 0
	}
	log("converge: verdict %s%s", v.Code, map[bool]string{true: " " + v.Reason, false: ""}[v.Reason != ""])
	return 0
}

// fileNodeID is the live identity of a file-identity node: R's own node_id (there is nothing else to compare with;
// a chip node compares with the chip once the chip backend ships, #255 chip PR).
func fileNodeID(root string) func() (string, error) {
	return func() (string, error) {
		b, err := rstore.ReadFile(filepath.Join(root, "v2", "identity", "node_id")) // safe read (r3 B MINOR-6)
		return strings.TrimSpace(string(b)), err
	}
}

// bypassMarker is the bypass marker on p1 (#405 design v3 §2.8). Product code reads it and never creates or deletes it.
const bypassMarker = "BATMAN-BYPASS"

// bootBypass is bootBypassAt on the node's own paths.
func bootBypass() (bool, error) {
	on, note, err := bootBypassAt("/proc/cmdline", "/proc/self/mountinfo", "/boot")
	if on && note != "" {
		kmsgWrite(fmt.Sprintf("batman-provhelper: bypass marker: %+q", note)) // %+q: printable ASCII only (§2.8, B5)
	}
	return on, err
}

// bootBypassAt: a bypass boot is batman_bypass=1 on the kernel command line (checked first: the person asked for it)
// or the marker on p1. p1 must be a vfat mount point at boot (the last mountinfo entry for it is the visible one):
// an empty /boot directory on the rootfs is "cannot read", not "no marker" (§2.8, second review B-m2). Not a mount
// point, another fstype, mountinfo unreadable or a stat error other than ENOENT -> err (the caller locks: f5 internal).
// note is at most the first 120 bytes of the marker, raw: it is not parsed.
func bootBypassAt(cmdline, mountinfo, boot string) (bool, string, error) {
	b, _ := os.ReadFile(cmdline)
	for _, w := range strings.Fields(string(b)) {
		if w == "batman_bypass=1" {
			return true, "", nil
		}
	}
	mi, err := os.ReadFile(mountinfo)
	if err != nil {
		return false, "", fmt.Errorf("mountinfo: %w", err)
	}
	fstype := ""
	for l := range strings.Lines(string(mi)) {
		f := strings.Fields(l)
		if len(f) < 10 || mountinfoUnescape.Replace(f[4]) != boot {
			continue
		}
		fstype = ""
		for i, x := range f[6:] {
			if x == "-" && 6+i+1 < len(f) {
				fstype = f[6+i+1]
				break
			}
		}
	}
	if fstype != "vfat" {
		return false, "", fmt.Errorf("%s is not a vfat mount point (fstype %q)", boot, fstype)
	}
	p := filepath.Join(boot, bypassMarker)
	if _, err := os.Stat(p); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return false, "", nil
		}
		return false, "", fmt.Errorf("stat %s: %w", p, err)
	}
	note := ""
	if f, err := os.Open(p); err == nil {
		buf := make([]byte, 120)
		n, _ := io.ReadFull(f, buf)
		note = string(buf[:n])
		f.Close()
	}
	return true, note, nil
}

// mountinfoUnescape undoes the octal escapes of /proc/self/mountinfo's path fields.
var mountinfoUnescape = strings.NewReplacer(`\040`, " ", `\011`, "\t", `\012`, "\n", `\134`, `\`)

func runStage1(args []string) int {
	root, work, live, ok := stage1Args(args)
	if !ok {
		return 2
	}
	return converge.Stage1Child(root, work, live, os.Stdout)
}

// stage1Args: `<root> <work>` (S11: the child finds the live identity itself) or `<root> <work> --live-id <id>`
// (#255 runtime apply: the running helper read it from the chip it holds). The id is 18 lowercase hex characters.
func stage1Args(args []string) (root, work string, live func() (string, error), ok bool) {
	switch {
	case len(args) == 2:
		return args[0], args[1], liveID(args[0]), true
	case len(args) == 4 && args[2] == "--live-id" && reLiveID.MatchString(args[3]):
		id := args[3]
		return args[0], args[1], func() (string, error) { return id, nil }, true
	}
	return "", "", nil, false
}

var reLiveID = regexp.MustCompile(`^[0-9a-f]{18}$`)

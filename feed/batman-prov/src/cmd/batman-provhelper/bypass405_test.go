//go:build test405

package main

// #405 design v3 §2.8 (bypass marker on p1), trace docs/design/405-trace.md §9 rows B1, B2, B3, B5, B6. Written
// before the code: on a tree without bootBypassAt this file does not compile, which is the negative control of the
// whole file; the per-row negative controls are the mutants run by tests/405/bypass-405.sh.
//
// Contract fixed here (sent to the #255 session 2026-12-13 before writing):
//
//	bootBypassAt(cmdline, mountinfo, boot string) (on bool, note string, err error)
//
//   - the word batman_bypass=1 in cmdline → on, whatever /boot is (checked first: the person asked for bypass);
//   - else boot must be a mount point of fstype vfat, read from mountinfo (the last entry for that mount point is
//     the visible one); not a mount point, another fstype, or mountinfo unreadable → err;
//   - else stat boot/BATMAN-BYPASS: exists (any type) → on; ENOENT → off; any other error → err;
//   - note = at most the first 120 bytes of the marker, raw (not parsed; printing is halow-status's job).
//
// Run only through tests/405/bypass-405.sh (-tags test405). TestBootBypass405Real needs root and the mounts that
// script makes; without them it FAILS rather than skips.

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

const bypassName = "BATMAN-BYPASS"

type bpFix struct {
	cmdline, mountinfo, boot string
}

// newBP makes a sandbox: boot is an empty directory, mountinfo says what mi says with %B replaced by boot.
func newBP(t *testing.T, cmdline, mi string) bpFix {
	t.Helper()
	d := t.TempDir()
	f := bpFix{cmdline: filepath.Join(d, "cmdline"), mountinfo: filepath.Join(d, "mountinfo"), boot: filepath.Join(d, "boot")}
	if err := os.Mkdir(f.boot, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f.cmdline, []byte(cmdline+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if mi != "-" { // "-": no mountinfo file at all
		if err := os.WriteFile(f.mountinfo, []byte(strings.ReplaceAll(mi, "%B", f.boot)), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return f
}

const (
	cmdPlain = "coherent_pool=1M 8250.nr_uarts=1 console=ttyS0,115200 root=PARTUUID=0b2c3d4e-02 rootwait batman_slot=B"
	miRoot   = "22 1 179:2 / / ro,noatime shared:1 - squashfs /dev/root ro\n"
	miVfat   = miRoot + "36 22 179:1 / %B rw,noatime shared:9 - vfat /dev/mmcblk0p1 rw,fmask=0022,dmask=0022,codepage=437,iocharset=iso8859-1,shortname=mixed,errors=remount-ro\n"
)

func TestBootBypass405(t *testing.T) {
	cases := []struct {
		name    string
		cmdline string
		mi      string
		setup   func(t *testing.T, boot string)
		on      bool
		wantErr bool
	}{
		// B1: the marker on a mounted vfat /boot
		{"B1 marker present", cmdPlain, miVfat, bpFile("operator: lab repair 2026-12-13"), true, false},
		{"B1 no marker", cmdPlain, miVfat, nil, false, false},
		{"B1 marker is a directory (exists)", cmdPlain, miVfat, bpDir(), true, false},
		{"B1 marker empty", cmdPlain, miVfat, bpFile(""), true, false},
		{"B5 content not parsed (0)", cmdPlain, miVfat, bpFile("0"), true, false},
		{"B5 content not parsed (off)", cmdPlain, miVfat, bpFile("batman_bypass=0\n"), true, false},
		{"B1 other name only", cmdPlain, miVfat, bpOther("BATMAN-BYPAS"), false, false},
		// B2: /boot not readable is not "no bypass"
		{"B2 not a mount point (empty dir)", cmdPlain, miRoot, nil, false, true},
		{"B2 not a mount point, marker in the rootfs dir", cmdPlain, miRoot, bpFile("x"), false, true},
		{"B2 mounted, not vfat", cmdPlain, miRoot + "36 22 179:1 / %B rw - ext4 /dev/mmcblk0p1 rw\n", nil, false, true},
		{"B2 vfat over-mounted by tmpfs (last entry wins)", cmdPlain, miVfat + "40 36 0:30 / %B rw - tmpfs tmpfs rw\n", nil, false, true},
		{"B2 only a sub-path mounted", cmdPlain, miRoot + "36 22 179:1 / %B/sub rw - vfat /dev/mmcblk0p1 rw\n", nil, false, true},
		{"B2 only a sibling with the same prefix mounted", cmdPlain, miRoot + "36 22 179:1 / %B2 rw - vfat /dev/mmcblk0p1 rw\n", nil, false, true},
		{"B2 mountinfo unreadable", cmdPlain, "-", nil, false, true},
		// B3: a stat error other than ENOENT
		{"B3 stat ELOOP", cmdPlain, miVfat, bpLoop(), false, true},
		// B6: the cmdline flag is kept, and wins over an unreadable /boot
		{"B6 cmdline flag, no marker", cmdPlain + " batman_bypass=1", miVfat, nil, true, false},
		{"B6 cmdline flag, /boot not mounted", "batman_bypass=1 " + cmdPlain, miRoot, nil, true, false},
		{"B6 batman_bypass=0", cmdPlain + " batman_bypass=0", miVfat, nil, false, false},
		{"B6 xbatman_bypass=1", cmdPlain + " xbatman_bypass=1", miVfat, nil, false, false},
		{"B6 batman_bypass=1x", cmdPlain + " batman_bypass=1x", miVfat, nil, false, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newBP(t, tc.cmdline, tc.mi)
			if tc.setup != nil {
				tc.setup(t, f.boot)
			}
			on, _, err := bootBypassAt(f.cmdline, f.mountinfo, f.boot)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("on=%v err=nil, want an error (f5 internal)", on)
				}
				if on {
					t.Fatalf("on=true together with an error")
				}
				return
			}
			if err != nil || on != tc.on {
				t.Fatalf("on=%v err=%v, want on=%v err=nil", on, err, tc.on)
			}
		})
	}
}

// B3, a second errno: the marker's parent made unsearchable. Root ignores the mode, so this case is only real for a
// non-root run; under root it FAILS with a message (the script runs it as nobody).
func TestBootBypass405EACCES(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Fatal("run as a non-root user (tests/405/bypass-405.sh does): root ignores the mode bits")
	}
	f := newBP(t, cmdPlain, miVfat)
	bpFile("x")(t, f.boot)
	if err := os.Chmod(f.boot, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(f.boot, 0o755) })
	if _, err := os.Stat(filepath.Join(f.boot, bypassName)); !errors.Is(err, syscall.EACCES) {
		t.Fatalf("setup: stat gave %v, want EACCES", err)
	}
	on, _, err := bootBypassAt(f.cmdline, f.mountinfo, f.boot)
	if err == nil || on {
		t.Fatalf("on=%v err=%v, want an error", on, err)
	}
}

// B5: at most 120 bytes of the marker are kept, unparsed.
func TestBootBypass405Note(t *testing.T) {
	f := newBP(t, cmdPlain, miVfat)
	big := bytes.Repeat([]byte{0x00, 0xff, '\n', 'A', 0x1b}, 2048) // 10 KiB, binary
	if err := os.WriteFile(filepath.Join(f.boot, bypassName), big, 0o644); err != nil {
		t.Fatal(err)
	}
	on, note, err := bootBypassAt(f.cmdline, f.mountinfo, f.boot)
	if err != nil || !on {
		t.Fatalf("on=%v err=%v", on, err)
	}
	if len(note) == 0 || len(note) > 120 {
		t.Fatalf("note is %d bytes, want 1..120", len(note))
	}
	if !bytes.HasPrefix(big, []byte(note)) {
		t.Fatalf("note is not the start of the marker")
	}
}

// B2 on real mounts: tests/405/bypass-405.sh mounts, inside its own mount namespace, a vfat at $BY_DIR/vfat, an ext4
// at $BY_DIR/ext4, leaves $BY_DIR/empty unmounted, and puts a marker in each. The real /proc/self/mountinfo decides.
func TestBootBypass405Real(t *testing.T) {
	d := os.Getenv("BY_DIR")
	if d == "" {
		t.Fatal("BY_DIR not set: run tests/405/bypass-405.sh")
	}
	cmd := filepath.Join(d, "cmdline")
	for _, c := range []struct {
		sub     string
		on      bool
		wantErr bool
	}{{"vfat", true, false}, {"ext4", false, true}, {"empty", false, true}} {
		boot := filepath.Join(d, c.sub)
		if _, err := os.Stat(filepath.Join(boot, bypassName)); err != nil {
			t.Fatalf("%s: setup has no marker: %v", c.sub, err)
		}
		on, _, err := bootBypassAt(cmd, "/proc/self/mountinfo", boot)
		if (err != nil) != c.wantErr || on != c.on {
			t.Errorf("%s: on=%v err=%v, want on=%v err?=%v", c.sub, on, err, c.on, c.wantErr)
		}
	}
	// the marker removed from the vfat: a real "no bypass" (the positive side of B2)
	if err := os.Remove(filepath.Join(d, "vfat", bypassName)); err != nil {
		t.Fatal(err)
	}
	if on, _, err := bootBypassAt(cmd, "/proc/self/mountinfo", filepath.Join(d, "vfat")); on || err != nil {
		t.Errorf("vfat without marker: on=%v err=%v, want off", on, err)
	}
}

func bpFile(s string) func(*testing.T, string) {
	return func(t *testing.T, boot string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(boot, bypassName), []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func bpOther(name string) func(*testing.T, string) {
	return func(t *testing.T, boot string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(boot, name), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func bpDir() func(*testing.T, string) {
	return func(t *testing.T, boot string) {
		t.Helper()
		if err := os.Mkdir(filepath.Join(boot, bypassName), 0o755); err != nil {
			t.Fatal(err)
		}
	}
}

// loop makes BATMAN-BYPASS a symlink to itself: stat follows it and gets ELOOP.
func bpLoop() func(*testing.T, string) {
	return func(t *testing.T, boot string) {
		t.Helper()
		p := filepath.Join(boot, bypassName)
		if err := os.Symlink(bypassName, p); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(p); !errors.Is(err, syscall.ELOOP) {
			t.Fatalf("setup: stat gave %v, want ELOOP", err)
		}
	}
}

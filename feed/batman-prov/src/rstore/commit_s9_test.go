package rstore

// SL-3 S9 — interrupted commits, beyond one cut per commit (docs/design/255-state-layout-trace.md §11).
//
// TestCommitCutTwice: a second power cut while the next commit is recovering from the first one (the practice of
// littlefs' exhaustive power-loss runs and SQLite's compound-failure tests). R is at exactly the last generation
// whose commit point was passed, at every pair of steps, and the commit after that succeeds and leaves nothing
// behind.
//
// TestCommitLostWrites (root, Linux, dm-flakey; run by tests/sl3/commit-lost-writes-255.sh): the commit runs on a
// real ext4 on a device that silently drops every write from one step on — what a power cut does to data that was
// written but not yet synced. After a remount (journal replay) R is at the old generation for a cut before the
// commit point and at the new one after it. A missing fsync fails this test; TestCommitCutAtEveryStep cannot see it.

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// cutAt stops the next commit at step s with the returned error.
func cutAt(s string) error {
	cut := errors.New("power cut")
	faultAt = func(x string) error {
		if x == s {
			return cut
		}
		return nil
	}
	return cut
}

func TestCommitCutTwice(t *testing.T) {
	defer func() { faultAt = nil }()
	for _, s1 := range CommitSteps {
		for _, s2 := range CommitSteps {
			t.Run(s1+"/"+s2, func(t *testing.T) {
				r, v2 := factoryRoot(t, 0)
				faultAt = nil
				want, err := cm(r, goodAuth(), goodCfg())
				if err != nil {
					t.Fatal(err)
				}
				for _, s := range []string{s1, s2} {
					cut := cutAt(s)
					g, err := cm(r, goodAuth(), goodCfg())
					faultAt = nil
					if !errors.Is(err, cut) {
						t.Fatalf("the fault at %s did not stop the commit: %v", s, err)
					}
					if errors.Is(err, ErrAfterCommitPoint) {
						want = g
					}
					if v := Stage1(r, live(testID, nil)); v.Code != Valid || v.Gen != want {
						t.Fatalf("after a cut at %s: %+v, want generation %d", s, v, want)
					}
				}
				g, err := cm(r, goodAuth(), goodCfg())
				if err != nil {
					t.Fatalf("the commit after two cuts: %v", err)
				}
				if v := Stage1(r, live(testID, nil)); v.Code != Valid || v.Gen != g {
					t.Fatalf("after recovery: %+v", v)
				}
				if got := strings.Join(gens(t, v2), ","); got != fmt.Sprintf("gen-%d", g) {
					t.Fatalf("leftovers after recovery: %s", got)
				}
				for _, p := range []string{"HEAD.tmp", ".stage"} {
					if m, err := os.ReadDir(filepath.Join(v2, p)); (err == nil && len(m) != 0) || (p == "HEAD.tmp" && fileExists(filepath.Join(v2, p))) {
						t.Fatalf("%s left after recovery", p)
					}
				}
			})
		}
	}
}

func fileExists(p string) bool { _, err := os.Lstat(p); return err == nil }

func sh(t *testing.T, name string, arg ...string) string {
	t.Helper()
	out, err := exec.Command(name, arg...).CombinedOutput()
	if err != nil {
		t.Fatalf("%s %s: %v: %s", name, strings.Join(arg, " "), err, out)
	}
	return strings.TrimSpace(string(out))
}

// flakey is an ext4 on a dm-flakey device over a loop file; drop() makes the device swallow every later write.
type flakey struct {
	t                    *testing.T
	name, loop, dev, mnt string
	sectors              string
}

func (f *flakey) table(mode string) {
	// up/down intervals: "up" passes writes for 3 hours; "drop" drops them for 3 hours, from now
	tbl := fmt.Sprintf("0 %s flakey %s 0 10800 0", f.sectors, f.loop)
	if mode == "drop" {
		tbl = fmt.Sprintf("0 %s flakey %s 0 0 10800 1 drop_writes", f.sectors, f.loop)
	}
	sh(f.t, "dmsetup", "suspend", "--nolockfs", "--noflush", f.name)
	sh(f.t, "dmsetup", "load", f.name, "--table", tbl)
	sh(f.t, "dmsetup", "resume", f.name)
}

func (f *flakey) mount() {
	// the helper's mount of p5 (cmd/batman-provhelper/sl3.go): ext4, errors=remount-ro
	if err := syscall.Mount(f.dev, f.mnt, "ext4", syscall.MS_NOSUID|syscall.MS_NODEV|syscall.MS_NOEXEC, "errors=remount-ro"); err != nil {
		f.t.Fatalf("mount: %v", err)
	}
}

func (f *flakey) umount() {
	if err := syscall.Unmount(f.mnt, 0); err != nil {
		f.t.Fatalf("umount: %v", err)
	}
}

func newFlakey(t *testing.T) *flakey {
	dir := t.TempDir()
	img := filepath.Join(dir, "p5.img")
	sh(t, "truncate", "-s", "32M", img)
	sh(t, "mkfs.ext4", "-q", "-F", img)
	f := &flakey{t: t, name: fmt.Sprintf("rstore-s9-%d", os.Getpid()), mnt: filepath.Join(dir, "mnt")}
	f.loop = sh(t, "losetup", "--find", "--show", img)
	t.Cleanup(func() { exec.Command("losetup", "-d", f.loop).Run() })
	f.sectors = sh(t, "blockdev", "--getsz", f.loop)
	sh(t, "dmsetup", "create", f.name, "--table", fmt.Sprintf("0 %s flakey %s 0 10800 0", f.sectors, f.loop))
	t.Cleanup(func() { exec.Command("dmsetup", "remove", "--retry", f.name).Run() })
	f.dev = "/dev/mapper/" + f.name
	if err := os.Mkdir(f.mnt, 0o700); err != nil {
		t.Fatal(err)
	}
	f.mount()
	t.Cleanup(func() { syscall.Unmount(f.mnt, syscall.MNT_DETACH) })
	return f
}

func TestCommitLostWrites(t *testing.T) {
	if os.Getenv("RSTORE_LOST_WRITES") != "1" {
		t.Skip("needs root, a loop device and dm-flakey: run tests/sl3/commit-lost-writes-255.sh")
	}
	defer func() { faultAt = nil }()
	// "end" = no cut inside the commit: the device drops writes only after Commit returned (the reply is out)
	for _, s := range append(append([]string{}, CommitSteps...), "end") {
		t.Run(s, func(t *testing.T) {
			f := newFlakey(t)
			v2 := filepath.Join(f.mnt, "v2")
			must(t, os.MkdirAll(filepath.Join(v2, "identity"), 0o700))
			must(t, os.WriteFile(filepath.Join(v2, "identity", "node_id"), []byte(testID+"\n"), 0o600))
			must(t, os.WriteFile(filepath.Join(v2, "HEAD"), head("batman-r 1", "factory 0"), 0o600))
			faultAt = nil
			g1, err := cm(f.mnt, goodAuth(), goodCfg())
			if err != nil {
				t.Fatal(err)
			}
			// the first generation is on the medium for sure
			f.umount()
			f.mount()
			faultAt = func(x string) error {
				if x == s {
					f.table("drop")
				}
				return nil
			}
			g2, err := cm(f.mnt, goodAuth(), goodCfg())
			faultAt = nil
			if err != nil || g2 != g1+1 {
				t.Fatalf("the commit over the dropping device: gen %d %v", g2, err)
			}
			if s == "end" {
				f.table("drop")
			}
			f.umount()
			f.table("up")
			f.mount()
			want := g1
			if s == "reclaim" || s == "end" {
				want = g2
			}
			if v := Stage1(f.mnt, live(testID, nil)); v.Code != Valid || v.Gen != want {
				t.Fatalf("writes lost from %s on: %+v, want generation %d", s, v, want)
			}
			g3, err := cm(f.mnt, goodAuth(), goodCfg())
			if err != nil {
				t.Fatalf("the next commit: %v", err)
			}
			if v := Stage1(f.mnt, live(testID, nil)); v.Code != Valid || v.Gen != g3 {
				t.Fatalf("after recovery: %+v", v)
			}
			f.umount()
		})
	}
}

package main

// #255 runtime apply, the helper's small steps (docs/design/255-radio-owner-design-v3.md §5.1 H2, §5.2 A6 / F1):
// the uci save directory is made by root before it is trusted (so nobody else can make it after the check), and a
// failure inside the window locks the two access files — and only those, with no uci commit.
// Trace (255-radio-owner-trace.md): D1, D6, D8, G4, G5 (unit halves). Written before the code.

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"batman-prov/ckeys"
)

func saveDir(t *testing.T) string {
	t.Helper()
	old := uciOwner
	uciOwner = uint32(os.Getuid())
	t.Cleanup(func() { uciOwner = old })
	return filepath.Join(t.TempDir(), ".uci")
}

// H2 (a): a save directory that does not exist is made (0700, ours) and then it is clean; today "missing" counted as
// clean without making it — a non-root process could make it right after the check (negative control).
func TestUCISaveDirIsMadeBeforeItIsTrusted(t *testing.T) {
	d := saveDir(t)
	if err := uciSaveDirClean(d); err != nil {
		t.Fatal(err)
	}
	st, err := os.Lstat(d)
	if err != nil || !st.IsDir() || st.Mode().Perm() != 0o700 {
		t.Fatalf("the save directory was not made 0700: %v %v", st, err)
	}
	if err := uciSaveDirClean(d); err != nil { // and again, now that it exists
		t.Fatal(err)
	}
	// a delta uci already committed (0 bytes) is nothing staged
	os.WriteFile(filepath.Join(d, "network"), nil, 0o600)
	if err := uciSaveDirClean(d); err != nil {
		t.Fatal(err)
	}
}

func TestUCISaveDirRefusals(t *testing.T) {
	cases := map[string]func(d string){
		"a staged delta": func(d string) {
			os.Mkdir(d, 0o700)
			os.WriteFile(filepath.Join(d, "wireless"), []byte("wireless.radio0.disabled='1'\n"), 0o600)
		},
		"readable by others": func(d string) { os.Mkdir(d, 0o755); os.Chmod(d, 0o755) },
		"a symlink": func(d string) {
			os.Mkdir(d+".real", 0o700)
			os.Symlink(d+".real", d)
		},
		"a file": func(d string) { os.WriteFile(d, nil, 0o600) },
	}
	for name, prep := range cases {
		t.Run(name, func(t *testing.T) {
			d := saveDir(t)
			prep(d)
			if err := uciSaveDirClean(d); err == nil {
				t.Fatal("trusted")
			}
		})
	}
	// it cannot be made: not trusted (and not "missing = clean")
	d := saveDir(t)
	parent := filepath.Dir(d)
	os.Chmod(parent, 0o500)
	defer os.Chmod(parent, 0o700)
	if os.Getuid() != 0 {
		if err := uciSaveDirClean(d); err == nil {
			t.Fatal("a save directory that could not be made was trusted")
		}
	}
	// another owner
	d = saveDir(t)
	os.Mkdir(d, 0o700)
	uciOwner = uint32(os.Getuid()) + 1
	if err := uciSaveDirClean(d); err == nil {
		t.Fatal("a save directory of another owner was trusted")
	}
}

// F1: the access files as the locked plan has them — root's field "!" and exactly the locked plan's keys (the lab
// keys on a bench rom, none otherwise); nothing else is written and uci is never called.
func TestLockAccessFiles(t *testing.T) {
	for name, rom := range map[string]ckeys.Rom{
		"production": {},
		"bench":      {Bench: true, LabKeys: []string{"ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAILab lab"}},
	} {
		t.Run(name, func(t *testing.T) {
			var gotRoot string
			var gotKeys []string
			calls := 0
			err := lockAccessFiles(rom, func(root string, keys []string) error {
				calls++
				gotRoot, gotKeys = root, keys
				return nil
			})
			if err != nil || calls != 1 || gotRoot != "!" {
				t.Fatalf("err %v calls %d root %q", err, calls, gotRoot)
			}
			want := 0
			if rom.Bench {
				want = 1
			}
			if len(gotKeys) != want {
				t.Fatalf("keys %v", gotKeys)
			}
		})
	}
	if err := lockAccessFiles(ckeys.Rom{}, func(string, []string) error { return errors.New("ro") }); err == nil {
		t.Fatal("a failed lock reported success")
	}
}

// A5: the stage-1 child takes the live identity from the running helper — exactly `--live-id <18 hex>`, nothing else.
func TestStage1Args(t *testing.T) {
	root, work, live, ok := stage1Args([]string{"/r", "/w", "--live-id", "0123456789abcdef01"})
	if !ok || root != "/r" || work != "/w" {
		t.Fatalf("%v %q %q", ok, root, work)
	}
	if id, err := live(); err != nil || id != "0123456789abcdef01" {
		t.Fatalf("live id %q %v", id, err)
	}
	if _, _, live, ok := stage1Args([]string{"/r", "/w"}); !ok || live == nil {
		t.Fatal("the boot's form was refused")
	}
	for _, bad := range [][]string{{"/r"}, {"/r", "/w", "--live-id"}, {"/r", "/w", "--live-id", "0123"},
		{"/r", "/w", "--live-id", "0123456789ABCDEF01"}, {"/r", "/w", "--live-id", "0123456789abcdef01", "x"},
		{"/r", "/w", "--other", "0123456789abcdef01"}, {"/r", "/w", "--live-id", "../../../etc/passwd"}} {
		if _, _, _, ok := stage1Args(bad); ok {
			t.Fatalf("accepted %v", bad)
		}
	}
}

// A11: JOINED counts only when joinwatch said it after the radio step ended (the state file is
// "JOINED <uptime> …"; an older JOINED is the network the node was on before this change).
func TestJoinedSince(t *testing.T) {
	d := t.TempDir()
	write := func(s string) { os.WriteFile(filepath.Join(d, "joinwatch.state"), []byte(s), 0o600) }
	if joinedSince(d, 0) {
		t.Fatal("joined without a state file")
	}
	write("JOINED 812.44 3 neighbours\n")
	if !joinedSince(d, 812) || !joinedSince(d, 100) || joinedSince(d, 813) {
		t.Fatal("JOINED 812.44 against 812 / 100 / 813")
	}
	for _, s := range []string{"WAITING 900\n", "JOINED\n", "JOINED soon\n", ""} {
		write(s)
		if joinedSince(d, 0) {
			t.Fatalf("joined on %q", s)
		}
	}
}

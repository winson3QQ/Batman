package release

// #255 SL-7 (docs/design/255-sl7-slots.md §4.2): the version floor. Written before the code; on main (89466d1) this
// file does not compile (FloorOK, DecideWithFloor, LoadFloor do not exist) = the negative control.

import (
	"os"
	"path/filepath"
	"testing"
)

// FloorOK compares only the release X.Y.Z of ver with the floor X.Y.Z: channel and +meta are ignored (§4.2 v3), so a
// candidate 2.0.0-rel.3 is not below its own floor 2.0.0. 0 = not below, 1 = below, 2 = cannot tell.
func TestSL7FloorOK(t *testing.T) {
	for _, c := range []struct {
		ver, floor string
		want       int
	}{
		{"1.5.14-wsl.42+076f3e4.fw5135c92.bench", "1.5.0", 0},
		{"1.5.14-wsl.42+076f3e4.fw5135c92.bench", "1.5.14", 0}, // same REL, a channel build: not below (B-M4 / r2)
		{"1.5.14", "1.5.14", 0},
		{"2.0.2-wsl.1+9e4b641.fwb96ed26.bench", "1.5.0", 0},   // #255 T55: the first chip image, the floor left at 1.5.0
		{"2.0.2-wsl.1+9e4b641.fwb96ed26.bench", "2.0.2", 0},   // and the day the floor is raised to it (#256)
		{"1.5.14-wsl.42+eb8e5ce.fw7a72755.bench", "2.0.2", 1}, // what that floor will then refuse: outcome 1's image
		{"2.0.0-rel.3", "2.0.0", 0},
		{"1.5.15-wsl.1", "1.5.14", 0},
		{"1.6.0", "1.5.99", 0},
		{"10.0.0", "9.99.99", 0}, // numeric, not lexical
		{"1.5.13-wsl.99+x", "1.5.14", 1},
		{"1.5.14-ci.7", "1.6.0", 1},
		{"0.9.9", "1.0.0", 1},
		{"garbage", "1.5.0", 2},
		{"", "1.5.0", 2},
		{"1.5.14", "", 2},
		{"1.5.14", "1.5.14-rel.1", 2}, // a floor with a channel is malformed (X.Y.Z only)
		{"1.5.14", "1.5", 2},
		{"1.5.14", " 1.5.0", 2},
		{"1.5.14-zz.1", "1.5.0", 2}, // an unknown channel: the version does not parse
	} {
		if got := FloorOK(c.ver, c.floor); got != c.want {
			t.Errorf("FloorOK(%q, %q) = %d, want %d", c.ver, c.floor, got, c.want)
		}
	}
}

// DecideWithFloor = Decide, then the floor (rule 4): an update below the running image's floor is refused with the
// downgrade reason even when S key 6 lists the running version; Decide's own refusals come first and unchanged; a
// floor that cannot be read or parsed refuses (fail-closed).
func TestSL7DecideWithFloor(t *testing.T) {
	cur := "1.5.20-wsl.3+a"
	up := &Release{Version: "1.5.21-wsl.1"}
	if r, why := DecideWithFloor(cur, "1.5.20", up); r != 0 {
		t.Fatalf("an upgrade above the floor refused: %d %s", r, why)
	}
	down := &Release{Version: "1.5.19-wsl.9", DowngradeFrom: []string{"1.5.20-wsl.3"}}
	if r, _ := Decide(cur, down); r != 0 {
		t.Fatalf("precondition: key 6 allows this downgrade without a floor, got %d", r)
	}
	if r, _ := DecideWithFloor(cur, "1.5.20", down); r != ReasonDowngrade {
		t.Errorf("a downgrade below the floor, listed in key 6: got %d, want %d (the floor wins over key 6)", r, ReasonDowngrade)
	}
	if r, _ := DecideWithFloor(cur, "1.5.19", down); r != 0 {
		t.Errorf("a key-6 downgrade still at / above the floor: got %d, want 0", r)
	}
	plain := &Release{Version: "1.5.19-wsl.9"}
	r1, _ := Decide(cur, plain)
	if r2, _ := DecideWithFloor(cur, "1.5.0", plain); r1 == 0 || r2 != r1 {
		t.Errorf("Decide's own refusal must come first and unchanged: Decide %d, DecideWithFloor %d", r1, r2)
	}
	for _, f := range []string{"", "1.5", "x", "1.5.0-rel.1"} {
		if r, _ := DecideWithFloor(cur, f, up); r == 0 {
			t.Errorf("floor %q accepted (must refuse: fail-closed)", f)
		}
	}
}

// LoadFloor reads release-min-version next to release-root.pub (the same reader: one line, regular file on the image's
// squashfs). Missing, malformed or not X.Y.Z = error. fsCheck is the squashfs test; in this test the temp dir is not
// squashfs, so only the cases that fail before it and the shape check through floorShape are exercised here, and the
// squashfs requirement itself is covered by readKeyFile's existing tests.
func TestSL7LoadFloor(t *testing.T) {
	d := t.TempDir()
	if _, err := LoadFloor(d); err == nil {
		t.Error("missing file: want an error")
	}
	os.Symlink("/etc/hostname", filepath.Join(d, "release-min-version"))
	if _, err := LoadFloor(d); err == nil {
		t.Error("a symlink: want an error")
	}
	for _, c := range []struct {
		s  string
		ok bool
	}{{"1.5.0", true}, {"10.20.30", true}, {"1.5.0-rel.1", false}, {"1.5", false}, {"01.5.0", false}, {"1.5.0 ", false}, {"", false}} {
		if got := floorShape(c.s); got != c.ok {
			t.Errorf("floorShape(%q) = %v, want %v", c.s, got, c.ok)
		}
	}
}

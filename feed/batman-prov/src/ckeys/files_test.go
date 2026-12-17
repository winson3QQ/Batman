package ckeys

// Trace: design §6.3 carried keys — access (shadow root line, authorized_keys, openmanetd auth / terminal / setup),
// continuity (dropbear host key: R wins), secret-file permissions (root 0600 every boot), write rule ("相同不寫；不同
// tmp → fsync → rename"; N22: a second boot writes nothing). openmanetd key names from the binary on 47ee
// (strings: auth.enable, setup.enabled, setup.complete, terminal.enable, terminal.shell; 2026-11-30, read-only).
// Written before the code (TDD, owner 2026-11-30).

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"batman-prov/rstore"
)

const shadow0 = "root:$1$old$abcdefghijklmnopqrstuv:19000:0:99999:7:::\n" +
	"daemon:*:0:0:99999:7:::\n" +
	"provd:!:0:0:99999:7:::\n"

// rom config.yml shape on 47ee: top-level keys without auth / terminal / setup
const omRom = "logLevel: info\n" +
	"gnss:\n  enable: true\n  sendAsExternalGNSSSource: false\n" +
	"blos:\n  enable: false\n" +
	"debug: false\n"

func tree(t *testing.T) Files {
	t.Helper()
	r := t.TempDir()
	for _, d := range []string{"etc/dropbear", "etc/openmanetd", "etc/config"} {
		must(t, os.MkdirAll(filepath.Join(r, d), 0o755))
	}
	must(t, os.WriteFile(filepath.Join(r, "etc/shadow"), []byte(shadow0), 0o644))
	must(t, os.WriteFile(filepath.Join(r, "etc/dropbear/authorized_keys"), []byte("ssh-ed25519 AAAAold old\n"), 0o644))
	must(t, os.WriteFile(filepath.Join(r, "etc/openmanetd/config.yml"), []byte(omRom), 0o644))
	must(t, os.WriteFile(filepath.Join(r, "etc/config/wireless"), []byte("config wifi-device 'radio0'\n"), 0o644))
	return Files{Root: r, UID: os.Getuid(), GID: os.Getgid()}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func rd(t *testing.T, f Files, p string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(f.Root, p))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func validD() Desired {
	return Desired{
		Root:     "$6$saltsaltsaltsalt$" + strings.Repeat("a", 86),
		SSHKeys:  []string{"ssh-ed25519 AAAAowner owner", "ssh-ed25519 AAAAsecond s"},
		OMAuth:   true,
		TTYLogin: true,
		Wireless: FromR,
		HostKeys: []rstore.HostKey{{Name: "dropbear_ed25519_host_key", Data: []byte("HOSTKEY")}},
	}
}

func TestApplyFilesValid(t *testing.T) {
	f := tree(t)
	d := validD()
	ch, err := f.Apply(d)
	if err != nil {
		t.Fatal(err)
	}
	// the change list names the files (relative paths), it is what converge logs as drift
	for _, want := range []string{"etc/shadow", "etc/dropbear/authorized_keys", "etc/openmanetd/config.yml", "etc/dropbear/dropbear_ed25519_host_key"} {
		found := false
		for _, c := range ch {
			found = found || c == want
		}
		if !found {
			t.Errorf("change list %v lacks %s", ch, want)
		}
	}
	sh := rd(t, f, "etc/shadow")
	if !strings.HasPrefix(sh, "root:"+d.Root+":19000:0:99999:7:::\n") {
		t.Fatalf("root line %q", strings.SplitN(sh, "\n", 2)[0])
	}
	if !strings.HasSuffix(sh, "daemon:*:0:0:99999:7:::\nprovd:!:0:0:99999:7:::\n") {
		t.Fatalf("other shadow lines changed: %q", sh)
	}
	if got := rd(t, f, "etc/dropbear/authorized_keys"); got != strings.Join(d.SSHKeys, "\n")+"\n" {
		t.Fatalf("authorized_keys %q", got)
	}
	om := rd(t, f, "etc/openmanetd/config.yml")
	for _, want := range []string{"auth:\n  enable: true\n", "setup:\n  enabled: false\n  complete: true\n", "terminal:\n  enable: false\n", "gnss:\n  enable: true\n  sendAsExternalGNSSSource: false\n", "logLevel: info\n"} {
		if !strings.Contains(om, want) {
			t.Fatalf("config.yml lacks %q:\n%s", want, om)
		}
	}
	if got := rd(t, f, "etc/dropbear/dropbear_ed25519_host_key"); got != "HOSTKEY" {
		t.Fatalf("host key %q", got)
	}
	for _, p := range []string{"etc/shadow", "etc/dropbear/authorized_keys", "etc/openmanetd/config.yml", "etc/config/wireless", "etc/dropbear/dropbear_ed25519_host_key"} {
		st, err := os.Stat(filepath.Join(f.Root, p))
		if err != nil || st.Mode().Perm() != 0o600 {
			t.Fatalf("%s mode %v %v", p, st.Mode(), err)
		}
	}
	if m, _ := filepath.Glob(filepath.Join(f.Root, "etc", "*", ".ck*")); len(m) != 0 {
		t.Fatalf("temp files left %v", m)
	}
}

// N22: the second apply of the same keys writes nothing (no file is replaced, no mtime moves).
func TestApplyFilesIdempotent(t *testing.T) {
	f := tree(t)
	d := validD()
	if _, err := f.Apply(d); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-time.Hour)
	paths := []string{"etc/shadow", "etc/dropbear/authorized_keys", "etc/openmanetd/config.yml", "etc/dropbear/dropbear_ed25519_host_key", "etc/config/wireless"}
	for _, p := range paths {
		must(t, os.Chtimes(filepath.Join(f.Root, p), old, old))
	}
	ch, err := f.Apply(d)
	if err != nil {
		t.Fatal(err)
	}
	if len(ch) != 0 {
		t.Fatalf("second apply changed %v", ch)
	}
	for _, p := range paths {
		st, _ := os.Stat(filepath.Join(f.Root, p))
		if !st.ModTime().Equal(old) {
			t.Fatalf("%s rewritten on the second apply", p)
		}
	}
}

// The locked face: root "!", authorized_keys empty (or the bench lab keys), host keys not touched.
func TestApplyFilesLocked(t *testing.T) {
	f := tree(t)
	must(t, os.WriteFile(filepath.Join(f.Root, "etc/dropbear/dropbear_ed25519_host_key"), []byte("BOOTSTRAP"), 0o600))
	d, _ := Compute("f1", nil, nil, Rom{})
	if _, err := f.Apply(d); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(rd(t, f, "etc/shadow"), "root:!:19000:") {
		t.Fatalf("root not locked: %q", rd(t, f, "etc/shadow"))
	}
	if got := rd(t, f, "etc/dropbear/authorized_keys"); got != "" {
		t.Fatalf("authorized_keys %q", got)
	}
	if got := rd(t, f, "etc/dropbear/dropbear_ed25519_host_key"); got != "BOOTSTRAP" {
		t.Fatalf("host key changed on a non-valid verdict: %q", got)
	}
	d, _ = Compute("f1", nil, nil, Rom{Bench: true, LabKeys: []string{"ssh-ed25519 AAAAlab lab"}})
	if _, err := f.Apply(d); err != nil {
		t.Fatal(err)
	}
	if got := rd(t, f, "etc/dropbear/authorized_keys"); got != "ssh-ed25519 AAAAlab lab\n" {
		t.Fatalf("bench authorized_keys %q", got)
	}
}

// Security re-review #455 (A M3 / B MINOR-3): locking down is best effort per file and root's field goes first — one
// file that cannot be written (here config.yml replaced by a symlink) must not leave the old root password usable on
// the serial console, nor the other files unlocked. The error is still returned.
func TestApplyFilesLockBestEffort(t *testing.T) {
	f := tree(t)
	om := filepath.Join(f.Root, "etc/openmanetd/config.yml")
	must(t, os.Remove(om))
	must(t, os.Symlink(filepath.Join(f.Root, "elsewhere"), om))
	d, _ := Compute("f5", nil, nil, Rom{})
	ch, err := f.Apply(d)
	if err == nil {
		t.Fatal("no error for the symlinked config.yml")
	}
	// the change list is in the order the steps ran: a lock-down cut short (power) has removed the password first
	if len(ch) == 0 || ch[0] != "etc/shadow" {
		t.Fatalf("lock-down order %v: root's field must go first", ch)
	}
	if !strings.HasPrefix(rd(t, f, "etc/shadow"), "root:!:19000:") {
		t.Fatalf("old root password kept: %q", strings.SplitN(rd(t, f, "etc/shadow"), "\n", 2)[0])
	}
	if got := rd(t, f, "etc/dropbear/authorized_keys"); got != "" {
		t.Fatalf("authorized_keys %q", got)
	}
	for _, p := range []string{"etc/shadow", "etc/dropbear/authorized_keys", "etc/config/wireless"} {
		if st, err := os.Stat(filepath.Join(f.Root, p)); err != nil || st.Mode().Perm() != 0o600 {
			t.Fatalf("%s mode %v %v", p, st.Mode(), err)
		}
	}
	if _, err := os.Lstat(filepath.Join(f.Root, "elsewhere")); err == nil {
		t.Fatal("wrote through the symlink")
	}
}

// openmanetd's own writers (setup-reset, the wizard) leave auth off / setup open: converge puts them back, whatever
// the YAML style, without duplicating keys (viper rejects a duplicate top-level key).
func TestApplyOMConfigOverridesDrift(t *testing.T) {
	for name, cur := range map[string]string{
		"block":     omRom + "auth:\n  enable: false\nsetup:\n  complete: false\n  enabled: true\nterminal:\n  enable: true\n  shell: /bin/ash\n",
		"flow":      "auth: {enable: false}\n" + omRom + "setup: {complete: false}\n",
		"commented": "# managed\n" + omRom + "auth:\n  # wizard\n  enable: false\n",
		// a column-0 comment inside a block does not end it in YAML: the indented line after it is still auth's
		"col0 comment": omRom + "auth:\n# set by the wizard\n  enable: false\n",
	} {
		f := tree(t)
		must(t, os.WriteFile(filepath.Join(f.Root, "etc/openmanetd/config.yml"), []byte(cur), 0o600))
		if _, err := f.Apply(validD()); err != nil {
			t.Fatal(err)
		}
		om := rd(t, f, "etc/openmanetd/config.yml")
		for _, k := range []string{"auth:", "setup:", "terminal:"} {
			if c := strings.Count("\n"+om, "\n"+k); c != 1 {
				t.Errorf("%s: %d top-level %s in\n%s", name, c, k, om)
			}
		}
		if strings.Count(om, "enable: false") != 2 || // blos (unmanaged) and terminal only
			strings.Contains(om, "enable: false\nsetup") || strings.Contains(om, "complete: false") || strings.Contains(om, "{enable: false}") {
			t.Errorf("%s: drift survived:\n%s", name, om)
		}
		if !strings.Contains(om, "gnss:\n  enable: true\n") {
			t.Errorf("%s: unmanaged keys lost:\n%s", name, om)
		}
	}
}

// A shadow without exactly one root line, or a symlinked secret file, is an error: converge then locks down rather
// than writing through a link or guessing.
func TestApplyFilesRefuses(t *testing.T) {
	f := tree(t)
	must(t, os.WriteFile(filepath.Join(f.Root, "etc/shadow"), []byte("daemon:*:0:0:99999:7:::\n"), 0o600))
	if _, err := f.Apply(validD()); err == nil {
		t.Error("shadow without root accepted")
	}
	f = tree(t)
	must(t, os.WriteFile(filepath.Join(f.Root, "etc/shadow"), []byte(shadow0+"root:x:0:0:99999:7:::\n"), 0o600))
	if _, err := f.Apply(validD()); err == nil {
		t.Error("shadow with two root lines accepted")
	}
	f = tree(t)
	target := filepath.Join(t.TempDir(), "elsewhere")
	must(t, os.WriteFile(target, []byte("keep\n"), 0o644))
	ak := filepath.Join(f.Root, "etc/dropbear/authorized_keys")
	must(t, os.Remove(ak))
	must(t, os.Symlink(target, ak))
	if _, err := f.Apply(validD()); err == nil {
		t.Error("symlinked authorized_keys accepted")
	}
	if b, _ := os.ReadFile(target); string(b) != "keep\n" {
		t.Errorf("wrote through a symlink: %q", b)
	}
}

// A write that fails after its temp file exists (here: the owner cannot be set) leaves no temp file and keeps the
// old content.
func TestApplyFilesFailedWriteLeavesNoTemp(t *testing.T) {
	f := tree(t)
	old := chownFile
	defer func() { chownFile = old }()
	chownFile = func(*os.File, int, int) error { return syscall.EPERM } // root or not, the chown fails
	if _, err := f.Apply(validD()); err == nil {
		t.Fatal("write with an impossible owner accepted")
	}
	for _, d := range []string{"etc/dropbear", "etc/openmanetd", "etc"} {
		if m, _ := filepath.Glob(filepath.Join(f.Root, d, ".ck-*")); len(m) != 0 {
			t.Fatalf("temp files left: %v", m)
		}
	}
	if got := rd(t, f, "etc/dropbear/authorized_keys"); got != "ssh-ed25519 AAAAold old\n" {
		t.Fatalf("old content changed: %q", got)
	}
}

// A missing authorized_keys or config.yml is created (0600); a missing wireless is not created (not ours to make).
func TestApplyFilesCreatesMissing(t *testing.T) {
	f := tree(t)
	must(t, os.Remove(filepath.Join(f.Root, "etc/dropbear/authorized_keys")))
	must(t, os.Remove(filepath.Join(f.Root, "etc/openmanetd/config.yml")))
	must(t, os.Remove(filepath.Join(f.Root, "etc/config/wireless")))
	if _, err := f.Apply(validD()); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"etc/dropbear/authorized_keys", "etc/openmanetd/config.yml"} {
		st, err := os.Stat(filepath.Join(f.Root, p))
		if err != nil || st.Mode().Perm() != 0o600 {
			t.Fatalf("%s: %v %v", p, st, err)
		}
	}
	if _, err := os.Lstat(filepath.Join(f.Root, "etc/config/wireless")); err == nil {
		t.Fatal("wireless created")
	}
}

// Security re-review r3 (#455 B MINOR-4): tailscale's state file holds the previous owner's tailnet identity — a
// secret file like the others: 0600 root on every verdict; missing is fine (tailscale never ran).
func TestTailscaleStateIsSecret(t *testing.T) {
	f := tree(t)
	must(t, os.MkdirAll(filepath.Join(f.Root, "etc/tailscale"), 0o755))
	must(t, os.WriteFile(filepath.Join(f.Root, "etc/tailscale/tailscaled.state"), []byte("{}\n"), 0o644))
	d, _ := Compute("f5", nil, nil, Rom{})
	if _, err := f.Apply(d); err != nil {
		t.Fatal(err)
	}
	if st, err := os.Stat(filepath.Join(f.Root, "etc/tailscale/tailscaled.state")); err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("tailscaled.state mode %v %v", st.Mode(), err)
	}
	g := tree(t)
	if _, err := g.Apply(d); err != nil {
		t.Fatalf("no tailscale state: %v", err)
	}
}

// #439 (docs/design/439-web-services.md §4.3): openmanetd's web UI, TLS UI and API listen on loopback only — the three
// listen keys are part of the managed block, whatever the file held before (other spelling of the key included:
// viper reads keys case-insensitively), and every other top-level entry stays.
func TestOMListenLoopback439(t *testing.T) {
	want := []string{
		"openmanetFrontendHostPort: \"127.0.0.1:8080\"\n",
		"openmanetAPIAddress: \"127.0.0.1:8087\"\n",
		"frontend:\n  tlsHostPort: \"127.0.0.1:8081\"\n",
	}
	for name, cur := range map[string]string{
		"empty":       "",
		"stock":       "logLevel: info\ngnss:\n  enable: true\nauth:\n  enable: true\n",
		"open values": "openmanetFrontendHostPort: 0.0.0.0:8080\nopenmanetAPIAddress: \"0.0.0.0:8087\"\nfrontend:\n  tlsHostPort: 0.0.0.0:8081\n  tlsCertFile: /x\nlogLevel: info\n",
		"other case":  "OpenMANETFrontendHostPort: 0.0.0.0:8080\nOPENMANETAPIADDRESS: 0.0.0.0:8087\nFrontend:\n  tlsHostPort: 0.0.0.0:8081\nlogLevel: info\n",
		"flow style":  "frontend: {tlsHostPort: \"0.0.0.0:8081\"}\nlogLevel: info\n",
	} {
		got := string(omWith([]byte(cur)))
		for _, w := range want {
			if strings.Count(got, w) != 1 {
				t.Errorf("%s: want exactly one %q in:\n%s", name, w, got)
			}
		}
		if strings.Contains(got, "0.0.0.0") {
			t.Errorf("%s: an open listen address survived:\n%s", name, got)
		}
		low := strings.ToLower(got)
		for _, k := range []string{"openmanetfrontendhostport:", "openmanetapiaddress:", "\nfrontend:"} {
			if strings.Count("\n"+low, k) != 1 && strings.Count(low, k) != 1 {
				t.Errorf("%s: key %q appears more than once (viper is case-insensitive):\n%s", name, k, got)
			}
		}
		if cur != "" && strings.Contains(cur, "logLevel") && !strings.Contains(got, "logLevel: info\n") {
			t.Errorf("%s: an unmanaged top-level entry was dropped:\n%s", name, got)
		}
		if string(omWith([]byte(got))) != got {
			t.Errorf("%s: not idempotent", name)
		}
	}
}

// #255 ② review MINOR-3: every directory put creates a temp file in (a valid Apply writes every file it owns, and
// ApplyAccess its two) is one SweepTemps sweeps — a new put target outside tempDirs fails here.
func TestSweepTempsCoversEveryPutDirectory(t *testing.T) {
	f := tree(t)
	seen := map[string]bool{}
	old := chownFile
	defer func() { chownFile = old }()
	chownFile = func(tf *os.File, uid, gid int) error {
		rel, _ := filepath.Rel(f.Root, filepath.Dir(tf.Name()))
		seen[rel] = true
		return old(tf, uid, gid)
	}
	if _, err := f.Apply(validD()); err != nil {
		t.Fatal(err)
	}
	if err := f.ApplyAccess("!", []string{"ssh-ed25519 AAAAother o"}); err != nil {
		t.Fatal(err)
	}
	if len(seen) == 0 {
		t.Fatal("no put observed: the check checked nothing")
	}
	for d := range seen {
		in := false
		for _, s := range tempDirs {
			in = in || s == d
		}
		if !in {
			t.Errorf("put writes temp files in %s, which SweepTemps does not sweep", d)
		}
	}
	for _, d := range []string{"etc", "etc/dropbear", "etc/openmanetd"} {
		if !seen[d] {
			t.Errorf("no put observed in %s (the test no longer drives every target)", d)
		}
	}
}

// #255 ② (2026-12-17, found by the #41 review MINOR-5): put's temp file (`.ck-<name>.*`, CreateTemp in the target's
// directory) survives a cut between CreateTemp and rename — put removes it only on an error it sees. Nothing else
// removed it. SweepTemps removes exactly those: regular files and symlinks named `.ck-*` in the directories put
// writes into (etc, etc/dropbear, etc/openmanetd); never a directory, never another name, never through a symlink.
func TestSweepTempsLeftByACut(t *testing.T) {
	f := tree(t)
	var left []string
	for _, rel := range []string{"etc/shadow", "etc/dropbear/authorized_keys", "etc/openmanetd/config.yml",
		"etc/dropbear/dropbear_ed25519_host_key"} {
		dir := filepath.Join(f.Root, filepath.Dir(rel))
		tf, err := os.CreateTemp(dir, ".ck-"+filepath.Base(rel)+".") // what put leaves when the cut comes before rename
		must(t, err)
		_, err = tf.WriteString("root:$1$cut$xxxxxxxxxxxxxxxxxxxxxx:1:0:99999:7:::\n")
		must(t, err)
		must(t, tf.Close())
		left = append(left, tf.Name())
	}
	// not ours: another name, a directory with the prefix (and a file in it), a symlink's target outside the tree
	other := filepath.Join(f.Root, "etc", ".other")
	must(t, os.WriteFile(other, []byte("x"), 0o600))
	must(t, os.MkdirAll(filepath.Join(f.Root, "etc", ".ck-dir"), 0o755))
	must(t, os.WriteFile(filepath.Join(f.Root, "etc", ".ck-dir", "in"), []byte("x"), 0o600))
	target := filepath.Join(t.TempDir(), "outside")
	must(t, os.WriteFile(target, []byte("keep\n"), 0o600))
	link := filepath.Join(f.Root, "etc/dropbear", ".ck-authorized_keys.link")
	must(t, os.Symlink(target, link))

	// the bug, kept as the negative control: a full apply (main's boot path) does not remove what a cut left
	if _, err := f.Apply(validD()); err != nil {
		t.Fatal(err)
	}
	for _, p := range left {
		if _, err := os.Lstat(p); err != nil {
			t.Fatalf("precondition: Apply already removes %s (%v): the control no longer shows the fault", p, err)
		}
	}

	dry := f
	dry.Dry = true
	if got, err := dry.SweepTemps(); err != nil || len(got) != 0 {
		t.Fatalf("dry sweep removed %v (%v)", got, err)
	}
	for _, p := range left {
		if _, err := os.Lstat(p); err != nil {
			t.Fatalf("dry sweep removed %s", p)
		}
	}

	got, err := f.SweepTemps()
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != len(left)+1 {
		t.Fatalf("removed %v, want the %d temp files and the symlink", got, len(left))
	}
	for _, p := range append(left, link) {
		if _, err := os.Lstat(p); err == nil {
			t.Fatalf("%s still there", p)
		}
	}
	for _, n := range got { // relative names only (they go to the log)
		if filepath.IsAbs(n) || !strings.Contains(n, ".ck-") {
			t.Fatalf("logged name %q", n)
		}
	}
	if b, _ := os.ReadFile(target); string(b) != "keep\n" {
		t.Fatalf("symlink target changed: %q", b)
	}
	for _, p := range []string{other, filepath.Join(f.Root, "etc", ".ck-dir", "in")} {
		if _, err := os.Lstat(p); err != nil {
			t.Fatalf("removed what is not a temp file: %s", p)
		}
	}
	if again, err := f.SweepTemps(); err != nil || len(again) != 0 {
		t.Fatalf("second sweep: %v %v", again, err)
	}
	// a missing directory (a rom without openmanetd) is not an error
	must(t, os.RemoveAll(filepath.Join(f.Root, "etc/openmanetd")))
	if _, err := f.SweepTemps(); err != nil {
		t.Fatalf("missing directory: %v", err)
	}
}

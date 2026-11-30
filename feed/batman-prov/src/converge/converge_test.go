package converge

// Trace rows (docs/design/255-state-layout-trace.md): §5 RUNDIR `verdict` / `converged` (format, missing / stale /
// malformed → f5, converged written last and absent during re-converge: N28), §2 "內部錯誤" (N9: the stage-1 child
// crashes or times out → f5 internal), §6 "converge 是承載鍵最終寫入者" (keys applied for every verdict, a failed
// apply locks down and ends f5 internal). Written before the code (TDD, owner 2026-11-30).

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"batman-prov/rstore"
)

const bid = "0b2c3d4e-1111-2222-3333-444455556666"

type rec struct {
	calls   []string
	mounted bool
}

func rundir(t *testing.T) string {
	t.Helper()
	d := filepath.Join(t.TempDir(), "batman")
	if err := os.Mkdir(d, 0o700); err != nil {
		t.Fatal(err)
	}
	return d
}

func env(t *testing.T, rd string, r *rec, s1 func(ctx context.Context, root, work string) (rstore.Verdict, error)) Env {
	return Env{
		RunDir:  rd,
		BootID:  func() string { return bid },
		Mount:   func(dir string) error { r.calls = append(r.calls, "mount"); r.mounted = true; return nil },
		Unmount: func(dir string) error { r.calls = append(r.calls, "umount"); r.mounted = false; return nil },
		Stage1:  s1,
		Keys: func(v rstore.Verdict) error {
			r.calls = append(r.calls, "keys:"+v.Code+":"+v.Reason)
			return nil
		},
		Log:     func(string, ...any) {},
		Timeout: 2 * time.Second,
	}
}

func fixed(v rstore.Verdict) func(context.Context, string, string) (rstore.Verdict, error) {
	return func(context.Context, string, string) (rstore.Verdict, error) { return v, nil }
}

func readf(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestBootValidWritesVerdictThenConverged(t *testing.T) {
	rd, r := rundir(t), &rec{}
	e := env(t, rd, r, fixed(rstore.Verdict{Code: rstore.Valid, Gen: 4}))
	// keys must see the verdict already written and converged NOT yet written (design §6.1 order)
	e.Keys = func(v rstore.Verdict) error {
		if _, err := os.Stat(filepath.Join(rd, "verdict")); err != nil {
			t.Errorf("keys ran before verdict was written")
		}
		if _, err := os.Lstat(filepath.Join(rd, "converged")); err == nil {
			t.Errorf("converged existed while keys were being written")
		}
		r.calls = append(r.calls, "keys:"+v.Code)
		return nil
	}
	v, err := Boot(e)
	if err != nil || v.Code != rstore.Valid {
		t.Fatalf("got %+v %v", v, err)
	}
	if got := readf(t, filepath.Join(rd, "verdict")); got != "v1 "+bid+" valid\n" {
		t.Fatalf("verdict file [%q]", got)
	}
	if got := readf(t, filepath.Join(rd, "converged")); got != bid+"\n" {
		t.Fatalf("converged file [%q]", got)
	}
	if strings.Join(r.calls, ",") != "mount,umount,keys:valid" {
		t.Fatalf("order %v (p5 must be unmounted before keys; keys once)", r.calls)
	}
	for _, f := range []string{"verdict", "converged"} {
		st, _ := os.Stat(filepath.Join(rd, f))
		if st.Mode().Perm() != 0o600 {
			t.Fatalf("%s mode %v", f, st.Mode())
		}
	}
	if names := ls(rd); names != "converged r verdict" {
		t.Fatalf("RUNDIR holds [%s], want converged r verdict (no mount point, no temp)", names)
	}
}

func ls(d string) string {
	m, _ := os.ReadDir(d)
	var n []string
	for _, e := range m {
		n = append(n, e.Name())
	}
	return strings.Join(n, " ")
}

// Design §6.1 "RUNDIR 工作副本": the child fills the work dir on a valid verdict; converge puts it in place as
// RUNDIR/r (0700) before the keys read it, replacing an older one.
func TestBootValidInstallsWorkCopy(t *testing.T) {
	rd, r := rundir(t), &rec{}
	must := func(err error) {
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.Mkdir(filepath.Join(rd, "r"), 0o700))
	must(os.WriteFile(filepath.Join(rd, "r", "auth.cbor"), []byte("old"), 0o600))
	e := env(t, rd, r, func(_ context.Context, root, work string) (rstore.Verdict, error) {
		return rstore.Verdict{Code: rstore.Valid, Gen: 7}, os.WriteFile(filepath.Join(work, "auth.cbor"), []byte("gen7"), 0o600)
	})
	e.Keys = func(v rstore.Verdict) error {
		b, err := os.ReadFile(filepath.Join(rd, "r", "auth.cbor"))
		if err != nil || string(b) != "gen7" {
			t.Errorf("keys saw working copy %q %v", b, err)
		}
		return nil
	}
	if _, err := Boot(e); err != nil {
		t.Fatal(err)
	}
	st, err := os.Lstat(filepath.Join(rd, "r"))
	if err != nil || !st.IsDir() || st.Mode().Perm() != 0o700 {
		t.Fatalf("r: %v %v", st, err)
	}
	if names := ls(rd); names != "converged r verdict" {
		t.Fatalf("RUNDIR [%s]", names)
	}
}

// Any other verdict leaves NO working copy (an old one would hand R's secrets to the next re-converge).
func TestBootNonValidRemovesWorkCopy(t *testing.T) {
	for _, s1 := range []func(context.Context, string, string) (rstore.Verdict, error){
		fixed(rstore.Verdict{Code: rstore.FactoryPending}),
		fixed(rstore.Verdict{Code: rstore.F5, Reason: rstore.ReasonBroken}),
		func(context.Context, string, string) (rstore.Verdict, error) { return rstore.Verdict{}, os.ErrInvalid },
	} {
		rd, r := rundir(t), &rec{}
		if err := os.MkdirAll(filepath.Join(rd, "r"), 0o700); err != nil {
			t.Fatal(err)
		}
		os.WriteFile(filepath.Join(rd, "r", "auth.cbor"), []byte("stale"), 0o600)
		Boot(env(t, rd, r, s1))
		if names := ls(rd); names != "converged verdict" {
			t.Fatalf("RUNDIR [%s]", names)
		}
	}
}

// Design §5.2 / §6.1 "RUNDIR 事實": RUNDIR/reset-pending exists exactly when the verdict is factory-pending with
// reset-progress in R (the S89 stage 2 then waits); written before converged; removed on any other verdict.
func TestBootResetPendingMarker(t *testing.T) {
	rd, r := rundir(t), &rec{}
	e := env(t, rd, r, fixed(rstore.Verdict{Code: rstore.FactoryPending, ResetPending: true}))
	e.Keys = func(v rstore.Verdict) error {
		if _, err := os.Stat(filepath.Join(rd, "reset-pending")); err != nil {
			t.Errorf("reset-pending not written before the keys / converged")
		}
		return nil
	}
	if _, err := Boot(e); err != nil {
		t.Fatal(err)
	}
	st, err := os.Lstat(filepath.Join(rd, "reset-pending"))
	if err != nil || !st.Mode().IsRegular() || st.Mode().Perm() != 0o600 {
		t.Fatalf("marker %v %v", st, err)
	}
	for _, v := range []rstore.Verdict{{Code: rstore.FactoryPending}, {Code: rstore.Valid}, {Code: rstore.F5, Reason: "broken"}} {
		e := env(t, rd, r, fixed(v))
		if _, err := Boot(e); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Lstat(filepath.Join(rd, "reset-pending")); err == nil {
			t.Fatalf("%+v: stale reset-pending left", v)
		}
	}
}

// Design §6.1: the helper retries a failed converge (f5 internal) every 60 s. The retry reads R again like a boot,
// but `converged` from the failed attempt must be gone first: Boot writes the verdict before the keys, and a gate
// seeing the old `converged` with the new verdict would open before the keys are applied.
func TestRetryRemovesConvergedFirst(t *testing.T) {
	rd, r := rundir(t), &rec{}
	e := env(t, rd, r, func(context.Context, string, string) (rstore.Verdict, error) {
		return rstore.Verdict{}, errors.New("crash")
	})
	if _, err := Boot(e); err != nil {
		t.Fatal(err)
	}
	if got := readf(t, filepath.Join(rd, "verdict")); got != "v1 "+bid+" f5 internal\n" {
		t.Fatalf("setup: %q", got)
	}
	e.Stage1 = fixed(rstore.Verdict{Code: rstore.Valid, Gen: 2})
	e.Keys = func(v rstore.Verdict) error {
		if _, err := os.Lstat(filepath.Join(rd, "converged")); err == nil {
			t.Errorf("converged present while the retry applies keys for %s", v.Code)
		}
		return nil
	}
	v, err := Retry(e)
	if err != nil || v.Code != rstore.Valid {
		t.Fatalf("%+v %v", v, err)
	}
	if got := readf(t, filepath.Join(rd, "converged")); got != bid+"\n" {
		t.Fatalf("converged %q", got)
	}
}

// N4b / S-bypass (design-v7 lifecycle: `batman_bypass=1` -> R neither read nor written, locked, mesh down; only a
// bench rom has the lab keys): converge does not mount p5, does not run stage 1, writes f5 bypass, applies the
// locked keys, leaves no working copy.
func TestBootBypass(t *testing.T) {
	rd, r := rundir(t), &rec{}
	os.MkdirAll(filepath.Join(rd, "r"), 0o700)
	e := env(t, rd, r, func(context.Context, string, string) (rstore.Verdict, error) {
		t.Errorf("stage 1 ran on a bypass boot")
		return rstore.Verdict{Code: rstore.Valid}, nil
	})
	e.Bypass = func() bool { return true }
	v, err := Boot(e)
	if err != nil || v.Code != rstore.F5 || v.Reason != ReasonBypass {
		t.Fatalf("%+v %v", v, err)
	}
	if strings.Join(r.calls, ",") != "keys:f5:bypass" {
		t.Fatalf("calls %v (no mount on a bypass boot)", r.calls)
	}
	if got := readf(t, filepath.Join(rd, "verdict")); got != "v1 "+bid+" f5 bypass\n" {
		t.Fatalf("verdict %q", got)
	}
	if names := ls(rd); names != "converged verdict" {
		t.Fatalf("RUNDIR [%s]", names)
	}
	// Bypass nil (not wired) or false: a normal boot
	r2 := &rec{}
	e2 := env(t, rundir(t), r2, fixed(rstore.Verdict{Code: rstore.FactoryPending}))
	e2.Bypass = func() bool { return false }
	if v, _ := Boot(e2); v.Code != rstore.FactoryPending {
		t.Fatalf("bypass false: %+v", v)
	}
}

// Code review #455 F1: /tmp is empty on every boot and nothing before S11 creates RUNDIR on an ordinary boot. Boot
// creates it (0700) like rundir.sh batman_rundir — only under a parent that is ours, not a symlink and not group /
// other writable — and then writes as usual. A bad parent still refuses (nothing created, nothing written).
func TestBootCreatesMissingRunDir(t *testing.T) {
	parent := t.TempDir()
	os.Chmod(parent, 0o755)
	rd := filepath.Join(parent, "batman")
	r := &rec{}
	v, err := Boot(env(t, rd, r, fixed(rstore.Verdict{Code: rstore.FactoryPending})))
	if err != nil || v.Code != rstore.FactoryPending {
		t.Fatalf("%+v %v", v, err)
	}
	st, err := os.Lstat(rd)
	if err != nil || !st.IsDir() || st.Mode().Perm() != 0o700 {
		t.Fatalf("RUNDIR %v %v", st, err)
	}
	if got := readf(t, filepath.Join(rd, "converged")); got != bid+"\n" {
		t.Fatalf("converged %q", got)
	}
	// a group/other-writable parent: refused, nothing created
	bad := t.TempDir()
	os.Chmod(bad, 0o777)
	rd2 := filepath.Join(bad, "batman")
	if _, err := Boot(env(t, rd2, &rec{}, fixed(rstore.Verdict{Code: rstore.Valid}))); err == nil {
		t.Fatal("RUNDIR created under a world-writable parent")
	}
	if _, err := os.Lstat(rd2); err == nil {
		t.Fatal("something was created under a world-writable parent")
	}
	// Reconverge too
	parent3 := t.TempDir()
	rd3 := filepath.Join(parent3, "batman")
	if err := Reconverge(env(t, rd3, &rec{}, fixed(rstore.Verdict{Code: rstore.Valid})), rstore.Verdict{Code: "f1"}); err != nil {
		t.Fatalf("reconverge with a missing RUNDIR: %v", err)
	}
}

// Security review #455 S4 / S6, design §6.1 "re-converge ... reload / start / stop 受影響的服務": after a re-converge
// or a successful retry the services follow the new verdict (Services runs once converged is back, with the final
// verdict — f5 internal after a lock-down). The S11 boot leaves that to rcS (no Services call).
func TestServicesFollowReconverge(t *testing.T) {
	rd, r := rundir(t), &rec{}
	var seen []string
	e := env(t, rd, r, fixed(rstore.Verdict{Code: rstore.FactoryPending}))
	e.Services = func(v rstore.Verdict, _ bool) {
		if _, err := os.Stat(filepath.Join(rd, "converged")); err != nil {
			t.Errorf("services ran before converged was written")
		}
		seen = append(seen, v.Code+":"+v.Reason)
	}
	if _, err := Boot(e); err != nil {
		t.Fatal(err)
	}
	if len(seen) != 0 {
		t.Fatalf("Boot (S11) touched services: %v", seen)
	}
	Reconverge(e, rstore.Verdict{Code: rstore.F5, Reason: "factory-untrusted"})
	e.Keys = func(v rstore.Verdict) error {
		if v.Code == rstore.Valid {
			return errors.New("uci")
		}
		return nil
	}
	Reconverge(e, rstore.Verdict{Code: rstore.Valid})
	e.Keys = func(rstore.Verdict) error { return nil }
	e.Stage1 = fixed(rstore.Verdict{Code: "f7"})
	Retry(e)
	if strings.Join(seen, ",") != "f5:factory-untrusted,f5:internal,f7:" {
		t.Fatalf("services saw %v", seen)
	}
}

// Security re-review #455 (B MINOR-5): verdict and converged are two files. A whole re-converge (remove converged →
// keys → new verdict → converged) can fall between the reader's reads; then the reader must not answer the old
// verdict (keys already changed): verdict, converged, verdict again, both equal.
func TestReadSettledRace(t *testing.T) {
	rd := rundir(t)
	os.WriteFile(filepath.Join(rd, "verdict"), []byte("v1 "+bid+" valid\n"), 0o600)
	os.WriteFile(filepath.Join(rd, "converged"), []byte(bid+"\n"), 0o600)
	settleHook = func() { // a full re-converge to f5 between the reads
		os.Remove(filepath.Join(rd, "converged"))
		os.WriteFile(filepath.Join(rd, "verdict"), []byte("v1 "+bid+" f5 factory-untrusted\n"), 0o600)
		os.WriteFile(filepath.Join(rd, "converged"), []byte(bid+"\n"), 0o600)
	}
	defer func() { settleHook = nil }()
	if c, _ := ReadSettled(rd, bid); c == rstore.Valid {
		t.Fatal("answered the verdict a re-converge had already replaced")
	}
	settleHook = func() { os.Remove(filepath.Join(rd, "converged")) } // mid re-converge
	os.WriteFile(filepath.Join(rd, "verdict"), []byte("v1 "+bid+" valid\n"), 0o600)
	if c, r := ReadSettled(rd, bid); c != rstore.F5 || r != ReasonNotConverged {
		t.Fatalf("mid re-converge: %s %s", c, r)
	}
}

// Security review #455 S5: Boot writes the verdict before the keys; a reader that acts on it (node state changes,
// later the OTA gate) must also see this boot's converged, else it reads f5 not-converged.
func TestReadSettled(t *testing.T) {
	rd := rundir(t)
	os.WriteFile(filepath.Join(rd, "verdict"), []byte("v1 "+bid+" valid\n"), 0o600)
	if c, r := ReadSettled(rd, bid); c != rstore.F5 || r != ReasonNotConverged {
		t.Fatalf("no converged: %s %s", c, r)
	}
	os.WriteFile(filepath.Join(rd, "converged"), []byte("other\n"), 0o600)
	if c, _ := ReadSettled(rd, bid); c != rstore.F5 {
		t.Fatalf("another boot's converged: %s", c)
	}
	os.WriteFile(filepath.Join(rd, "converged"), []byte(bid+"\n"), 0o600)
	if c, _ := ReadSettled(rd, bid); c != rstore.Valid {
		t.Fatalf("settled: %s", c)
	}
	os.Remove(filepath.Join(rd, "verdict"))
	if c, r := ReadSettled(rd, bid); c != rstore.F5 || r != ReasonMissing {
		t.Fatalf("no verdict: %s %s", c, r)
	}
}

func TestBootF5ReasonInFile(t *testing.T) {
	rd, r := rundir(t), &rec{}
	if _, err := Boot(env(t, rd, r, fixed(rstore.Verdict{Code: rstore.F5, Reason: rstore.ReasonBroken}))); err != nil {
		t.Fatal(err)
	}
	if got := readf(t, filepath.Join(rd, "verdict")); got != "v1 "+bid+" f5 broken\n" {
		t.Fatalf("verdict file [%q]", got)
	}
	if r.calls[len(r.calls)-1] != "keys:f5:broken" {
		t.Fatalf("keys must be applied for f5 too (lock down): %v", r.calls)
	}
}

func TestBootFactoryPending(t *testing.T) {
	rd, r := rundir(t), &rec{}
	if _, err := Boot(env(t, rd, r, fixed(rstore.Verdict{Code: rstore.FactoryPending}))); err != nil {
		t.Fatal(err)
	}
	if got := readf(t, filepath.Join(rd, "verdict")); got != "v1 "+bid+" factory-pending\n" {
		t.Fatalf("verdict file [%q]", got)
	}
}

// N9: the stage-1 reader crashes → the parent still writes a verdict (f5 internal) and converged.
func TestBootChildCrashIsF5Internal(t *testing.T) {
	rd, r := rundir(t), &rec{}
	e := env(t, rd, r, func(context.Context, string, string) (rstore.Verdict, error) {
		return rstore.Verdict{}, errors.New("signal: segmentation fault")
	})
	v, _ := Boot(e)
	if v.Code != rstore.F5 || v.Reason != ReasonInternal {
		t.Fatalf("got %+v", v)
	}
	if got := readf(t, filepath.Join(rd, "verdict")); got != "v1 "+bid+" f5 internal\n" {
		t.Fatalf("verdict file [%q]", got)
	}
	if got := readf(t, filepath.Join(rd, "converged")); got != bid+"\n" {
		t.Fatalf("converged [%q]", got)
	}
	if r.mounted {
		t.Fatalf("p5 left mounted")
	}
}

// N9: the reader hangs past the time limit (design §4: 60 s) → f5 internal, not a hung boot.
func TestBootChildTimeoutIsF5Internal(t *testing.T) {
	rd, r := rundir(t), &rec{}
	// a reader that would answer "valid" only after 2 s: the limit must cut it off first
	e := env(t, rd, r, func(ctx context.Context, _, _ string) (rstore.Verdict, error) {
		select {
		case <-ctx.Done():
			return rstore.Verdict{}, ctx.Err()
		case <-time.After(2 * time.Second):
			return rstore.Verdict{Code: rstore.Valid, Gen: 1}, nil
		}
	})
	e.Timeout = 50 * time.Millisecond
	start := time.Now()
	v, _ := Boot(e)
	if v.Code != rstore.F5 || v.Reason != ReasonInternal || time.Since(start) > time.Second {
		t.Fatalf("got %+v after %v", v, time.Since(start))
	}
}

// p5 cannot be mounted = R cannot be read → f5 unreadable (the read-error class that may try the other slot).
func TestBootMountFailIsUnreadable(t *testing.T) {
	rd, r := rundir(t), &rec{}
	e := env(t, rd, r, func(context.Context, string, string) (rstore.Verdict, error) {
		t.Errorf("stage 1 must not run without p5")
		return rstore.Verdict{}, nil
	})
	e.Mount = func(string) error { return errors.New("mount: I/O error") }
	v, _ := Boot(e)
	if v.Code != rstore.F5 || v.Reason != rstore.ReasonUnreadable {
		t.Fatalf("got %+v", v)
	}
	if got := readf(t, filepath.Join(rd, "verdict")); got != "v1 "+bid+" f5 unreadable\n" {
		t.Fatalf("verdict [%q]", got)
	}
	if m, _ := os.ReadDir(rd); len(m) != 2 {
		t.Fatalf("mount point left in RUNDIR: %v", m)
	}
}

// A failed key apply locks down (keys for f5 internal) and the verdict says f5 internal.
func TestBootKeysFailLocksDown(t *testing.T) {
	rd, r := rundir(t), &rec{}
	e := env(t, rd, r, fixed(rstore.Verdict{Code: rstore.Valid, Gen: 2}))
	e.Keys = func(v rstore.Verdict) error {
		r.calls = append(r.calls, "keys:"+v.Code+":"+v.Reason)
		if v.Code == rstore.Valid {
			return errors.New("uci commit failed")
		}
		return nil
	}
	v, _ := Boot(e)
	if v.Code != rstore.F5 || v.Reason != ReasonInternal {
		t.Fatalf("got %+v", v)
	}
	if strings.Join(r.calls, ",") != "mount,umount,keys:valid:,keys:f5:internal" {
		t.Fatalf("calls %v", r.calls)
	}
	if got := readf(t, filepath.Join(rd, "verdict")); got != "v1 "+bid+" f5 internal\n" {
		t.Fatalf("verdict [%q]", got)
	}
	if got := readf(t, filepath.Join(rd, "converged")); got != bid+"\n" {
		t.Fatalf("converged [%q]", got)
	}
}

// RUNDIR that is not ours (symlink, wrong mode) → nothing written, error (the gate then sees no converged = closed).
func TestBootRefusesUnsafeRunDir(t *testing.T) {
	base := t.TempDir()
	real := filepath.Join(base, "real")
	if err := os.Mkdir(real, 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(base, "batman")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	wide := filepath.Join(base, "wide")
	if err := os.Mkdir(wide, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(wide, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, rd := range []string{link, wide} {
		r := &rec{}
		if _, err := Boot(env(t, rd, r, fixed(rstore.Verdict{Code: rstore.Valid}))); err == nil {
			t.Fatalf("%s: accepted", rd)
		}
		for _, d := range []string{real, wide} {
			if m, _ := os.ReadDir(d); len(m) != 0 {
				t.Fatalf("%s: wrote into %s", rd, d)
			}
		}
	}
}

// N28 (contract half): during re-converge `converged` does not exist; afterwards verdict and converged are back.
func TestReconvergeRemovesConvergedFirst(t *testing.T) {
	rd, r := rundir(t), &rec{}
	e := env(t, rd, r, fixed(rstore.Verdict{Code: rstore.FactoryPending}))
	if _, err := Boot(e); err != nil {
		t.Fatal(err)
	}
	e.Keys = func(v rstore.Verdict) error {
		if _, err := os.Lstat(filepath.Join(rd, "converged")); err == nil {
			t.Errorf("converged still present while keys change")
		}
		return nil
	}
	if err := Reconverge(e, rstore.Verdict{Code: rstore.Valid, Gen: 1}); err != nil {
		t.Fatal(err)
	}
	if got := readf(t, filepath.Join(rd, "verdict")); got != "v1 "+bid+" valid\n" {
		t.Fatalf("verdict [%q]", got)
	}
	if got := readf(t, filepath.Join(rd, "converged")); got != bid+"\n" {
		t.Fatalf("converged [%q]", got)
	}
}

func TestReconvergeKeysFailEndsF5Internal(t *testing.T) {
	rd, r := rundir(t), &rec{}
	e := env(t, rd, r, fixed(rstore.Verdict{Code: rstore.Valid}))
	if _, err := Boot(e); err != nil {
		t.Fatal(err)
	}
	var seen []string
	e.Keys = func(v rstore.Verdict) error {
		seen = append(seen, v.Code+":"+v.Reason)
		if v.Code == rstore.Valid {
			return errors.New("boom")
		}
		return nil
	}
	if err := Reconverge(e, rstore.Verdict{Code: rstore.Valid, Gen: 3}); err == nil {
		t.Fatal("want error")
	}
	if strings.Join(seen, ",") != "valid:,f5:internal" {
		t.Fatalf("keys %v", seen)
	}
	if got := readf(t, filepath.Join(rd, "verdict")); got != "v1 "+bid+" f5 internal\n" {
		t.Fatalf("verdict [%q]", got)
	}
	if got := readf(t, filepath.Join(rd, "converged")); got != bid+"\n" {
		t.Fatalf("converged [%q]", got)
	}
}

// Readers (§12): missing, other boot, malformed, symlink → f5.
func TestReadVerdict(t *testing.T) {
	rd := rundir(t)
	p := filepath.Join(rd, "verdict")
	cases := []struct {
		body, code, reason string
	}{
		{"v1 " + bid + " valid\n", "valid", ""},
		{"v1 " + bid + " f1\n", "f1", ""},
		{"v1 " + bid + " f7\n", "f7", ""},
		{"v1 " + bid + " factory-pending\n", "factory-pending", ""},
		{"v1 " + bid + " f5 too-new\n", "f5", "too-new"},
		{"v1 other-boot valid\n", "f5", ReasonStale},
		{"v2 " + bid + " valid\n", "f5", ReasonMalformed},
		{"v1 " + bid + " open\n", "f5", ReasonMalformed},
		{"v1 " + bid + " valid extra\n", "f5", ReasonMalformed},
		{"v1 " + bid + " f5\n", "f5", ReasonMalformed},
		{"v1 " + bid + " valid", "f5", ReasonMalformed}, // no newline = torn write
		{"v1 " + bid + " valid\nv1 " + bid + " valid\n", "f5", ReasonMalformed},
		{"", "f5", ReasonMalformed},
	}
	for _, c := range cases {
		if err := os.WriteFile(p, []byte(c.body), 0o600); err != nil {
			t.Fatal(err)
		}
		code, reason := ReadVerdict(rd, bid)
		if code != c.code || reason != c.reason {
			t.Errorf("%q: got %s %s, want %s %s", c.body, code, reason, c.code, c.reason)
		}
	}
	os.Remove(p)
	if code, reason := ReadVerdict(rd, bid); code != "f5" || reason != ReasonMissing {
		t.Errorf("missing: got %s %s", code, reason)
	}
	other := filepath.Join(t.TempDir(), "v")
	os.WriteFile(other, []byte("v1 "+bid+" valid\n"), 0o600)
	os.Symlink(other, p)
	if code, _ := ReadVerdict(rd, bid); code != "f5" {
		t.Errorf("symlinked verdict accepted")
	}
}

// The stage-1 child protocol: what the child prints, the parent parses; anything else is an error (→ f5 internal).
func TestChildLineRoundTrip(t *testing.T) {
	for _, v := range []rstore.Verdict{
		{Code: rstore.Valid, Gen: 9, ResumeT16: true},
		{Code: rstore.FactoryPending, LastGen: 3},
		{Code: rstore.FactoryPending, LastGen: 3, ResetPending: true},
		{Code: rstore.F7, ResumeT16: true},
		{Code: rstore.F5, Reason: rstore.ReasonIdentityLost},
	} {
		got, err := ParseChildLine(FormatChildLine(v))
		if err != nil || got != v {
			t.Errorf("%+v → %+v %v", v, got, err)
		}
	}
	for _, bad := range []string{"", "valid", "valid - 1 0 2\n", "bogus - 0 0 0\n", "valid - x 0 0\n",
		"f5 - 0 0 0\n", "valid broken 0 0 0\n", "valid - 1 0 0\nmore\n", "valid - 1 0 0"} {
		if _, err := ParseChildLine(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

// runChild drives the real binary protocol: the test binary plays the child (helper-process pattern).
func TestRunChild(t *testing.T) {
	cases := map[string]bool{"good": true, "crash": false, "good-then-crash": false, "garbage": false, "hang": false}
	for mode, ok := range cases {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
			defer cancel()
			cmd := func(ctx context.Context, root string) *exec.Cmd {
				x := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestHelperChild$", "--", root)
				x.Env = append(os.Environ(), "CONVERGE_CHILD="+mode)
				return x
			}
			start := time.Now()
			v, err := runChild(ctx, cmd, "/nonexistent")
			if ok != (err == nil) {
				t.Fatalf("got %+v %v", v, err)
			}
			if ok && (v.Code != rstore.Valid || v.Gen != 5) {
				t.Fatalf("got %+v", v)
			}
			if time.Since(start) > 3*time.Second {
				t.Fatalf("runChild did not stop at the deadline")
			}
		})
	}
}

func TestHelperChild(t *testing.T) {
	switch os.Getenv("CONVERGE_CHILD") {
	case "":
		return
	case "good":
		fmt.Print(FormatChildLine(rstore.Verdict{Code: rstore.Valid, Gen: 5}))
	case "crash":
		os.Exit(2)
	case "good-then-crash": // a well-formed line does not excuse a failed exit
		fmt.Print(FormatChildLine(rstore.Verdict{Code: rstore.Valid, Gen: 5}))
		os.Exit(3)
	case "garbage":
		fmt.Print("valid\n")
	case "hang":
		time.Sleep(10 * time.Second)
	}
	os.Exit(0)
}

// Security re-review r3 (#455 B MINOR-5): when the lock-down itself fails (the same cause as the failed valid apply,
// e.g. ENOSPC), uci may still hold the wireless a valid batch committed — Services is told (keysOK=false) so the
// wireless goes down instead of being reloaded. A lock-down that worked says keysOK=true.
func TestServicesToldWhenLockDownFails(t *testing.T) {
	rd, r := rundir(t), &rec{}
	var seen []string
	e := env(t, rd, r, fixed(rstore.Verdict{Code: rstore.FactoryPending}))
	e.Services = func(v rstore.Verdict, ok bool) { seen = append(seen, fmt.Sprintf("%s:%s:%v", v.Code, v.Reason, ok)) }
	e.Keys = func(rstore.Verdict) error { return errors.New("enospc") }
	Reconverge(e, rstore.Verdict{Code: rstore.Valid})
	Retry(e)
	e.Keys = func(v rstore.Verdict) error {
		if v.Code == rstore.Valid {
			return errors.New("files")
		}
		return nil
	}
	Reconverge(e, rstore.Verdict{Code: rstore.Valid})
	if got := strings.Join(seen, ","); got != "f5:internal:false,f5:internal:false,f5:internal:true" {
		t.Fatalf("services saw %s", got)
	}
}

// Security re-review r3 (#455 A m4): a mount point left by an unmount that failed means an earlier stage 1 still holds
// p5; the retry does not mount and start another child on top of it (they would pile up every round).
func TestNoSecondMountWhileOneIsLeft(t *testing.T) {
	rd, r := rundir(t), &rec{}
	e := env(t, rd, r, fixed(rstore.Verdict{Code: rstore.FactoryPending}))
	if err := os.Mkdir(filepath.Join(rd, "p5.left"), 0o700); err != nil {
		t.Fatal(err)
	}
	v, _ := Retry(e)
	for _, c := range r.calls {
		if c == "mount" {
			t.Fatalf("mounted again over a left mount point: %v", r.calls)
		}
	}
	if v.Code != rstore.F5 || v.Reason != ReasonInternal {
		t.Fatalf("verdict %s %s, want f5 internal (retried)", v.Code, v.Reason)
	}
}

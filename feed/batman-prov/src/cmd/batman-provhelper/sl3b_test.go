package main

// Found on 47ee (build 48, SL-3 S3):
//   - the claim's ok condition counted ttyd, which the gate allows and rc.d enables but whose uci says enable=0 (procd
//     has no instance): the report was failed(services) on a healthy boot. A service counts only when procd has an
//     instance of it; then every instance must run. An answer that cannot be parsed is not ok (fail closed).
//   - unmounting p5 right after reading R failed once with EBUSY (transient: a moment later it unmounted), leaving p5
//     mounted read-only; the read-write mount of the report then failed. The release retries, then detaches lazily;
//     a mount left from an earlier failed release is cleared before the next mount.
// Written before the code.

import (
	"errors"
	"syscall"
	"testing"
	"time"
)

func TestProcdRunning(t *testing.T) {
	for _, c := range []struct {
		name, js        string
		configured, run bool
	}{
		{"no instance (uci enable=0)", `{"ttyd": {}}`, false, false},
		{"not known to procd", `{}`, false, false},
		{"running", `{"dropbear": {"instances": {"instance1": {"running": true, "pid": 9}}}}`, true, true},
		{"one of two down", `{"uhttpd": {"instances": {"a": {"running": true}, "b": {"running": false}}}}`, true, false},
		{"garbage", `not json`, true, false},
	} {
		svc := map[string]string{"no instance (uci enable=0)": "ttyd", "not known to procd": "x", "running": "dropbear",
			"one of two down": "uhttpd", "garbage": "y"}[c.name]
		cf, run := procdRunning([]byte(c.js), svc)
		if cf != c.configured || run != c.run {
			t.Errorf("%s: configured %v running %v", c.name, cf, run)
		}
	}
}

type fakeMnt struct {
	busy     int // unmounts that fail with EBUSY before one succeeds (-1: always)
	mounted  bool
	detached bool
	mounts   int
}

func (f *fakeMnt) mount(rw bool) error {
	if f.mounted {
		return syscall.EBUSY
	}
	f.mounted = true
	f.mounts++
	return nil
}

func (f *fakeMnt) unmount(flags int) error {
	if flags&syscall.MNT_DETACH != 0 {
		f.detached, f.mounted = true, false
		return nil
	}
	if f.busy != 0 {
		if f.busy > 0 {
			f.busy--
		}
		return syscall.EBUSY
	}
	f.mounted = false
	return nil
}

func newTestMount(f *fakeMnt) *p5Mount {
	return &p5Mount{dir: "x", log: func(string, ...any) {}, sleep: func(time.Duration) {},
		doMount: func(dir string, rw bool) error { return f.mount(rw) }, doUnmount: func(dir string, fl int) error { return f.unmount(fl) }}
}

func TestP5MountBusyRelease(t *testing.T) {
	// transient: two EBUSY, then it unmounts; the next read-write mount works
	f := &fakeMnt{busy: 2}
	m := newTestMount(f)
	un, err := m.mount(false)
	if err != nil {
		t.Fatal(err)
	}
	un()
	if f.mounted || f.detached {
		t.Fatalf("mounted %v detached %v", f.mounted, f.detached)
	}
	un, err = m.mount(true)
	if err != nil {
		t.Fatalf("read-write after a busy release: %v", err)
	}
	un()
	// always busy: detached lazily, and the next mount still works
	f = &fakeMnt{busy: -1}
	m = newTestMount(f)
	un, _ = m.mount(false)
	un()
	if !f.detached || f.mounted {
		t.Fatalf("not detached: %+v", f)
	}
	if _, err := m.mount(true); err != nil {
		t.Fatalf("mount after a detach: %v", err)
	}
	// a release that failed completely leaves the mount: cleared before the next one
	f = &fakeMnt{busy: -1}
	m = newTestMount(f)
	m.doUnmount = func(string, int) error { return errors.New("EINVAL") }
	un, _ = m.mount(false)
	un()
	m.doUnmount = func(d string, fl int) error { f.busy = 0; return f.unmount(fl) }
	if _, err := m.mount(true); err != nil || f.mounts != 2 {
		t.Fatalf("stale mount not cleared: %v (mounts %d)", err, f.mounts)
	}
}

// Found on 47ee (build 51, SL-3 S4): another reader holding p5 read-only for a moment (the v1 boot reconciliation's
// `batman-config-save` ro,noload mount at ~22 s; batman-slot during an OTA) makes the kernel refuse a read-write mount
// with EBUSY ("would change RO state"): a settings report went to storage-ro on a healthy boot, an ssh key addition
// got EStorage. A busy mount is retried for a few seconds; a p5 that really cannot be written (EROFS, EACCES) fails at
// once; a mount still busy after the retries fails (C5 / C3 as before).
func TestP5MountBusyMount(t *testing.T) {
	for _, c := range []struct {
		name  string
		errs  []error // doMount results in order, then nil
		ok    bool
		calls int
	}{
		{"a reader for a moment", []error{syscall.EBUSY, syscall.EBUSY, syscall.EBUSY}, true, 4},
		{"really read-only", []error{syscall.EROFS}, false, 1},
		{"write-protected", []error{syscall.EACCES}, false, 1},
		{"busy for good", nil, false, mountTries},
	} {
		calls := 0
		errs := append([]error(nil), c.errs...)
		m := &p5Mount{dir: t.TempDir() + "/p5w", log: func(string, ...any) {}, sleep: func(time.Duration) {},
			doMount: func(string, bool) error {
				calls++
				if c.name == "busy for good" {
					return syscall.EBUSY
				}
				if len(errs) > 0 {
					e := errs[0]
					errs = errs[1:]
					return e
				}
				return nil
			},
			doUnmount: func(string, int) error { return nil }}
		un, err := m.mount(true)
		if (err == nil) != c.ok || calls != c.calls {
			t.Errorf("%s: err %v calls %d (want ok %v, %d calls)", c.name, err, calls, c.ok, c.calls)
		}
		if err == nil {
			un()
		}
	}
}

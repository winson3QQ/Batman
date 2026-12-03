package main

// S8 (docs/design/255-s8-carried.md §3; trace §10) — N79, the generator's half: one key per type from the image's
// dropbearkey, checked with `-y -f`; all or none; nothing left in RUNDIR; the log has the fingerprint, never the key.
// The stub answers in dropbearkey's format (node 02, 2026-12-02: `-t <type> -f <file>` writes the key file 0600 and
// prints "Public key portion is:" / the public line / "Fingerprint: SHA256:..."; `-y -f <file>` prints the same three
// lines, rc 0; an unknown type or an unreadable file is rc 1).

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const stubKey = `#!/bin/sh
# a stand-in for dropbearkey; control files beside it (the helper runs it with a clean environment)
me=$0
echo "$*" >> "$me.calls"
case "$1" in
-t)
	[ -f "$me.fail-$2" ] && { echo "Unknown key type" >&2; exit 1; }
	[ -f "$me.slow" ] && sleep 5
	printf 'PRIVATE-%s-0123456789abcdef' "$2" > "$4"
	chmod 600 "$4"
	echo "Generating 256 bit $2 key, this may take a while..."
	echo "Public key portion is:"
	echo "ssh-$2 AAAAC3NzaC1lZDI1NTE5AAAAIStub root@node"
	echo "Fingerprint: SHA256:stub-$2-fingerprint"
	;;
-y)
	[ -f "$me.badverify" ] && exit 1
	[ -s "$3" ] || exit 1
	echo "Public key portion is:"
	echo "ssh-x AAAAC3NzaC1lZDI1NTE5AAAAIStub root@node"
	echo "Fingerprint: SHA256:stub-fingerprint"
	;;
*) exit 2 ;;
esac
`

func stubGen(t *testing.T) (hostKeyGen, string, *[]string) {
	t.Helper()
	dir := t.TempDir()
	bin := filepath.Join(dir, "dropbearkey")
	if err := os.WriteFile(bin, []byte(stubKey), 0o700); err != nil {
		t.Fatal(err)
	}
	run := t.TempDir()
	var lines []string
	g := hostKeyGen{bin: bin, rundir: run, types: []string{"ed25519", "rsa"}, timeout: 3 * time.Second,
		log: func(f string, a ...any) {
			parts := []string{f}
			for _, x := range a {
				if s, ok := x.(string); ok {
					parts = append(parts, s)
				}
			}
			lines = append(lines, strings.Join(parts, " "))
		}}
	return g, run, &lines
}

func left(t *testing.T, run string) []string {
	t.Helper()
	m, _ := filepath.Glob(filepath.Join(run, "*"))
	return m
}

func TestS8HostKeysGenerated(t *testing.T) {
	g, run, lines := stubGen(t)
	keys, err := g.generate()
	if err != nil {
		t.Fatal(err)
	}
	if len(keys) != 2 || keys[0].Name != "dropbear_ed25519_host_key" || keys[1].Name != "dropbear_rsa_host_key" ||
		string(keys[0].Data) != "PRIVATE-ed25519-0123456789abcdef" || string(keys[1].Data) != "PRIVATE-rsa-0123456789abcdef" {
		t.Fatalf("keys %+v", keys)
	}
	if l := left(t, run); len(l) != 0 {
		t.Fatalf("left in RUNDIR: %v", l)
	}
	calls, _ := os.ReadFile(g.bin + ".calls")
	c := strings.Split(strings.TrimSpace(string(calls)), "\n")
	if len(c) != 4 || !strings.HasPrefix(c[0], "-t ed25519 -f ") || !strings.HasPrefix(c[1], "-y -f ") ||
		!strings.HasPrefix(c[2], "-t rsa -f ") || !strings.HasPrefix(c[3], "-y -f ") {
		t.Fatalf("calls %q", c)
	}
	// the key file was made in a directory of RUNDIR, never a world-writable one
	if p := strings.TrimPrefix(c[0], "-t ed25519 -f "); filepath.Dir(filepath.Dir(p)) != run || !strings.HasPrefix(filepath.Base(filepath.Dir(p)), hostKeyTmp) {
		t.Fatalf("key made at %s", p)
	}
	log := strings.Join(*lines, "\n")
	if !strings.Contains(log, "SHA256:stub-fingerprint") || !strings.Contains(log, "ed25519") || !strings.Contains(log, "rsa") {
		t.Fatalf("log %q", log)
	}
	for _, k := range keys {
		if bytes.Contains([]byte(log), k.Data) || strings.Contains(log, "PRIVATE") {
			t.Fatal("a private key is in the log")
		}
	}
}

// All or none: a type that fails, a key that does not verify, a generator that hangs — an error, no key, nothing
// left behind.
func TestS8HostKeysAllOrNone(t *testing.T) {
	for name, ctl := range map[string]string{"second type fails": ".fail-rsa", "first type fails": ".fail-ed25519",
		"does not verify": ".badverify", "hangs": ".slow"} {
		g, run, lines := stubGen(t)
		if ctl == ".slow" {
			g.timeout = 300 * time.Millisecond
		}
		os.WriteFile(g.bin+ctl, nil, 0o600)
		keys, err := g.generate()
		if err == nil || keys != nil {
			t.Errorf("%s: keys %v err %v", name, keys, err)
		}
		if l := left(t, run); len(l) != 0 {
			t.Errorf("%s: left in RUNDIR: %v", name, l)
		}
		if err != nil && strings.Contains(err.Error(), "PRIVATE") {
			t.Errorf("%s: the error carries key bytes", name)
		}
		if strings.Contains(strings.Join(*lines, "\n"), "PRIVATE") {
			t.Errorf("%s: key bytes in the log", name)
		}
	}
	// the program is missing (an image without dropbearkey): an error, not a claim without keys
	g, _, _ := stubGen(t)
	g.bin = filepath.Join(t.TempDir(), "nothing-here")
	if keys, err := g.generate(); err == nil || keys != nil {
		t.Fatalf("no dropbearkey: keys %v err %v", keys, err)
	}
	// RUNDIR not writable: an error
	g, _, _ = stubGen(t)
	g.rundir = filepath.Join(t.TempDir(), "missing")
	if _, err := g.generate(); err == nil {
		t.Fatal("generated without a RUNDIR")
	}
}

// A key file that is not a plain small file (the generator misbehaved) is refused.
func TestS8HostKeysRefusesOddKeyFile(t *testing.T) {
	g, _, _ := stubGen(t)
	big := strings.Replace(stubKey, `printf 'PRIVATE-%s-0123456789abcdef' "$2" > "$4"`, `head -c 9000 /dev/zero > "$4"`, 1)
	os.WriteFile(g.bin, []byte(big), 0o700)
	if keys, err := g.generate(); err == nil || keys != nil {
		t.Fatalf("a 9000-byte key file was taken: %v", err)
	}
	empty := strings.Replace(stubKey, `printf 'PRIVATE-%s-0123456789abcdef' "$2" > "$4"`, `: > "$4"`, 1)
	empty = strings.Replace(empty, `[ -s "$3" ] || exit 1`, `:`, 1)
	os.WriteFile(g.bin, []byte(empty), 0o700)
	if keys, err := g.generate(); err == nil || keys != nil {
		t.Fatalf("an empty key file was taken: %v", err)
	}
}

// A helper that died between making a key and removing its directory: the next start removes it.
func TestS8HostKeysCleanLeftOver(t *testing.T) {
	run := t.TempDir()
	old := filepath.Join(run, hostKeyTmp+"123456")
	os.MkdirAll(old, 0o700)
	os.WriteFile(filepath.Join(old, "dropbear_rsa_host_key"), []byte("PRIVATE"), 0o600)
	keep := filepath.Join(run, "maint")
	os.WriteFile(keep, []byte("x"), 0o600)
	stray := filepath.Join(run, hostKeyTmp+"file") // not a directory: not ours
	os.WriteFile(stray, []byte("x"), 0o600)
	var n int
	cleanHostKeyTmp(run, func(string, ...any) { n++ })
	if _, err := os.Lstat(old); err == nil {
		t.Fatal("the left-over key directory is still there")
	}
	for _, p := range []string{keep, stray} {
		if _, err := os.Lstat(p); err != nil {
			t.Fatalf("%s was removed", p)
		}
	}
	if n != 1 {
		t.Fatalf("%d log lines", n)
	}
}

func TestS8FingerprintLine(t *testing.T) {
	out := "Public key portion is:\nssh-ed25519 AAAA root@x\nFingerprint: SHA256:WJtHcQwQfrK2lwgRtLxGTsJFWhEWiCpdurf3tA+Bb9w\n"
	if f := fingerprintOf([]byte(out)); f != "SHA256:WJtHcQwQfrK2lwgRtLxGTsJFWhEWiCpdurf3tA+Bb9w" {
		t.Fatalf("%q", f)
	}
	if f := fingerprintOf([]byte("nothing\n")); f != "(no fingerprint line)" {
		t.Fatalf("%q", f)
	}
}

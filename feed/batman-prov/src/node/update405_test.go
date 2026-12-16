//go:build test405

package node

// #405 design v3 §2.3 (the new payload format), §6a / §8 (BootConfigSectionsOK), trace docs/design/405-trace.md rows
// P1, P3, C12, C15, D4. Written before the code; the interface was shown to the #255 session (owner of node/) on
// 2026-12-13 before writing (no objection). Run only through tests/405/go-units-405.sh (-tags test405).
//
//   G1 parseSums: exactly boot.img, boot.sig, root.squashfs, each once; nothing else.
//   G2 the worker's payload walk: SHA256SUMS, metadata, boot.img (exactly 48 MiB), boot.sig (1..4096 bytes),
//      root.squashfs; boot.img + boot.sig <= key 9; both handed to batman-slot write at the top of the work dir.
//      Every refusal happens before begin_write (no SlotWrite call) with status reason 11.
//   G3 BootConfigSectionsOK: a slot whose bootcfg is the key-8 constant needs no [pi4] body; other slots keep
//      today's rule; a slot whose outer does not mount (64 zeros) fails.
//   G4 update.check with key 8 = [the constant]: allowed when the target reports it, reason 5 otherwise (guard).

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"batman-prov/cbor"
	"batman-prov/release"
)

const (
	img405  = 48 << 20 // boot.img, exactly
	sigMax  = 4096
	key8Cfg = "boot_ramdisk=1\n" // the outer config.txt; key 8 lists sha256 of it (computed: a literal hash trips gitleaks)
)

func key8Hex() string { h := sha256.Sum256([]byte(key8Cfg)); return hex.EncodeToString(h[:]) }

// ---- G1 ----------------------------------------------------------------------------------------------------

func TestParseSums405(t *testing.T) {
	h := func(c byte) string { return strings.Repeat(string(c), 64) }
	line := func(c byte, n string) string { return h(c) + "  " + n + "\n" }
	good := line('a', "boot.img") + line('b', "boot.sig") + line('c', "root.squashfs")
	cases := []struct {
		name string
		in   string
		ok   bool
	}{
		{"the three names", good, true},
		{"the three names, another order", line('c', "root.squashfs") + line('a', "boot.img") + line('b', "boot.sig"), true},
		{"old format boot/ names", line('a', "boot/kernel8.img") + line('c', "root.squashfs"), false},
		{"old name next to the new ones", good + line('d', "boot/kernel8.img"), false},
		{"a fourth name", good + line('d', "extra.txt"), false},
		{"boot.sig missing", line('a', "boot.img") + line('c', "root.squashfs"), false},
		{"boot.img missing", line('b', "boot.sig") + line('c', "root.squashfs"), false},
		{"root.squashfs missing", line('a', "boot.img") + line('b', "boot.sig"), false},
		{"case variant BOOT.IMG", line('a', "BOOT.IMG") + line('b', "boot.sig") + line('c', "root.squashfs"), false},
		{"boot.img twice", good + line('d', "boot.img"), false},
		{"path boot/boot.img", line('a', "boot/boot.img") + line('b', "boot.sig") + line('c', "root.squashfs"), false},
	}
	// a refusal counts only when the valid list is accepted in the same run (main refuses every new name)
	if _, ok := parseSums([]byte(good)); !ok {
		t.Fatal("precondition: the valid three-name list is refused, so no refusal case below means anything")
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m, ok := parseSums([]byte(tc.in))
			if ok != tc.ok {
				t.Fatalf("ok=%v (map %v), want %v", ok, m, tc.ok)
			}
			if ok && (m["boot.img"] != h('a') || m["boot.sig"] != h('b') || m["root.squashfs"] != h('c')) {
				t.Fatalf("map %v", m)
			}
		})
	}
}

// ---- G2 ----------------------------------------------------------------------------------------------------

// dirFS records what the work dir holds when batman-slot write is called (fakeFS records only dir/boot).
type dirFS struct {
	*fakeFS
	seen []string
	imgN int64
	sigN int64
}

func (d *dirFS) SlotWrite(cancel <-chan struct{}, dir string, r io.Reader) (int, string) {
	filepath.Walk(dir, func(p string, fi os.FileInfo, _ error) error {
		if fi != nil && p != dir {
			rel, _ := filepath.Rel(dir, p)
			d.seen = append(d.seen, rel)
			switch rel {
			case "boot.img":
				d.imgN = fi.Size()
			case "boot.sig":
				d.sigN = fi.Size()
			}
		}
		return nil
	})
	sort.Strings(d.seen)
	return d.fakeFS.SlotWrite(cancel, dir, r)
}

func payload405() *payload {
	return &payload{members: []member{
		{name: "boot.img", data: bytes.Repeat([]byte{0x5a}, img405)},
		{name: "boot.sig", data: bytes.Repeat([]byte("s"), 512)},
		{name: "root.squashfs", data: append([]byte("hsqs"), bytes.Repeat([]byte{7}, 5000)...)},
	}}
}

// newWorkRig405 is newWorkRig with key 9 = boot.img + boot.sig (+ delta) and the dir-recording slot writer.
func newWorkRig405(t *testing.T, p *payload, key9Delta int64) (*workRig, *dirFS) {
	t.Helper()
	n, f, clk := updRig(t)
	d := t.TempDir()
	fs := &fakeFS{bulk: filepath.Join(d, "bulk"), wd: filepath.Join(d, "run", "update"), p6: filepath.Join(d, "p6"), p6ok: true,
		aclog: filepath.Join(d, "autocommit.log"), upd: f}
	os.MkdirAll(fs.bulk, 0o700)
	os.MkdirAll(filepath.Dir(fs.wd), 0o700)
	os.MkdirAll(fs.p6, 0o700)
	dfs := &dirFS{fakeFS: fs}
	n.SetUpdateSource(f, dfs)
	retryWait = 10 * time.Millisecond
	if p.meta == nil {
		var root []byte
		for _, m := range p.members {
			if m.name == "root.squashfs" {
				root = m.data
			}
		}
		p.meta = []byte(fmt.Sprintf("board=ekh-bcm2711\nrelease=%s\nsize=%d\nformat=2\n", testRel, len(root)))
	}
	tgz, sums, _ := p.build(t)
	var bt int64
	for _, m := range p.members {
		if m.name == "boot.img" || m.name == "boot.sig" {
			bt += int64(len(m.data))
		}
	}
	bt += key9Delta
	mf := signedManifest(t, uint64(len(tgz)), sums, uint64(bt))
	sh := sha256.Sum256(sums)
	return &workRig{n: n, f: f, fs: fs, clk: clk, owner: vPub(vKey("owner-1")), tgz: tgz, mf: mf, sumSha: sh[:]}, dfs
}

func TestUpdateWorker405Accepts(t *testing.T) { worker405Accepts(t) }

// worker405Accepts is also the precondition of the refusals: a refusal counts only when the valid payload is written.
func worker405Accepts(t *testing.T) {
	t.Helper()
	w, d := newWorkRig405(t, payload405(), 0)
	w.checkAndUpload(t)
	if _, e := w.prepare(t); e != nil {
		t.Fatal(e)
	}
	w.waitWorker(t)
	if len(w.fs.writes) != 1 || !bytes.Equal(w.fs.writes[0], payload405().members[2].data) {
		t.Fatalf("slot write: %d writes (want exactly the rootfs once); status %v", len(w.fs.writes), phaseStr(t, w))
	}
	if got := strings.Join(d.seen, ","); got != "SHA256SUMS,boot.img,boot.sig,metadata" {
		t.Fatalf("work dir handed to batman-slot write: [%s] (want SHA256SUMS,boot.img,boot.sig,metadata, no boot/)", got)
	}
	if d.imgN != img405 || d.sigN != 512 {
		t.Fatalf("boot.img %d bytes, boot.sig %d bytes", d.imgN, d.sigN)
	}
	if ph, _ := phaseOf(t, w.n); ph != 3 {
		t.Fatalf("written: phase %d (want 3)", ph)
	}
}

func TestUpdateWorker405Refusals(t *testing.T) {
	cases := []struct {
		name  string
		mod   func(p *payload)
		delta int64
	}{
		{"boot.img 48 MiB - 1", func(p *payload) { p.members[0].data = p.members[0].data[:img405-1] }, 0},
		{"boot.img 48 MiB + 1", func(p *payload) { p.members[0].data = append(p.members[0].data, 0) }, 0},
		{"boot.sig empty", func(p *payload) { p.members[1].data = nil }, 0},
		{"boot.sig 4097 bytes", func(p *payload) { p.members[1].data = bytes.Repeat([]byte("s"), sigMax+1) }, 0},
		{"old boot/kernel8.img member listed", func(p *payload) {
			p.members = append([]member{{name: "boot/kernel8.img", data: []byte("k")}}, p.members...)
		}, 1},
		{"boot.img as a symlink", func(p *payload) {
			p.members[0] = member{name: "boot.img", typ: '2'} // tar.TypeSymlink
		}, 0},
		{"key 9 one byte short", func(*payload) {}, -1},
		{"boot.img missing", func(p *payload) { p.members = p.members[1:] }, 0},
	}
	if !t.Run("precondition: the valid payload is written", worker405Accepts) {
		t.Fatal("the valid payload is not written, so no refusal case below means anything")
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := payload405()
			tc.mod(p)
			w, _ := newWorkRig405(t, p, tc.delta)
			w.checkAndUpload(t)
			if _, e := w.prepare(t); e != nil {
				t.Fatalf("prepare %v", e)
			}
			w.waitWorker(t)
			if len(w.fs.writes) != 0 {
				t.Fatalf("a slot was written (the first pass must refuse before begin_write)")
			}
			if ph, r := phaseOf(t, w.n); ph != 0 || r != release.ReasonBad {
				t.Fatalf("status %d / %d (want 0 + 11)", ph, r)
			}
		})
	}
}

func phaseStr(t *testing.T, w *workRig) string {
	ph, r := phaseOf(t, w.n)
	return fmt.Sprintf("phase %d reason %d", ph, r)
}

// ---- G3 ----------------------------------------------------------------------------------------------------

func bootinfo405(bad bool, bootcfg, body string) string {
	b := "0"
	if bad {
		b = "1"
	}
	return "verified=-\nbad=" + b + "\nbootcfg=" + bootcfg + "\n--\n" + body
}

func TestBootConfigSectionsOK405(t *testing.T) {
	k8 := key8Hex()
	old := strings.Repeat("c", 64)
	zeros := strings.Repeat("0", 64)
	sect := "[pi4]\ndtoverlay=miniuart-bt\ncore_freq_min=500\n"
	cases := []struct {
		name string
		a, b string
		want bool
	}{
		{"both new format, no body", bootinfo405(false, k8, ""), bootinfo405(false, k8, ""), true},
		{"new format, other slot disabled (bad=1, bootcfg unchanged)", bootinfo405(false, k8, ""), bootinfo405(true, k8, ""), true},
		{"new format, other outer does not mount (64 zeros)", bootinfo405(false, k8, ""), bootinfo405(true, zeros, ""), false},
		{"old format, both sections (today)", bootinfo405(false, old, sect), bootinfo405(false, old, sect), true},
		{"old format, a section missing (today)", bootinfo405(false, old, sect), bootinfo405(false, old, "[pi4]\n"), false},
		{"old bootcfg without a body", bootinfo405(false, old, ""), bootinfo405(false, old, ""), false},
	}
	for i, tc := range cases {
		if !t.Run(tc.name, func(t *testing.T) {
			n, f, _ := updRig(t)
			f.onSlot = func(string) {
				switch f.calls[len(f.calls)-1] {
				case "bootinfo A":
					f.out["bootinfo"] = tc.a
				case "bootinfo B":
					f.out["bootinfo"] = tc.b
				}
			}
			if got := n.BootConfigSectionsOK(); got != tc.want {
				t.Fatalf("BootConfigSectionsOK() = %v, want %v (calls %v)", got, tc.want, f.calls)
			}
		}) && i == 0 {
			// the "false" cases count only when a new-format slot pair passes (main fails every new-format slot)
			t.Fatal("the new-format pair does not pass, so the cases below mean nothing")
		}
	}
}

// ---- G4 ----------------------------------------------------------------------------------------------------

// manifestKey8 is signedManifest with key 8 = the listed bootcfg hashes.
func manifestKey8(t *testing.T, key8 ...string) []byte {
	t.Helper()
	sums := []byte(strings.Repeat("a", 64) + "  root.squashfs\n")
	sh := sha256.Sum256(sums)
	var l []any
	for _, h := range key8 {
		b, _ := hex.DecodeString(h)
		l = append(l, b)
	}
	k := vKey("release-key-K_test")
	s := cbor.M(1, testRel, 2, "ekh-bcm2711", 3, uint64(1000), 4, sh[:], 8, l, 9, uint64(img405+512))
	e := vSign1(t, vKey("release-root-T"), cbor.M(1, vPub(k), 2, uint64(2)), release.CTRelKey, release.LabelRelKey)
	sb := vSign1(t, k, s, release.CTRelease, release.LabelRelease)
	pair, _ := cbor.Encode([]any{e, sb})
	m, _ := cbor.Encode(cbor.M(1, testRel, 2, "ekh-bcm2711", 3, uint64(1000), 4, sh[:], 5, pair))
	return m
}

func TestUpdateCheckKey8_405(t *testing.T) {
	for _, tc := range []struct {
		name    string
		bootcfg string
		ok      bool
		reason  uint64
	}{
		{"target reports the constant", key8Hex(), true, 0},
		{"target is old format", strings.Repeat("c", 64), false, release.ReasonBootCfg},
		{"target outer does not mount", strings.Repeat("0", 64), false, release.ReasonBootCfg},
	} {
		t.Run(tc.name, func(t *testing.T) {
			n, f, clk := updRig(t)
			f.out["bootinfo"] = bootinfo405(false, tc.bootcfg, "")
			ok, reason, _, e := check(t, n, clk, manifestKey8(t, key8Hex()), "o1")
			if e != nil || ok != tc.ok || reason != tc.reason {
				t.Fatalf("ok=%v reason=%d err=%v, want ok=%v reason=%d", ok, reason, e, tc.ok, tc.reason)
			}
		})
	}
}

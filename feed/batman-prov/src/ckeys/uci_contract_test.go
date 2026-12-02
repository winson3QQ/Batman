package ckeys

import (
	"bufio"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// N43 (design §6.1, trace §8): RealUCI.Get against the real uci contract. testdata/uci-contract-golden.tsv is recorded
// from the image's own /sbin/uci under qemu (tests/sl2/uci-contract-golden.sh <rootfs>). uci prefixes every message
// with argv[0] as invoked (cli.c:686): "/sbin/uci: Entry not found" on the node, "uci: Entry not found" from a shell.
// The stub below replays a golden row and, like uci, prefixes stderr with its own argv[0] ($0) — the r4 BLOCKER was a
// stub that always printed "uci: " and so hid that the code only understood the shell spelling.

type goldenRow struct {
	argv0, args, stdout, stderr string
	rc                          int
}

func loadGolden(t *testing.T) []goldenRow {
	t.Helper()
	f, err := os.Open(filepath.Join("testdata", "uci-contract-golden.tsv"))
	if err != nil {
		t.Fatalf("golden: %v", err)
	}
	defer f.Close()
	var rows []goldenRow
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		l := sc.Text()
		if l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		c := strings.Split(l, "\t")
		if len(c) != 5 {
			t.Fatalf("golden line %q: %d fields", l, len(c))
		}
		rc, err := strconv.Atoi(c[2])
		if err != nil {
			t.Fatalf("golden rc %q", c[2])
		}
		rows = append(rows, goldenRow{argv0: c[0], args: c[1], rc: rc, stdout: c[3], stderr: c[4]})
	}
	if len(rows) == 0 {
		t.Fatal("golden is empty: nothing to check is a FAIL")
	}
	return rows
}

// stubFor writes an executable that answers exactly like the golden row, with argv[0] = its own path.
func stubFor(t *testing.T, r goldenRow) string {
	t.Helper()
	dir := t.TempDir()
	p := filepath.Join(dir, "uci")
	msg := strings.TrimPrefix(r.stderr, r.argv0) // ": Entry not found" / ": Parse error ..." / ""
	if r.stderr != "" && msg == r.stderr {
		t.Fatalf("golden stderr %q does not start with argv0 %q", r.stderr, r.argv0)
	}
	script := "#!/bin/sh\n"
	if r.stdout != "" {
		script += "printf '%s\\n' " + shq(r.stdout) + "\n"
	}
	if msg != "" {
		script += "printf '%s%s\\n' \"$0\" " + shq(msg) + " >&2\n"
	}
	script += "exit " + strconv.Itoa(r.rc) + "\n"
	must(t, os.WriteFile(p, []byte(script), 0o755))
	return p
}

func shq(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

func TestRealUCIGetMatchesGolden(t *testing.T) {
	for _, r := range loadGolden(t) {
		if !strings.HasPrefix(r.args, "get ") {
			continue
		}
		t.Run(r.argv0+" "+r.args, func(t *testing.T) {
			u := RealUCI{Bin: stubFor(t, r), Env: []string{"PATH=/usr/bin:/bin"}, Timeout: 5 * time.Second}
			v, ok, err := u.Get(strings.TrimPrefix(r.args, "get "))
			switch {
			case r.rc == 0:
				if err != nil || !ok || v != r.stdout {
					t.Fatalf("value row: got (%q,%v,%v), want (%q,true,nil)", v, ok, err, r.stdout)
				}
			case strings.HasSuffix(r.stderr, ": Entry not found"):
				if err != nil || ok {
					t.Fatalf("missing row (stderr %q): got ok=%v err=%v, want missing", r.stderr, ok, err)
				}
			default:
				if err == nil {
					t.Fatalf("error row (stderr %q): got ok=%v err=nil, want an error", r.stderr, ok)
				}
			}
		})
	}
}

// The node calls uci by its absolute path; the golden must cover that spelling, or this test proves nothing.
func TestGoldenCoversNodeInvocation(t *testing.T) {
	seen := false
	for _, r := range loadGolden(t) {
		if r.argv0 == "/sbin/uci" && strings.HasSuffix(r.stderr, ": Entry not found") {
			seen = true
		}
	}
	if !seen {
		t.Fatal("golden has no /sbin/uci 'Entry not found' row")
	}
}

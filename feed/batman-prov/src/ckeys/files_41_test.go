package ckeys

// Trace: #41 design v7 (docs/design/41-volatile-design-v7.md) §5, rows C4, C6, C7, O2, S2, TR1 of
// docs/design/41-trace.md — T41-1. ckeys manages one more top-level key of openmanetd's config.yml:
// dbFile: /tmp/run/openmanetd/db/openmanetd.db (the dedicated 16 MB tmpfs mounted by batman-omd-db at S88).
// Written before the code (owner rule: tests from the traceability table first).

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const dbFile41 = "dbFile: /tmp/run/openmanetd/db/openmanetd.db\n"

// C4 / S2: every input gives exactly one dbFile line with our path (viper reads keys case-insensitively, so any other
// spelling of the key must go), every unmanaged top-level entry stays, and the result is a fixed point.
func TestOMDBFile41(t *testing.T) {
	for name, cur := range map[string]string{
		"empty":          "",
		"rom":            omRom,
		"upstream path":  omRom + "dbFile: /etc/openmanetd/openmanetd.db\n",
		"quoted":         "dbFile: \"/overlay/x.db\"\n" + omRom,
		"other case":     omRom + "DBFILE: /etc/openmanetd/openmanetd.db\n",
		"camel variant":  "DbFile: /tmp/openmanetd.db\n" + omRom,
		"golden path":    omRom + "dbFile: /tmp/run/openmanetd.db\n", // depersonalise.sh:187 (golden images)
		"with comment":   omRom + "# moved by #104\ndbFile: /tmp/openmanetd.db # old\n",
		"already ours":   omRom + dbFile41,
		"no final eol":   "logLevel: info",
		"zero-byte file": "", // C6 ①: a write cut by power loss leaves 0 bytes
	} {
		got := string(omWith([]byte(cur)))
		if c := strings.Count(got, dbFile41); c != 1 {
			t.Errorf("%s: %d lines %q in:\n%s", name, c, dbFile41, got)
		}
		if c := strings.Count("\n"+strings.ToLower(got), "\ndbfile:"); c != 1 {
			t.Errorf("%s: %d top-level dbFile keys (any case) in:\n%s", name, c, got)
		}
		for _, old := range []string{"/etc/openmanetd/openmanetd.db", "/overlay/x.db", "/tmp/openmanetd.db", "/tmp/run/openmanetd.db\n"} {
			if strings.Contains(got, old) {
				t.Errorf("%s: an old database path survived (%s):\n%s", name, old, got)
			}
		}
		if strings.Contains(cur, "gnss:") && !strings.Contains(got, "gnss:\n  enable: true\n") {
			t.Errorf("%s: an unmanaged entry was dropped:\n%s", name, got)
		}
		if string(omWith([]byte(got))) != got {
			t.Errorf("%s: not a fixed point (a second converge would write again)", name)
		}
	}
}

// C6 ②: the file is broken only in a managed key (a cut write inside the dbFile line) → the managed block is written
// again whole, so the database goes back to the tmpfs at the next converge.
func TestOMDBFileBrokenManaged41(t *testing.T) {
	cur := omRom + "dbFile: \"/etc/openmanetd/openm" // cut in the middle of a quoted scalar
	got := string(omWith([]byte(cur)))
	if strings.Count(got, dbFile41) != 1 || strings.Contains(got, "/etc/openmanetd/openm") {
		t.Errorf("broken managed line not replaced:\n%s", got)
	}
}

// C7 (known limitation, design §5 ②): a line broken outside the managed keys is kept as it is — ckeys does not
// rewrite keys it does not own — so the file may stay unparseable for viper (upstream cmd/root.go:94 then uses
// defaults: the database goes back to the overlay until OTA or F6; the guard reports it). This test pins that
// limitation so a change to it is seen, and still requires our dbFile line to be present.
func TestOMDBFileBrokenUnmanaged41(t *testing.T) {
	broken := "gnss:\n  enable: [true\n" // an unclosed flow sequence inside an unmanaged key
	got := string(omWith([]byte(omRom + broken)))
	if !strings.Contains(got, broken) {
		t.Errorf("an unmanaged line was rewritten (ckeys does not own it):\n%s", got)
	}
	if strings.Count(got, dbFile41) != 1 {
		t.Errorf("dbFile missing:\n%s", got)
	}
}

// O2 / TR1: Apply puts dbFile back when something else changed it (settings API, Persist*, root by hand) and reports
// the file as drift; a second Apply writes nothing (equal → no write).
func TestApplyOMDBFileDrift41(t *testing.T) {
	f := tree(t)
	cfg := filepath.Join(f.Root, "etc/openmanetd/config.yml")
	must(t, os.WriteFile(cfg, []byte(omRom+"dbFile: /etc/openmanetd/openmanetd.db\n"), 0o600))
	ch, err := f.Apply(validD())
	if err != nil {
		t.Fatal(err)
	}
	if !contains(ch, "etc/openmanetd/config.yml") {
		t.Errorf("drift not reported: changed = %v", ch)
	}
	if om := rd(t, f, "etc/openmanetd/config.yml"); strings.Count(om, dbFile41) != 1 {
		t.Errorf("dbFile not put back:\n%s", om)
	}
	st1, err := os.Stat(cfg)
	if err != nil {
		t.Fatal(err)
	}
	ch, err = f.Apply(validD())
	if err != nil {
		t.Fatal(err)
	}
	if contains(ch, "etc/openmanetd/config.yml") {
		t.Errorf("second Apply rewrote config.yml: changed = %v", ch)
	}
	st2, err := os.Stat(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if !os.SameFile(st1, st2) {
		t.Errorf("second Apply replaced config.yml (equal content must not be written)")
	}
}

func contains(xs []string, x string) bool {
	for _, v := range xs {
		if v == x {
			return true
		}
	}
	return false
}

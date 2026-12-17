package converge

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"batman-prov/rstore"
)

// #255 H1 T12 (2026-12-17): at S11 the stage-1 child has no syslog (logd is S12), so the line T12 counts — "chip:
// identity read at try N" — goes to the child's stderr. The boot's ChildStage1 must hand that to the parent's log
// (converge.log and kmsg). Before the fix exec dropped it: Output() with Stderr unset reads nothing of it.
// The child here is a real process (a shell script) started by the real ChildStage1, with its empty environment.
func stage1Script(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "child")
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"+body), 0o700); err != nil {
		t.Fatal(err)
	}
	return p
}

type logRec struct{ lines []string }

func (r *logRec) log(f string, a ...any) { r.lines = append(r.lines, fmt.Sprintf(f, a...)) }

func TestChildStage1LogsStderr(t *testing.T) {
	good := FormatChildLine(rstore.Verdict{Code: rstore.Valid, Gen: 5})
	retry := "batman-provhelper: chip: identity read at try 3 (earlier: i2c: remote I/O error)"
	t.Run("valid, with the retry line", func(t *testing.T) {
		bin := stage1Script(t, fmt.Sprintf("echo '%s' >&2\nprintf '%s'\n", retry, strings.TrimSuffix(good, "\n")+`\n`))
		r := &logRec{}
		v, err := ChildStage1(bin, r.log)(context.Background(), "/nonexistent", "/nonexistent")
		if err != nil || v.Code != rstore.Valid || v.Gen != 5 {
			t.Fatalf("verdict %+v %v: stderr must not change how stdout is read", v, err)
		}
		if len(r.lines) != 1 || r.lines[0] != "stage1: "+retry {
			t.Fatalf("logged %q, want the child's stderr line", r.lines)
		}
	})
	t.Run("the child fails: its stderr is still logged", func(t *testing.T) {
		bin := stage1Script(t, "echo 'chip: no identity after 10 tries' >&2\nexit 2\n")
		r := &logRec{}
		if _, err := ChildStage1(bin, r.log)(context.Background(), "/x", "/x"); err == nil {
			t.Fatal("a failed child gave a verdict")
		}
		if len(r.lines) != 1 || r.lines[0] != "stage1: chip: no identity after 10 tries" {
			t.Fatalf("logged %q", r.lines)
		}
	})
	t.Run("a flood is cut and the cut is logged", func(t *testing.T) {
		bin := stage1Script(t, "i=0; while [ $i -lt 400 ]; do echo 'xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx' >&2; i=$((i+1)); done\n"+
			fmt.Sprintf("printf '%s'\n", strings.TrimSuffix(good, "\n")+`\n`))
		r := &logRec{}
		v, err := ChildStage1(bin, r.log)(context.Background(), "/x", "/x")
		if err != nil || v.Code != rstore.Valid {
			t.Fatalf("verdict %+v %v", v, err)
		}
		if len(r.lines) == 0 {
			t.Fatal("nothing logged")
		}
		n := 0
		for _, l := range r.lines[:len(r.lines)-1] {
			n += len(strings.TrimPrefix(l, "stage1: "))
		}
		if n > stage1ErrMax || r.lines[len(r.lines)-1] != fmt.Sprintf("stage1: stderr cut at %d bytes", stage1ErrMax) {
			t.Fatalf("kept %d bytes, last line %q", n, r.lines[len(r.lines)-1])
		}
	})
	t.Run("nil log: as before", func(t *testing.T) {
		bin := stage1Script(t, fmt.Sprintf("echo '%s' >&2\nprintf '%s'\n", retry, strings.TrimSuffix(good, "\n")+`\n`))
		if v, err := ChildStage1(bin, nil)(context.Background(), "/x", "/x"); err != nil || v.Code != rstore.Valid {
			t.Fatalf("verdict %+v %v", v, err)
		}
	})
}

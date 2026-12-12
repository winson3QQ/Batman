package converge

// #255 radio silence (255-silence-design-v3 §3.2, T-N2): the "closed on purpose" flag and the wireless seal.

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCloseRadioGate(t *testing.T) {
	d := t.TempDir()
	seal := filepath.Join(d, VerifiedFile)
	if err := os.WriteFile(seal, []byte("boot-1 abc\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := CloseRadioGate(d, "boot-1", "silence"); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(d, ClosedFile))
	if err != nil || string(b) != "boot-1 silence\n" {
		t.Fatalf("closed = %q (%v), want the reader's format \"<boot_id> <why>\"", b, err)
	}
	if fi, _ := os.Stat(filepath.Join(d, ClosedFile)); fi.Mode().Perm() != 0o600 {
		t.Fatalf("closed mode %v", fi.Mode().Perm())
	}
	if _, err := os.Stat(seal); !os.IsNotExist(err) {
		t.Fatalf("the seal is still there (%v): a radio setup would pass the gate", err)
	}
	// again, with no seal left: not an error
	if err := CloseRadioGate(d, "boot-1", "silence"); err != nil {
		t.Fatalf("second close: %v", err)
	}
	// a why that would break the reader's one-line format is refused, and nothing is written for it
	if err := CloseRadioGate(d, "boot-1", "a b\nc"); err == nil {
		t.Fatal("a why with a space / newline was accepted")
	}
	if err := ReopenRadioGate(d); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(d, ClosedFile)); !os.IsNotExist(err) {
		t.Fatal("closed is still there after the reopen")
	}
	if err := ReopenRadioGate(d); err != nil {
		t.Fatalf("reopen with nothing to remove: %v", err)
	}
}

// the seal cannot be dropped (here: it is a non-empty directory): the flag is written all the same and the error says so
func TestCloseRadioGateSealStuck(t *testing.T) {
	d := t.TempDir()
	os.MkdirAll(filepath.Join(d, VerifiedFile, "x"), 0o700)
	if err := CloseRadioGate(d, "boot-1", "silence"); err == nil {
		t.Fatal("no error for a seal that could not be dropped")
	}
	if _, err := os.Stat(filepath.Join(d, ClosedFile)); err != nil {
		t.Fatalf("closed not written: %v", err)
	}
}

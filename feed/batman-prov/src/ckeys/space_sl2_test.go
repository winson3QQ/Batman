package ckeys

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// SL-2 design §6.1 (r6 A M2): a uci commit on a full overlay can leave a 0-byte config; the batch is not run when the
// overlay has less than MinFree bytes free, or its free space cannot be read (fail closed). The read-back would catch
// a broken file afterwards; this keeps the file intact in the first place.
func TestRealUCIBatchRefusesFullOverlay(t *testing.T) {
	dir := t.TempDir()
	ran := filepath.Join(dir, "ran")
	stub := filepath.Join(dir, "uci")
	must(t, os.WriteFile(stub, []byte("#!/bin/sh\ntouch "+ran+"\n"), 0o755))
	for name, free := range map[string]func() (uint64, error){
		"too little": func() (uint64, error) { return 1024, nil },
		"unreadable": func() (uint64, error) { return 0, errors.New("statfs: EIO") },
	} {
		os.Remove(ran)
		u := RealUCI{Bin: stub, Env: []string{"PATH=/usr/bin:/bin"}, Timeout: 5 * time.Second, Free: free, MinFree: 256 << 10}
		if err := u.Batch("set x.y.z='1'\ncommit x\n"); err == nil {
			t.Errorf("%s: batch accepted", name)
		}
		if _, err := os.Stat(ran); err == nil {
			t.Errorf("%s: uci ran on a full overlay", name)
		}
	}
	os.Remove(ran)
	u := RealUCI{Bin: stub, Env: []string{"PATH=/usr/bin:/bin"}, Timeout: 5 * time.Second,
		Free: func() (uint64, error) { return 1 << 30, nil }, MinFree: 256 << 10}
	if err := u.Batch("commit x\n"); err != nil {
		t.Fatalf("enough space: %v", err)
	}
	if _, err := os.Stat(ran); err != nil {
		t.Fatal("enough space: uci did not run")
	}
}

// The node's uci checks the overlay (where /etc/config lives).
func TestNodeUCIChecksSpace(t *testing.T) {
	if NodeUCI.Free == nil || NodeUCI.MinFree == 0 {
		t.Fatal("NodeUCI has no free-space check")
	}
}

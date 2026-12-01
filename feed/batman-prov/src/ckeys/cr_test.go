package ckeys

import (
	"errors"
	"testing"
)

// Code review #8: the dry read-back never writes — a batch handed to DryUCI is refused with ErrPlanNotEmpty and the
// inner UCI never sees it.
func TestDryUCINeverRunsTheBatch(t *testing.T) {
	inner := &fakeUCI{m: map[string]string{}}
	err := DryUCI{Inner: inner}.Batch("set x.y.z='1'\ncommit x\n")
	if !errors.Is(err, ErrPlanNotEmpty) || len(inner.batches) != 0 {
		t.Fatalf("err=%v inner batches=%d", err, len(inner.batches))
	}
}

// Code review #8: the node's free-space check really reads the filesystem of /etc/config's kind: freeBytes on a real
// directory returns a positive count, on a missing one an error.
func TestFreeBytesReadsTheFilesystem(t *testing.T) {
	if n, err := freeBytes(t.TempDir()); err != nil || n == 0 {
		t.Fatalf("freeBytes(tempdir) = %d, %v", n, err)
	}
	if _, err := freeBytes("/nonexistent/batman"); err == nil {
		t.Fatal("freeBytes on a missing dir: no error")
	}
}

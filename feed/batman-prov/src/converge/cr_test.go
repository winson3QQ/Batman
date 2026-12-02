package converge

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"batman-prov/rstore"
)

// Code review (SL-2 implementation) #3: a stage-1 try that wrote part of the working copy and then timed out must not
// make the next try fail on the leftover (CopyGen writes with O_EXCL): every try starts from an empty work dir.
func TestStage1RetryStartsFromEmptyWorkDir(t *testing.T) {
	rd, r := rundir(t), &rec{}
	n := 0
	e := env(t, rd, r, func(_ context.Context, _, work string) (rstore.Verdict, error) {
		n++
		f, err := os.OpenFile(filepath.Join(work, "auth.cbor"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err != nil {
			return rstore.Verdict{}, err // a leftover from the previous try: not transient, fails the boot
		}
		f.Close()
		if n == 1 {
			return rstore.Verdict{}, context.DeadlineExceeded
		}
		return rstore.Verdict{Code: rstore.Valid, Gen: 1}, nil
	})
	v, err := Boot(e)
	if err != nil || v.Code != rstore.Valid || n != 2 {
		t.Fatalf("got %+v err=%v after %d tries, want valid after 2", v, err, n)
	}
	if _, err := os.Stat(filepath.Join(rd, WorkDir, "auth.cbor")); err != nil {
		t.Fatalf("working copy: %v", err)
	}
	_ = errors.New
}

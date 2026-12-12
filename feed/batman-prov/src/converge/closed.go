package converge

// #255 radio silence (docs: 255-silence-design-v3 §3.2; the frozen close of 255-state-layout.md "關 / 上鎖 / 撤銷"):
// the "closed on purpose" flag and the wireless seal.

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
)

// ClosedFile: RUNDIR/closed "<boot_id> <why>\n" — the radio was closed on purpose this boot. Readers: joinwatch
// (jw_closed) and meshled (sl2_led); a file of another boot counts as absent. Written only by a runtime close;
// a node that boots silenced has every radio disabled in uci and needs no flag.
const ClosedFile = "closed"

var reClosedWhy = regexp.MustCompile(`^[a-z][a-z0-9-]{0,31}$`)

// CloseRadioGate writes ClosedFile and drops the wireless seal (VerifiedFile): from here no radio setup passes the
// wireless gate this boot (teardown always passes); only a runtime transaction or the next boot writes the seal
// again. Both steps are tried; a seal that is already gone is not an error.
func CloseRadioGate(rundir, bootID, why string) error {
	if bootID == "" || !reClosedWhy.MatchString(why) {
		return fmt.Errorf("closed: boot id %q / reason %q", bootID, why)
	}
	werr := writeAtomic(rundir, ClosedFile, bootID+" "+why+"\n")
	serr := os.Remove(filepath.Join(rundir, VerifiedFile))
	if errors.Is(serr, fs.ErrNotExist) {
		serr = nil
	}
	return errors.Join(werr, serr)
}

// ReopenRadioGate drops ClosedFile (the end of a silence). The seal is not written here: the runtime transaction
// writes it after its read-back, or the next boot does.
func ReopenRadioGate(rundir string) error {
	if err := os.Remove(filepath.Join(rundir, ClosedFile)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

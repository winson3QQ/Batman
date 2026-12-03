package converge

import (
	"errors"
	"fmt"
	"io"
	"syscall"

	"batman-prov/rstore"
)

// Stage1Child is `batman-provhelper --stage1 <root> <work>`: the stage-1 verdict of the p5 mounted at root, printed
// as one child line. On valid it first copies the generation into work. A generation that does not decode or match
// is f5 broken, one written under a newer file schema f5 too-new, one that cannot be read f5 unreadable (both the same on every try: not retried, security re-review
// #455 A m3); any other copy failure (the RUNDIR side) returns non-zero and prints nothing (the parent then writes
// f5 internal, retried).
func Stage1Child(root, work string, liveID func() (string, error), w io.Writer) int {
	v := rstore.Stage1(root, liveID)
	if v.Code == rstore.Valid {
		if err := rstore.CopyGen(root, v.Gen, v.Sha, work); err != nil {
			switch {
			case errors.Is(err, rstore.ErrSchemaTooNew): // before ErrGenBroken: it is wrapped in one (S8)
				v = rstore.Verdict{Code: rstore.F5, Reason: rstore.ReasonTooNew}
			case errors.Is(err, rstore.ErrGenBroken):
				v = rstore.Verdict{Code: rstore.F5, Reason: rstore.ReasonBroken}
			case errors.Is(err, rstore.ErrGenUnreadable):
				v = rstore.Verdict{Code: rstore.F5, Reason: rstore.ReasonUnreadable}
			default:
				return 3
			}
		}
	}
	if _, err := fmt.Fprint(w, FormatChildLine(v)); err != nil {
		return 4
	}
	return 0
}

// P5Dev is the authoritative partition (the same device batman-config-save uses).
const P5Dev = "/dev/mmcblk0p5"

// msNoSymFollow is MS_NOSYMFOLLOW (Linux 5.10+; the images run 6.6): no symlink inside p5 is followed, in any path
// component (security re-review #455: p5 is attacker-controlled under physical capture). Not in package syscall.
const msNoSymFollow = 0x100

// MountP5 mounts dev read-only at dir: ext4, journal replayed (never noload, P2), errors=remount-ro, no exec / dev /
// suid / symlink follow. Only the helper mounts p5 (design §4).
func MountP5(dev string) func(dir string) error {
	return func(dir string) error {
		return syscall.Mount(dev, dir, "ext4", syscall.MS_RDONLY|syscall.MS_NOSUID|syscall.MS_NODEV|syscall.MS_NOEXEC|msNoSymFollow, "errors=remount-ro")
	}
}

// UnmountP5 unmounts dir.
func UnmountP5(dir string) error { return syscall.Unmount(dir, 0) }

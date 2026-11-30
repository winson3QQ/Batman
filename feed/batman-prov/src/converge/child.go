package converge

import (
	"fmt"
	"io"
	"syscall"

	"batman-prov/rstore"
)

// Stage1Child is `batman-provhelper --stage1 <root> <work>`: the stage-1 verdict of the p5 mounted at root, printed
// as one child line. On valid it first copies the generation into work; if that fails it returns non-zero and
// prints nothing (the parent then writes f5 internal).
func Stage1Child(root, work string, liveID func() (string, error), w io.Writer) int {
	v := rstore.Stage1(root, liveID)
	if v.Code == rstore.Valid {
		if err := rstore.CopyGen(root, v.Gen, work); err != nil {
			return 3
		}
	}
	if _, err := fmt.Fprint(w, FormatChildLine(v)); err != nil {
		return 4
	}
	return 0
}

// P5Dev is the authoritative partition (the same device batman-config-save uses).
const P5Dev = "/dev/mmcblk0p5"

// MountP5 mounts dev read-only at dir: ext4, journal replayed (never noload, P2), errors=remount-ro, no exec / dev /
// suid. Only the helper mounts p5 (design §4).
func MountP5(dev string) func(dir string) error {
	return func(dir string) error {
		return syscall.Mount(dev, dir, "ext4", syscall.MS_RDONLY|syscall.MS_NOSUID|syscall.MS_NODEV|syscall.MS_NOEXEC, "errors=remount-ro")
	}
}

// UnmountP5 unmounts dir.
func UnmountP5(dir string) error { return syscall.Unmount(dir, 0) }

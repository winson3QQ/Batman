package release

// #255 SL-7 (docs/design/255-sl7-slots.md §4.2): the version floor. The running image carries
// /rom/usr/share/batman/release-min-version, one line X.Y.Z, raised by the publisher only. An update (rule 4), a
// rollback or an automatic switch (rule 1, batman-slot) must not go below it; batman-slot asks the helper for the
// comparisons so that there is one implementation.

import (
	"errors"
	"path/filepath"
	"regexp"
)

var reFloor = regexp.MustCompile(`^(0|[1-9][0-9]{0,5})\.(0|[1-9][0-9]{0,5})\.(0|[1-9][0-9]{0,5})$`)

func floorShape(s string) bool { return reFloor.MatchString(s) }

// FloorOK compares the release X.Y.Z of ver with the floor X.Y.Z; the channel and +meta of ver are ignored, so a
// candidate X.Y.Z-rel.N is not below its own floor X.Y.Z. 0 = not below, 1 = below, 2 = cannot tell (a version that
// does not parse, a floor that is not X.Y.Z).
func FloorOK(ver, floor string) int {
	if !floorShape(floor) {
		return 2
	}
	v, ok := ParseVersion(ver)
	if !ok {
		return 2
	}
	f, _ := ParseVersion(floor)
	for _, d := range [][2]uint64{{v.X, f.X}, {v.Y, f.Y}, {v.Z, f.Z}} {
		if d[0] < d[1] {
			return 1
		}
		if d[0] > d[1] {
			return 0
		}
	}
	return 0
}

// CompareVersions: 0 = a is not older than b, 1 = a is older, 2 = no order (unparsable, or the same release on
// different channels: Compare's rule).
func CompareVersions(a, b string) int {
	va, ok1 := ParseVersion(a)
	vb, ok2 := ParseVersion(b)
	if !ok1 || !ok2 {
		return 2
	}
	c, ordered := Compare(va, vb)
	switch {
	case !ordered:
		return 2
	case c < 0:
		return 1
	}
	return 0
}

// DecideWithFloor applies Decide, then the floor (rule 4): S key 6 cannot allow a downgrade below the floor. A floor
// that is not X.Y.Z refuses (fail-closed).
func DecideWithFloor(cur, floor string, r *Release) (uint64, string) {
	if reason, why := Decide(cur, r); reason != 0 {
		return reason, why
	}
	switch FloorOK(r.Version, floor) {
	case 0:
		return 0, ""
	case 1:
		return ReasonDowngrade, r.Version + " is below this image's version floor " + floor
	}
	return ReasonBad, "the version floor [" + floor + "] and " + r.Version + " cannot be compared"
}

// LoadFloor reads release-min-version from dir with the same reader as the release keys (one line, a regular file
// on the image's squashfs). Missing, unreadable or not X.Y.Z = an error.
func LoadFloor(dir string) (string, error) {
	s, have, err := readKeyFile(filepath.Join(dir, "release-min-version"))
	if err != nil {
		return "", errors.New("release-min-version: " + err.Error())
	}
	if !have {
		return "", errors.New("no release-min-version")
	}
	if !floorShape(s) {
		return "", errors.New("release-min-version is not X.Y.Z")
	}
	return s, nil
}

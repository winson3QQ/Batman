// Command batman-relverify checks a signed update manifest on a PC, with the node's own code (#405 design v3 §2.7
// row 7, §2.8, §6a "燒卡工具的輸入"): the flashing tool (scripts/build-ab-image.sh) calls it before it writes a card,
// so a card is only ever made from a payload whose S verifies under the root the payload's image trusts — the same
// release.Verify an update.check runs on the node. Not shipped on the node (cmd/deps_test.go lists what ships).
//
//	batman-relverify <manifest.cbor> <trust dir> <SHA256SUMS>
//
// <trust dir> holds release-root.pub and release-min-serial (copied out of the payload image's /usr/share/batman by the
// caller with unsquashfs: the PC never mounts an unverified image). They are parsed here with the node's own rules (one
// line; an uncompressed P-256 point "04" + 128 hex; a decimal serial 1..10 digits) — not with release.LoadTrust, whose
// squashfs-only file check is for the node's rom. rc 0 and one line
// "ok version=<v> board=<b> root-fpr=<sha256 of the root point, hex>" when S verifies and its key 4 is sha256 of
// <SHA256SUMS>; rc 1 with the reason on stderr otherwise; rc 2 on a usage error.
package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"batman-prov/release"
)

const maxFile = 1 << 20

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) != 3 {
		fmt.Fprintln(stderr, "usage: batman-relverify <manifest.cbor> <trust dir> <SHA256SUMS>")
		return 2
	}
	m, err := readSmall(args[0])
	if err != nil {
		fmt.Fprintf(stderr, "batman-relverify: manifest: %v\n", err)
		return 1
	}
	sums, err := readSmall(args[2])
	if err != nil {
		fmt.Fprintf(stderr, "batman-relverify: SHA256SUMS: %v\n", err)
		return 1
	}
	t, err := plainTrust(args[1])
	if err != nil {
		fmt.Fprintf(stderr, "batman-relverify: trust: %v\n", err)
		return 1
	}
	r, e := release.Verify(m, t)
	if e != nil {
		fmt.Fprintf(stderr, "batman-relverify: S does not verify: %s\n", e.Error())
		return 1
	}
	h := sha256.Sum256(sums)
	if !bytes.Equal(h[:], r.SumsSha) {
		fmt.Fprintln(stderr, "batman-relverify: S key 4 is not sha256(SHA256SUMS): this S belongs to another payload")
		return 1
	}
	fp := release.Fingerprint(t.Root)
	fmt.Fprintf(stdout, "ok version=%s board=%s root-fpr=%s\n", r.Version, r.Board, hex.EncodeToString(fp))
	return 0
}

var (
	reHexPoint = regexp.MustCompile(`^04[0-9a-f]{128}$`)
	reSerial   = regexp.MustCompile(`^[1-9][0-9]{0,9}$`)
)

// plainTrust reads release-root.pub and release-min-serial from dir as one-line regular files (no symlinks).
func plainTrust(dir string) (release.Trust, error) {
	one := func(name string) (string, error) {
		p := filepath.Join(dir, name)
		fi, err := os.Lstat(p)
		if err != nil || !fi.Mode().IsRegular() {
			return "", fmt.Errorf("%s missing or not a regular file", name)
		}
		b, err := readSmall(p)
		if err != nil || len(b) > 256 {
			return "", fmt.Errorf("%s unreadable or too long", name)
		}
		s := strings.TrimSuffix(string(b), "\n")
		if strings.ContainsAny(s, "\r\n") {
			return "", fmt.Errorf("%s is not one line", name)
		}
		return s, nil
	}
	pub, err := one("release-root.pub")
	if err != nil {
		return release.Trust{}, err
	}
	ser, err := one("release-min-serial")
	if err != nil {
		return release.Trust{}, err
	}
	if !reHexPoint.MatchString(pub) || !reSerial.MatchString(ser) {
		return release.Trust{}, fmt.Errorf("release-root.pub / release-min-serial malformed")
	}
	pt, _ := hex.DecodeString(pub)
	ms, _ := strconv.ParseUint(ser, 10, 64)
	return release.Trust{Root: pt, MinSerial: ms, State: hex.EncodeToString(release.Fingerprint(pt)[:8])}, nil
}

func readSmall(p string) ([]byte, error) {
	f, err := os.Open(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxFile+1))
	if err != nil {
		return nil, err
	}
	if len(b) > maxFile {
		return nil, fmt.Errorf("larger than %d bytes", maxFile)
	}
	return b, nil
}

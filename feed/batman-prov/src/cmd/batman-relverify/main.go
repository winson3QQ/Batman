// Command batman-relverify checks a signed update manifest on a PC, with the node's own code (#405 design v3 §2.7
// row 7, §2.8, §6a "燒卡工具的輸入"): the flashing tool (scripts/build-ab-image.sh) calls it before it writes a card,
// so a card is only ever made from a payload whose S verifies under the root the payload's image trusts — the same
// release.Verify an update.check runs on the node. Not shipped on the node (cmd/deps_test.go lists what ships).
//
//	batman-relverify <manifest.cbor> <trust dir> <SHA256SUMS>
//
// <trust dir> holds release-root.pub and release-min-serial (the payload image's /usr/share/batman). rc 0 and one line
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
	t := release.LoadTrust(args[1])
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

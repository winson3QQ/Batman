package main

// The carried commit (docs/design/255-s8-carried.md §4; "CC"): once per boot, not before the node has been up
// ccAfter, the helper makes R's auth.cont follow what the running overlay holds — the hostname only since #463 (the
// address is R's own: claim, addr/repick, back-fill) — when it passes the acceptance rules (ckeys.Accept). These are the only values in R that no
// owner signed: they come from root-only uci files whose content a layer-2 neighbour can steer through openmanetd,
// hence the rules, the uptime threshold (R is written at most once per boot, and never by a node that keeps being
// rebooted earlier) and the two reads.

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"batman-prov/ckeys"
	"batman-prov/rstore"
	"batman-prov/rwrite"
)

const (
	ccAfter    = 600 * time.Second // uptime before the first look (monotonic: /proc/uptime)
	ccEvery    = 60 * time.Second
	ccReadGap  = 5 * time.Second // between the two reads: longer than openmanetd's own run of commits
	ccDoneFile = "cc-done"
)

type ccDeps struct {
	uptime   func() time.Duration
	verdict  func() string // the settled verdict of this boot
	trial    func() bool
	maint    func() bool     // maintenance mode is on
	staged   func() []string // uci packages with uncommitted changes in uci's save dir (or "uci-savedir-untrusted")
	read     func() (ckeys.Source, error)
	cur      func() (*rstore.Cont, bool) // what R holds; false = no claimed generation / not readable
	carry    func(*rstore.Cont) (bool, error)
	done     func() bool
	markDone func() error
	sleep    func(time.Duration)
	log      func(string, ...any)
	said     map[string]bool // one line per reason per boot (R120 / R122: never crowd the log out)
}

func (d *ccDeps) once(reason, format string, a ...any) {
	if d.said == nil {
		d.said = map[string]bool{}
	}
	if d.said[reason] {
		return
	}
	d.said[reason] = true
	d.log(format, a...)
}

// ccRound is one look; true = nothing more to do this boot.
func ccRound(d *ccDeps) bool {
	if d.done() {
		return true
	}
	if d.uptime() < ccAfter {
		return false
	}
	if d.verdict() != rstore.Valid || d.trial() || d.maint() {
		return false
	}
	// `uci get` lays its save dir's uncommitted changes over the files: a value that is only staged (or a save dir
	// that is not root's 0700 directory) is not what the node runs and must not reach R (S8 code review L1)
	for _, p := range d.staged() {
		switch p {
		case "system", "network", "dhcp", "openmanetd", "uci-savedir-untrusted":
			d.once("staged:"+p, "carried: uncommitted uci changes (%s): not taken this round", p)
			return false
		}
	}
	s1, err := d.read()
	if err != nil {
		d.once("read", "carried: the overlay's settings could not be read (%v): not taken this round", err)
		return false
	}
	d.sleep(ccReadGap)
	s2, err := d.read()
	if err != nil || s1 != s2 {
		d.once("moving", "carried: the overlay's settings changed between two reads: not taken this round")
		return false
	}
	want, nameWhy, _ := ckeys.Accept(s1)
	if nameWhy != "" {
		d.once("name:"+nameWhy, "carried: hostname not carried (%s)", nameWhy)
	}
	old, _ := d.cur()
	// #463 (design v3 §3, §5.6): the address is never carried from the overlay any more — R is its only source
	// (claim, addr/repick, back-fill). Whatever address group R holds stays as it is.
	var keep *rstore.Addr
	if old != nil {
		keep = old.Addr
	}
	switch {
	case want != nil:
		want.Addr = keep
	case keep != nil:
		want = &rstore.Cont{Addr: keep}
	}
	written, err := d.carry(want)
	switch {
	case errors.Is(err, rwrite.ErrBusy):
		return false
	case err != nil:
		d.once("commit", "carried: not committed (%v); trying again every %s", err, ccEvery)
		return false
	}
	if written {
		d.log("carried: R now holds %s (was %s)", ccText(want), ccText(old))
	}
	if err := d.markDone(); err != nil {
		d.once("mark", "carried: %s not written (%v)", ccDoneFile, err)
	}
	return true
}

// ccText: the carried settings for the log (no secret among them).
func ccText(c *rstore.Cont) string {
	if c == nil {
		return "nothing"
	}
	var p []string
	if c.Hostname != "" {
		p = append(p, "hostname "+c.Hostname)
	}
	if c.Addr != nil {
		p = append(p, "address "+c.Addr.IPAddr+" dhcp-start "+uitoa(c.Addr.DHCPStart))
	}
	return strings.Join(p, ", ")
}

func uitoa(v uint64) string {
	if v == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for v > 0 {
		i--
		b[i] = byte('0' + v%10)
		v /= 10
	}
	return string(b[i:])
}

// runCC looks every ccEvery from ccAfter on until the round says done.
func runCC(d *ccDeps) {
	if w := ccAfter - d.uptime(); w > 0 {
		d.sleep(w)
	}
	for !ccRound(d) {
		d.sleep(ccEvery)
	}
}

// ccDone: RUNDIR/cc-done holds this boot's id (a helper respawn does not carry again; another boot's file is ignored).
func ccDone(rundir, boot string) func() bool {
	return func() bool {
		f, err := os.OpenFile(filepath.Join(rundir, ccDoneFile), os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
		if err != nil {
			return false
		}
		defer f.Close()
		b := make([]byte, 64)
		n, _ := f.Read(b)
		return boot != "" && strings.TrimSpace(string(b[:n])) == boot
	}
}

func ccMarkDone(rundir, boot string) func() error {
	return func() error {
		p := filepath.Join(rundir, ccDoneFile)
		tmp := p + ".tmp"
		_ = os.Remove(tmp)
		f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL|syscall.O_NOFOLLOW, 0o600)
		if err != nil {
			return err
		}
		if _, err := f.WriteString(boot + "\n"); err != nil {
			f.Close()
			return err
		}
		if err := f.Close(); err != nil {
			return err
		}
		return os.Rename(tmp, p)
	}
}

// nodeCC wires the carried commit to the node.
func nodeCC(rundir string, st *rwrite.Store, trial, maint func() bool) *ccDeps {
	return &ccDeps{
		uptime:  func() time.Duration { return time.Duration(uptime()) * time.Second },
		verdict: settledCode(rundir),
		trial:   trial,
		maint:   maint,
		staged:  uciStaged,
		read:    func() (ckeys.Source, error) { return ckeys.ReadSource(ckeys.NodeUCI) },
		cur: func() (*rstore.Cont, bool) {
			a, err := st.Snapshot()
			if err != nil || a == nil {
				return nil, false
			}
			return a.Cont, true
		},
		// #463: the hostname only; R's address group is kept under the store's lock (CarryName), so a back-fill or a
		// re-pick between this round's read of R and its write is never undone
		carry: func(c *rstore.Cont) (bool, error) {
			name := ""
			if c != nil {
				name = c.Hostname
			}
			return st.CarryName(name, maint)
		},
		done:     ccDone(rundir, bootID()),
		markDone: ccMarkDone(rundir, bootID()),
		sleep:    time.Sleep,
		log:      logf,
	}
}

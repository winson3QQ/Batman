package main

// S8 (docs/design/255-s8-carried.md §4; trace §10) — N77, the helper's half of the carried commit: when it looks,
// what makes it skip a round, that it does carry once the node has been up 600 s (a positive assertion: every "does
// not write" case below would also pass if the commit never ran), once per boot, and what it logs.
// Negative control: on main 17bf538 nothing ever commits auth.cont (the S89 loop ends at once on a valid node).

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"batman-prov/ckeys"
	"batman-prov/rstore"
	"batman-prov/rwrite"
)

type ccRig struct {
	up       time.Duration
	verdict  string
	trial    bool
	maint    bool
	src      []ckeys.Source // successive reads; the last one repeats
	readErr  error
	r        *rstore.Cont
	carryErr []error // one per call; empty = success
	carries  int
	writes   int
	done     bool
	slept    []time.Duration
	lines    []string
	onSleep  func(time.Duration)
	staged   []string
}

func reserved() ckeys.Source {
	return ckeys.Source{Hostname: "team_a", Proto: "static", IPAddr: "10.41.134.15", Netmask: "255.255.0.0",
		Marker: "1", DHCPStart: "116", DHCPLimit: "16"}
}

func newCC() *ccRig {
	return &ccRig{up: 700 * time.Second, verdict: "valid", src: []ckeys.Source{reserved()}}
}

func (c *ccRig) deps() *ccDeps {
	return &ccDeps{
		uptime:  func() time.Duration { return c.up },
		verdict: func() string { return c.verdict },
		trial:   func() bool { return c.trial },
		maint:   func() bool { return c.maint },
		staged:  func() []string { return c.staged },
		read: func() (ckeys.Source, error) {
			if c.readErr != nil {
				return ckeys.Source{}, c.readErr
			}
			s := c.src[0]
			if len(c.src) > 1 {
				c.src = c.src[1:]
			}
			return s, nil
		},
		cur: func() (*rstore.Cont, bool) { return c.r, true },
		carry: func(want *rstore.Cont) (bool, error) {
			c.carries++
			if len(c.carryErr) > 0 {
				e := c.carryErr[0]
				c.carryErr = c.carryErr[1:]
				if e != nil {
					return false, e
				}
			}
			if c.r.Equal(want) {
				return false, nil
			}
			c.r = want.Clone()
			c.writes++
			return true, nil
		},
		done:     func() bool { return c.done },
		markDone: func() error { c.done = true; return nil },
		sleep: func(d time.Duration) {
			c.slept = append(c.slept, d)
			c.up += d
			if c.onSleep != nil {
				c.onSleep(d)
			}
		},
		log: func(f string, a ...any) { c.lines = append(c.lines, f) },
	}
}

// The positive case: a valid node that has been up 600 s carries what the overlay holds, once.
func TestS8CCCarriesOnceAfter600s(t *testing.T) {
	c := newCC()
	d := c.deps()
	if !ccRound(d) {
		t.Fatal("the round did not finish")
	}
	if c.writes != 1 || c.r == nil || c.r.Hostname != "team_a" || c.r.Addr == nil || c.r.Addr.IPAddr != "10.41.134.15" || c.r.Addr.DHCPStart != 116 {
		t.Fatalf("not carried: writes %d, R %+v", c.writes, c.r)
	}
	if !c.done {
		t.Fatal("cc-done not written")
	}
	if len(c.slept) != 1 || c.slept[0] != ccReadGap {
		t.Fatalf("the two reads were not %s apart: %v", ccReadGap, c.slept)
	}
	// a second round (the helper respawned, or the loop went on): nothing
	if !ccRound(d) || c.carries != 1 {
		t.Fatalf("carried again in the same boot (%d carries)", c.carries)
	}
}

func TestS8CCNotBefore600s(t *testing.T) {
	c := newCC()
	c.up = 599 * time.Second
	if ccRound(c.deps()) || c.carries != 0 || c.done {
		t.Fatal("carried before the node was up 600 s")
	}
	// runCC waits for the threshold, then carries
	c = newCC()
	c.up = 100 * time.Second
	runCC(c.deps())
	if c.writes != 1 || c.slept[0] != 500*time.Second {
		t.Fatalf("runCC: writes %d, sleeps %v", c.writes, c.slept)
	}
}

// §4-1: each "not this round" — nothing read, nothing carried, not done; the next round can still carry.
func TestS8CCSkipsARound(t *testing.T) {
	cases := map[string]func(c *ccRig){
		"verdict f5":       func(c *ccRig) { c.verdict = "f5" },
		"verdict f1":       func(c *ccRig) { c.verdict = "f1" },
		"factory-pending":  func(c *ccRig) { c.verdict = "factory-pending" },
		"OTA trial":        func(c *ccRig) { c.trial = true },
		"maintenance mode": func(c *ccRig) { c.maint = true },
	}
	for name, set := range cases {
		c := newCC()
		set(c)
		d := c.deps()
		if ccRound(d) || c.carries != 0 || c.done {
			t.Errorf("%s: carried (%d) or done", name, c.carries)
		}
		c.verdict, c.trial, c.maint = "valid", false, false
		if !ccRound(d) || c.writes != 1 {
			t.Errorf("%s: the next round did not carry", name)
		}
	}
	// the store says busy (a change waiting for its report, an armed OTA, closes held): not done, asked again
	c := newCC()
	c.carryErr = []error{rwrite.ErrBusy}
	d := c.deps()
	if ccRound(d) || c.done {
		t.Fatal("ErrBusy ended the boot's carry")
	}
	if !ccRound(d) || c.writes != 1 {
		t.Fatal("not carried after the store was free again")
	}
}

// §4-2: two reads that differ (openmanetd is in the middle of its run of commits) skip the round; with no gap
// between the reads the half-written state would be taken (review r2 A m6: the stub changes the DHCP start during
// the gap).
func TestS8CCTwoReads(t *testing.T) {
	half := reserved()
	half.IPAddr = "10.41.1.9" // the new address is in, the DHCP start is still the old one
	full := half
	full.DHCPStart = "244"
	c := newCC()
	c.src = []ckeys.Source{half, full}
	d := c.deps()
	if ccRound(d) || c.carries != 0 {
		t.Fatalf("a half-written reservation was carried: %+v", c.r)
	}
	if !ccRound(d) || c.r.Addr.IPAddr != "10.41.1.9" || c.r.Addr.DHCPStart != 244 {
		t.Fatalf("the settled values were not carried in the next round: %+v", c.r)
	}
	// a read error: skipped, R unchanged
	c = newCC()
	c.readErr = errors.New("uci get: rc 2")
	if ccRound(c.deps()) || c.carries != 0 {
		t.Fatal("carried after a read error")
	}
}

// §4-4: R follows the running overlay — a group that does not pass any more is removed; an old slot's values replace
// newer ones (the "back on the old slot" row); equal values write nothing but still end the boot's carry.
func TestS8CCRFollowsTheOverlay(t *testing.T) {
	c := newCC()
	c.r = &rstore.Cont{Hostname: "team_a", Addr: &rstore.Addr{IPAddr: "10.41.200.1", DHCPStart: 132}} // newer, from the other slot
	if !ccRound(c.deps()) || c.r.Addr.IPAddr != "10.41.134.15" || c.r.Addr.DHCPStart != 116 {
		t.Fatalf("R did not take the running overlay's values: %+v", c.r)
	}
	c = newCC()
	c.r = &rstore.Cont{Hostname: "team_a", Addr: &rstore.Addr{IPAddr: "10.41.134.15", DHCPStart: 116}}
	s := reserved()
	s.DHCPLimit = "150" // someone changed the range by hand: the address group is not carried any more
	c.src = []ckeys.Source{s}
	if !ccRound(c.deps()) || c.r == nil || c.r.Addr != nil || c.r.Hostname != "team_a" {
		t.Fatalf("a stale address group stayed in R: %+v", c.r)
	}
	c = newCC()
	c.r = &rstore.Cont{Hostname: "team_a", Addr: &rstore.Addr{IPAddr: "10.41.134.15", DHCPStart: 116}}
	if !ccRound(c.deps()) || c.writes != 0 || !c.done {
		t.Fatalf("equal values: writes %d done %v", c.writes, c.done)
	}
	// a bootstrap overlay with a default name on a node whose R is empty: the name is carried, the address is not
	c = newCC()
	s = reserved()
	s.Marker, s.IPAddr, s.DHCPStart, s.DHCPLimit, s.Lan = "0", "10.41.254.77", "100", "150", true
	c.src = []ckeys.Source{s}
	if !ccRound(c.deps()) || c.r == nil || c.r.Addr != nil {
		t.Fatalf("bootstrap values carried: %+v", c.r)
	}
}

// §4-5: a commit that keeps failing is tried every round and logged once per boot; a refused value is never logged.
func TestS8CCFailureLogsOnce(t *testing.T) {
	c := newCC()
	for i := 0; i < 10; i++ {
		c.carryErr = append(c.carryErr, rwrite.ErrStorage)
	}
	d := c.deps()
	for i := 0; i < 10; i++ {
		if ccRound(d) {
			t.Fatal("a failed commit ended the boot's carry")
		}
	}
	n := 0
	for _, l := range c.lines {
		if strings.Contains(l, "not committed") {
			n++
		}
	}
	if n != 1 || c.carries != 10 {
		t.Fatalf("%d log lines for %d failed commits", n, c.carries)
	}
	if !ccRound(d) || c.writes != 1 {
		t.Fatal("not carried once the store could be written")
	}
	// a refused value: the rule's name, not the value
	c = newCC()
	s := reserved()
	s.IPAddr = "192.168.7.7"
	c.src = []ckeys.Source{s}
	var out []string
	d = c.deps()
	d.log = func(f string, a ...any) {
		parts := []string{f}
		for _, x := range a {
			if v, ok := x.(string); ok {
				parts = append(parts, v)
			}
		}
		out = append(out, strings.Join(parts, " "))
	}
	ccRound(d)
	all := strings.Join(out, "\n")
	if !strings.Contains(all, "address-range") || strings.Contains(all, "192.168.7.7") {
		t.Fatalf("log: %q", all)
	}
}

// cc-done is bound to the boot: this boot's file means done, another boot's (or a stray one) does not.
func TestS8CCDoneFile(t *testing.T) {
	dir := t.TempDir()
	const boot = "0b6c1c9e-1f3a-4c55-9d8e-2a7b3c4d5e6f"
	if ccDone(dir, boot)() {
		t.Fatal("done without a file")
	}
	if err := ccMarkDone(dir, boot)(); err != nil {
		t.Fatal(err)
	}
	if !ccDone(dir, boot)() {
		t.Fatal("this boot's cc-done not seen")
	}
	if ccDone(dir, "1b6c1c9e-1f3a-4c55-9d8e-2a7b3c4d5e6f")() {
		t.Fatal("another boot's cc-done counted")
	}
	st, _ := os.Stat(filepath.Join(dir, ccDoneFile))
	if st.Mode().Perm() != 0o600 {
		t.Fatalf("cc-done mode %o", st.Mode().Perm())
	}
	// a symlink in its place is not followed
	os.Remove(filepath.Join(dir, ccDoneFile))
	target := filepath.Join(dir, "elsewhere")
	os.WriteFile(target, []byte(boot+"\n"), 0o600)
	os.Symlink(target, filepath.Join(dir, ccDoneFile))
	if ccDone(dir, boot)() {
		t.Fatal("cc-done read through a symlink")
	}
	if ccDone(dir, "")() {
		t.Fatal("an empty boot id counted")
	}
}

// S8 code review L1: `uci get` shows uncommitted changes of its save dir too. A source config with staged changes, or a
// save dir that is not root's, skips the round; a staged change of another config does not.
func TestS8CCStagedUCISkips(t *testing.T) {
	for _, p := range []string{"system", "network", "dhcp", "openmanetd", "uci-savedir-untrusted"} {
		c := newCC()
		c.staged = []string{"firewall", p}
		d := c.deps()
		if ccRound(d) || c.carries != 0 || c.done {
			t.Errorf("%s staged: carried", p)
		}
		c.staged = nil
		if !ccRound(d) || c.writes != 1 {
			t.Errorf("%s: not carried once nothing was staged", p)
		}
	}
	c := newCC()
	c.staged = []string{"firewall", "mesh11sd", "wireless"}
	if !ccRound(c.deps()) || c.writes != 1 {
		t.Fatal("a staged change of a config that is no source stopped the carry")
	}
}

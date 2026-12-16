package main

// SL-3 on the helper (docs/design/255-sl3-write-side.md): R's write core wired to the node (helper.flock, p5
// mounted read-write only for a commit, `batman-slot reboot committed`), and the S89 report of a change committed
// in an earlier boot (§5 step 3).

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"batman-prov/ckeys"
	"batman-prov/converge"
	"batman-prov/node"
	"batman-prov/provstore"
	"batman-prov/rstore"
	"batman-prov/rwrite"
)

// ---- the S89 report (§5 step 3) -------------------------------------------------------------------------------------

const (
	reportWatch = 120 * time.Second
	reportPoll  = 5 * time.Second
)

// bootFacts: what §5's ok condition reads of this boot.
type bootFacts struct {
	servicesOK bool // claim: the gated services the gate allows run
	member     bool // HEAD's record is a member
	meshUp     bool // meshjoin_radio_up: the HaLow mesh interface up on the configured mesh id
	joined     bool // joinwatch: JOINED this boot (RUNDIR is this boot's)
	radiosUp   bool // every radio R enables is up
	silent     bool // auth.emcon: silenced (the radios stay down by design)
}

// sl3Judge is §5's ok condition. I2: the generation this boot applied is RUNDIR r/gen (written by stage 1 on valid),
// not `converged` (a boot id). Neighbours only decide ok or isolated. A kind without a rule is never ok.
func sl3Judge(kind, settled string, work, head uint64, workErr error, f bootFacts) string {
	if settled != rstore.Valid || workErr != nil || work != head {
		return "failed(converge)"
	}
	mesh := func() string {
		switch {
		case !f.meshUp:
			return "failed(radio)"
		case !f.joined:
			return "isolated"
		}
		return "ok"
	}
	radios := func() string {
		if !f.radiosUp {
			return "failed(radio)"
		}
		return "ok"
	}
	switch kind {
	case "claim":
		if !f.servicesOK {
			return "failed(services)"
		}
		return "ok"
	case "join":
		return mesh()
	case "silence-exit":
		if f.member {
			return mesh()
		}
		return radios()
	case "settings":
		return radios()
	case "switch": // §6 point 5: a switch while silenced keeps emcon — the new key is in place, no radio to check
		if f.silent {
			return "ok(silent)"
		}
		return mesh()
	}
	return "failed(unchecked)"
}

// radiosUp: `ubus call network.wireless status` — every radio not disabled is up (none enabled = up); an answer
// that cannot be read is not up.
func radiosUp(js []byte) bool {
	var st map[string]struct {
		Up       bool `json:"up"`
		Disabled bool `json:"disabled"`
	}
	if json.Unmarshal(js, &st) != nil || st == nil {
		return false
	}
	for _, r := range st {
		if !r.Disabled && !r.Up {
			return false
		}
	}
	return true
}

// joinwatchJoined: joinwatch's RUNDIR state says JOINED (RUNDIR is tmpfs: this boot's only).
func joinwatchJoined(rundir string) bool {
	b, err := os.ReadFile(filepath.Join(rundir, "joinwatch.state"))
	return err == nil && strings.HasPrefix(string(b), "JOINED ")
}

// workGen reads RUNDIR/r/gen.
func workGen(rundir string) (uint64, error) {
	b, err := os.ReadFile(filepath.Join(rundir, converge.WorkDir, "gen"))
	if err != nil {
		return 0, err
	}
	return strconv.ParseUint(strings.TrimSuffix(string(b), "\n"), 10, 64)
}

type reporter interface {
	Awaiting() (*rstore.LastOp, bool)
	Report(op []byte, result string) error
}

type sl3ReportDeps struct {
	rep    reporter
	judge  func(*rstore.LastOp) string
	sleep  func(time.Duration)
	rundir string
	boot   string
	log    func(string, ...any)
}

// sl3Report watches up to 120 s for the ok condition, then commits the result once. A p5 that cannot be written
// leaves last_op as it was (pending, or an earlier boot's failed(reboot); the next boot reports again) and records
// storage-ro in RUNDIR.
func sl3Report(d sl3ReportDeps) {
	lo, ok := d.rep.Awaiting()
	if !ok {
		return
	}
	var res string
	for waited := time.Duration(0); ; waited += reportPoll {
		if res = d.judge(lo); res == "ok" || waited >= reportWatch {
			break
		}
		d.sleep(reportPoll)
	}
	err := d.rep.Report(lo.Op, res)
	switch {
	case err == nil:
		d.log("sl3: %s generation %d reported %s", lo.Kind, lo.Gen, res)
	case errors.Is(err, rwrite.ErrStorage):
		d.log("sl3: %s generation %d: %s not written (storage-ro): %v", lo.Kind, lo.Gen, res, err)
		line := fmt.Sprintf("%s %s %s storage-ro\n", d.boot, lo.Kind, res)
		f, ferr := os.OpenFile(filepath.Join(d.rundir, "sl3-report"), os.O_WRONLY|os.O_APPEND|os.O_CREATE|syscall.O_NOFOLLOW, 0o600)
		if ferr == nil {
			f.WriteString(line)
			f.Close()
		}
	default:
		d.log("sl3: %s generation %d: report %s: %v", lo.Kind, lo.Gen, res, err)
	}
}

// ---- the real environment -------------------------------------------------------------------------------------------

// helperLock is helper.flock (RUNDIR, 0600, no symlink follow) behind an in-process mutex.
type helperLock struct {
	mu   sync.Mutex
	path string
}

func (l *helperLock) lock() (func(), error) {
	l.mu.Lock()
	f, err := os.OpenFile(l.path, os.O_RDWR|os.O_CREATE|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0o600)
	if err != nil {
		l.mu.Unlock()
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		f.Close()
		l.mu.Unlock()
		return nil, err
	}
	return func() { f.Close(); l.mu.Unlock() }, nil
}

// msNoSymFollow: MS_NOSYMFOLLOW (as converge.MountP5: p5 is attacker-controlled under physical capture).
const msNoSymFollow = 0x100

// p5Mount mounts p5 at one RUNDIR point (not p5.*: converge's leftover check owns that name), depth-counted; every
// call is under helper.flock. Read-write only for a commit (C5: a failure is "p5 cannot be written").
//
// Found on 47ee (build 48): an unmount right after reading R can fail with EBUSY for a moment (most likely a child
// another goroutine is forking still holds the fds it inherited until its exec). The release retries, then detaches
// lazily (a read mount loses nothing; a commit has fsynced); a mount a failed release left is cleared first.
type p5Mount struct {
	dev, dir  string
	depth     int
	rw        bool
	stale     bool // a release could not unmount
	log       func(string, ...any)
	sleep     func(time.Duration)
	doMount   func(dir string, rw bool) error
	doUnmount func(dir string, flags int) error
}

const (
	unmountTries = 20
	unmountPause = 50 * time.Millisecond
	mountTries   = 50 // a busy read-write mount: retried for about 5 s
	mountPause   = 100 * time.Millisecond
)

func newP5Mount(dev, dir string, log func(string, ...any)) *p5Mount {
	return &p5Mount{dev: dev, dir: dir, log: log, sleep: time.Sleep,
		doMount: func(d string, rw bool) error {
			flags := uintptr(syscall.MS_NOSUID | syscall.MS_NODEV | syscall.MS_NOEXEC | msNoSymFollow)
			if !rw {
				flags |= syscall.MS_RDONLY
			}
			return syscall.Mount(dev, d, "ext4", flags, "errors=remount-ro")
		},
		doUnmount: func(d string, fl int) error { return syscall.Unmount(d, fl) }}
}

func (m *p5Mount) mount(rw bool) (func(), error) {
	if m.depth > 0 {
		if rw && !m.rw {
			return nil, errors.New("p5 is mounted read-only here")
		}
		m.depth++
		return m.release, nil
	}
	if m.stale {
		if err := m.unmount(); err != nil {
			return nil, fmt.Errorf("an earlier p5 mount is still there: %w", err)
		}
	}
	if err := os.Mkdir(m.dir, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
		return nil, err
	}
	var err error
	for i := 0; i < mountTries; i++ { // another reader holding p5 read-only for a moment: EBUSY (found on 47ee)
		if err = m.doMount(m.dir, rw); err == nil || !errors.Is(err, syscall.EBUSY) {
			break
		}
		m.sleep(mountPause)
	}
	if err != nil {
		return nil, err
	}
	m.depth, m.rw = 1, rw
	return m.release, nil
}

func (m *p5Mount) release() {
	if m.depth--; m.depth > 0 {
		return
	}
	if err := m.unmount(); err != nil {
		m.stale = true
		m.log("sl3: p5 unmount: %v", err)
	}
}

// unmount: EBUSY is retried for about a second, then the mount is detached lazily.
func (m *p5Mount) unmount() error {
	var err error
	for i := 0; i < unmountTries; i++ {
		if err = m.doUnmount(m.dir, 0); err == nil || !errors.Is(err, syscall.EBUSY) {
			break
		}
		m.sleep(unmountPause)
	}
	if err != nil && errors.Is(err, syscall.EBUSY) {
		m.log("sl3: p5 busy at unmount: detaching it")
		err = m.doUnmount(m.dir, syscall.MNT_DETACH)
	}
	if err == nil {
		m.stale = false
	}
	return err
}

// otaArmed: C7 — an OTA being written or an armed trial (batman-slot writes shutdown.reason when it arms).
func otaArmed(rundir string, busy func() bool) bool {
	if busy() {
		return true
	}
	b, _ := os.ReadFile(filepath.Join(rundir, "shutdown.reason"))
	return strings.HasPrefix(string(b), "sysupgrade-trial")
}

// procdRunning reads `ubus call service list {"name": svc}`: configured = procd has an instance of svc (a service whose
// uci disables it, like ttyd with enable=0, has none); running = every instance runs. An answer that cannot be parsed
// is configured and not running (fail closed: not ok).
func procdRunning(js []byte, svc string) (configured, running bool) {
	var l map[string]struct {
		Instances map[string]struct {
			Running bool `json:"running"`
		} `json:"instances"`
	}
	if err := json.Unmarshal(js, &l); err != nil {
		return true, false
	}
	s, ok := l[svc]
	if !ok || len(s.Instances) == 0 {
		return false, false
	}
	for _, in := range s.Instances {
		if !in.Running {
			return true, false
		}
	}
	return true, true
}

// servicesUp: §5 claim ok — every gated service the gate allows and procd has an instance of is running.
func servicesUp() bool {
	for _, n := range gatedServices() {
		if !gateAllows(n) {
			continue
		}
		out, err := exec.Command("/bin/ubus", "call", "service", "list", `{"name":"`+n+`"}`).Output()
		if err != nil {
			return false
		}
		if cf, run := procdRunning(out, n); cf && !run {
			return false
		}
	}
	return true
}

// wireR opens R (retrying every 60 s while it cannot be read: until then the node refuses R verbs), wires it into
// the node and runs the S89 report once.
func wireR(n *node.Node, rundir string, trial func() bool, ks any) {
	lk := &helperLock{path: filepath.Join(rundir, "helper.flock")}
	mnt := newP5Mount(converge.P5Dev, filepath.Join(rundir, "p5w"), logf)
	rom, err := ckeys.LoadRom("/rom")
	if err != nil {
		logf("sl3: rom: %v", err)
	}
	cleanHostKeyTmp(rundir, logf) // S8: a claim interrupted by a helper death leaves no private key behind
	hkGen := hostKeyGen{bin: dropbearkeyBin, rundir: rundir, types: hostKeyTypes, timeout: hostKeyTimeout, log: logf}
	env := rwrite.Env{
		Root: mnt.dir, RunDir: rundir, Lock: lk.lock,
		MountRO:    func() (func(), error) { return mnt.mount(false) },
		MountRW:    func() (func(), error) { return mnt.mount(true) },
		BootID:     bootID,
		Trial:      trial,
		OTAArmed:   func() bool { return otaArmed(rundir, n.OTABusy) },
		ApplyClose: node.ApplyClose,
		Reboot: func() error {
			return exec.Command("/usr/sbin/batman-slot", "reboot", "committed", "sl3 change").Run()
		},
		RebootDelay: 5 * time.Second,
		Logf:        logf,
	}
	n.SetR(node.RSource{
		Plan: func(a *rstore.Auth, c *rstore.Cfg) error { return ckeys.Plan(a, c, rom, ckeys.NodeUCI) },
		Seed: func() (*rstore.Cfg, []string, error) {
			c, err := ckeys.LiveNonMember(ckeys.NodeUCI)
			if err != nil {
				return nil, nil, err
			}
			var keys []string
			if rom.Bench {
				keys = append(keys, rom.LabKeys...)
			}
			return c, keys, nil
		},
		HostKeys:        hkGen.generate,
		Access:          ckeys.Node.ApplyAccess,
		EndRootSessions: nodeProcs.endRootSessions,
		RadioDown:       radioDown,
		// #255 radio silence (255-silence-design-v3 §3.2): the close's gate, read-back and second try
		RadioClosed: func(on bool, why string) error {
			if !on {
				return converge.ReopenRadioGate(rundir)
			}
			return converge.CloseRadioGate(rundir, bootID(), why)
		},
		OnAir:     func() bool { return silenceOnAir("/") },
		// #463: the claim's address input; status key 17 (the kernel's br-ahwlan addresses, the applier's reader)
		EthMAC:   ethMAC,
		KernAddr: nodeRadioSys().kernAddr,
		LinksDown: func() error { return silenceLinksDown(nodeRadioSys().linkDown, "/", silenceRadios(ckeys.NodeUCI.Get)) },
		PowerOK:         powerOK, // S6 §10: batman-slot power-ok
		Uptime:          func() uint64 { return uint64(uptime()) },
		Boot:            bootID,
		Time:            nodeTimeEnv(rundir).ops(), // #174 time.set
	}) // no store yet: R verbs refused until it opens
	var st *rwrite.Store
	for {
		if st, err = rwrite.Open(env); err == nil {
			break
		}
		logf("sl3: R not readable (%v): R verbs refused; retrying in 60 s", err)
		time.Sleep(60 * time.Second)
	}
	n.SetRStore(st)
	logf("sl3: R open (HEAD generation %d)", st.HeadGen())
	// #255 runtime apply: an open is applied in this boot when the helper can (H2), by one applier at a time
	n.SetRApply(nodeRuntimeOK(st), func(kind string, op []byte, start time.Duration) {
		go runApplier(nodeApply(n, st, lk, rundir, rom, ks), kind, op, start) // its own state per apply
	})
	go runCC(nodeCC(rundir, st, trial, n.InMaint)) // S8: the carried commit, once per boot
	// #463 design v3 §5.6: an address in the zones, once per boot (written to R; S11 applies it at the next boot)
	go runBackfill(nodeBF(rundir, st, trial, n.InMaint), time.Sleep)
	// S7 D3: p6 prov-state fields 4 / 6 from R (boot.Run and 99zz wrote them from the v1 record)
	state := ""
	if a, _ := st.Effective(); a != nil {
		if rec, err := provstore.Decode(a.Record); err == nil {
			state = rec.State
		}
	}
	code, _ := converge.ReadSettled(rundir, bootID())
	v, me := provStateOf(code, state, func() string {
		if i := meshIface(); i != "" {
			return uciGet("wireless." + i + ".key")
		}
		return ""
	})
	if err := writeProvState(provstore.Default().State, bootID(), v, me); err != nil {
		logf("sl3: %v", err)
	}
	// 255-silence-design-v3 §5.3: the node should be silent (R, a held close, or I9 — unpersisted.cbor was broken:
	// this boot only silences) and a radio is or may be up: do the close again (gate, radios down, read-back)
	want, _, serr := st.SilenceFacts()
	if serr != nil {
		logf("sl3: silence at start: R not readable for the check: %v", serr)
	}
	if serr == nil && silenceRedoAtStart(want, code, silenceOnAir("/"), st.Degraded()) {
		n.SilenceRedo("sl3: silence at start")
	}
	sl3Report(sl3ReportDeps{rep: st, rundir: rundir, boot: bootID(), log: logf, sleep: time.Sleep,
		judge: func(lo *rstore.LastOp) string {
			code, _ := converge.ReadSettled(rundir, bootID())
			wg, werr := workGen(rundir)
			f := bootFacts{joined: joinwatchJoined(rundir)}
			switch lo.Kind {
			case "claim":
				f.servicesOK = servicesUp()
			default:
				if a, _ := st.Effective(); a != nil {
					if rec, err := provstore.Decode(a.Record); err == nil {
						f.member = rec.State == provstore.Member
						f.silent = a.EMCON
					}
				}
				f.meshUp = exec.Command("sh", "-c", ". /usr/lib/batman/meshjoin.sh && meshjoin_radio_up").Run() == nil
				out, err := exec.Command("/bin/ubus", "call", "network.wireless", "status").Output()
				f.radiosUp = err == nil && radiosUp(out)
			}
			return sl3Judge(lo.Kind, code, wg, st.HeadGen(), werr, f)
		}})
}

// batman-provhelper — the root half of the #254 provisioning service (docs/design/254-stage1-impl.md §2–§4;
// 254-p1-impl.md). Holds the node identity, persists the provisioning record through batman-config-save, applies
// state changes, and answers the unprivileged provd (PR-P2) on a SEQPACKET socket.
//
//	batman-provhelper                  daemon (procd S89): --boot, then health + socket
//	batman-provhelper --boot           reconcile overlay / p5 once and exit
//	batman-provhelper --converge       S11 (init batconverge): stage-1 verdict from R, carried keys, RUNDIR verdict /
//	                                   converged (#255, docs/design/255-state-layout.md §6)
//	batman-provhelper --stage1 <root> <work>   the converge child: verdict line of the p5 mounted at root
//	batman-provhelper --apply-state [--firstboot]   finish pending transitions (99zz passes --firstboot)
//	batman-provhelper --persist-now    re-write the overlay record to p5 (P5_STALE_HINT)
//	batman-provhelper qr               print the claim QR payload (legacy: dev-open or a real console only)
//	batman-provhelper --version        line 1 "batman-provhelper <BATMAN_VERSION>"; a prov_test build adds the marker line
package main

import (
	"bytes"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/syslog"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"batman-prov/cbor"
	"batman-prov/converge"
	"batman-prov/health"
	"batman-prov/keystore"
	"batman-prov/node"
	"batman-prov/provstore"
	"batman-prov/release"
	"batman-prov/seam"
	"batman-prov/shacrypt"
	"batman-prov/sock"
)

const (
	provdUID    = 471
	provdGID    = 471
	sockDir     = "/tmp/run/batman-prov"
	placeholder = "CHANGE-ME-NOW"
)

var logw *syslog.Writer

func logf(format string, a ...any) {
	msg := fmt.Sprintf(format, a...)
	if logw != nil {
		logw.Info(msg) // procd also captures stderr: write it only when syslog is unavailable (no duplicate lines)
		return
	}
	fmt.Fprintln(os.Stderr, "batman-provhelper: "+msg)
}

func bootID() string {
	b, _ := os.ReadFile("/proc/sys/kernel/random/boot_id")
	return strings.TrimSpace(string(b))
}

func uptime() int {
	b, _ := os.ReadFile("/proc/uptime")
	f := strings.Fields(string(b))
	if len(f) == 0 {
		return 0
	}
	v, _ := strconv.ParseFloat(f[0], 64)
	return int(v)
}

// keyguardMark: what halow-keyguard / halow-setkey blocked (tests point it elsewhere)
var keyguardMark = "/etc/halow-keyguard.blocked"

// cleanEnv: the environment of every command (tests point PATH at stubs)
var cleanEnv = []string{"PATH=/usr/sbin:/usr/bin:/sbin:/bin", "LANG=C"}

// run: every subprocess has a deadline (254-wireless-txn §3, code review B MAJOR-1) — halow-setkey and
// batman-config-save may legitimately take minutes (wifi reload + verify, a p5 write); anything else gets 60 s.
// A timeout returns provstore.RCTimeout (124): outcome unknown, a wireless transaction keeps .txn.
func run(stdin []byte, name string, args ...string) (int, string) {
	t := 60 * time.Second
	switch filepath.Base(name) {
	case "halow-setkey":
		t = 300 * time.Second
	}
	return provstore.Exec(t, cleanEnv, stdin, name, args...)
}

func uciGet(k string) string {
	_, out := run(nil, "uci", "-q", "get", k)
	return strings.TrimSpace(out)
}

// uciRaw: a value as uci holds it — only the trailing newline is cut (a key may start or end with a blank; §15.6)
func uciRaw(k string) string {
	_, out := run(nil, "uci", "-q", "get", k)
	return strings.TrimSuffix(out, "\n")
}

// meshIface: the mesh interface on the morse (HaLow) radio — the same radio halow-setkey's morse_radio() picks
// (`type='morse'`, the first one), so the helper and setkey act on one radio (§15.6, A m8 / B m11).
func meshIface() string { i, _ := meshIfaceErr(); return i }

// meshIfaceErr: "" + nil = no mesh interface on the morse radio (the config says so); an error = uci itself failed.
func meshIfaceErr() (string, error) {
	rc, out := run(nil, "uci", "-q", "show", "wireless")
	if rc != 0 {
		return "", fmt.Errorf("uci show wireless rc=%d", rc)
	}
	radio := ""
	for _, l := range strings.Split(out, "\n") {
		if strings.HasSuffix(l, ".type='morse'") && radio == "" {
			radio = strings.Split(strings.TrimPrefix(l, "wireless."), ".")[0]
		}
	}
	if radio == "" {
		return "", nil
	}
	for _, l := range strings.Split(out, "\n") {
		if strings.HasSuffix(l, ".mode='mesh'") {
			i := strings.Split(strings.TrimPrefix(l, "wireless."), ".")[0]
			// #254 L112 A4 m1: uci's own failure (rc not 0 / 1) is transient, never "no mesh interface" (which makes
			// CheckRestorable's refusal definitive and Finish forget)
			rc, dev := run(nil, "uci", "-q", "get", "wireless."+i+".device")
			if rc != 0 && rc != 1 {
				return "", fmt.Errorf("uci get wireless.%s.device rc=%d", i, rc)
			}
			if strings.TrimSpace(dev) == radio {
				return i, nil
			}
		}
	}
	return "", nil
}

// ---- the real Sys ----------------------------------------------------------------------------------------------

type realSys struct{ p provstore.Paths }

// IsTrial fails closed: anything but "committed" (rc 1) counts as a trial — unknown (rc 2) included (round-6 B-m1)
func (s realSys) IsTrial() bool { rc, _ := run(nil, "batman-slot", "is-trial"); return rc != 1 }

// ---- the lock: ONE implementation, prov_apply_lock in prov-lock.sh (docs/design/254-claim-lock-fix.md §5.3) ----

const provLockLib = "/usr/lib/batman/prov-lock.sh"

// SetLastKnown rewrites ONLY field 3 (last_known_state) of p6 prov-state after a claim / replay commit, keeping
// every other field (field 6 mesh_expect is read by autocommit's OTA gate); tmp + rename, 0600. No file, or a
// malformed one, is left alone (boot.Run writes it at the next start).
func (s realSys) SetLastKnown(state string) error {
	f := filepath.Join(s.p.State, "prov-state")
	b, err := os.ReadFile(f)
	if err != nil {
		return err
	}
	fl := strings.Fields(strings.SplitN(string(b), "\n", 2)[0])
	if len(fl) < 6 {
		return fmt.Errorf("prov-state has %d fields", len(fl))
	}
	fl[2] = state
	t := f + ".helper"
	if err := os.WriteFile(t, []byte(strings.Join(fl, " ")+"\n"), 0o600); err != nil {
		return err
	}
	return os.Rename(t, f)
}

// CryptPassword: SHA-512 crypt in Go (shacrypt), salt from crypto/rand — no external command (§5.1).
func (s realSys) CryptPassword(pw string) (string, error) { return shacrypt.New512([]byte(pw)) }

const akPath = "/etc/dropbear/authorized_keys"

func (s realSys) AuthorizedKeys() ([]string, error) {
	b, err := os.ReadFile(akPath)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []string
	for _, l := range strings.Split(string(b), "\n") {
		t := strings.TrimSpace(l)
		if strings.HasPrefix(t, "ssh-") || strings.HasPrefix(t, "ecdsa-") || strings.HasPrefix(t, "sk-") {
			out = append(out, t)
		}
	}
	return out, nil
}

// keyLines: how many key lines authorized_keys holds (the boot "record created" log, 329-sshkeys-cut §3.3)
func keyLines() int {
	k, _ := realSys{}.AuthorizedKeys()
	return len(k)
}
func (s realSys) DevOpen() bool { return devOpen() }

// devOpenMarker / batconvergeMarkers: variables for the tests only.
var (
	devOpenMarker      = "/etc/batman-dev-open"
	batconvergeMarkers = []string{"/rom/etc/init.d/batconverge", "/etc/init.d/batconverge"}
)

// devOpen: the v1.6 dev-open marker is honoured only on a pre-#255 image; a #255 image (batconverge in /rom or /etc)
// ignores it — bench access is the bench rom's lab keys (#255 SL-2, 2026-12-01).
func devOpen() bool {
	for _, m := range batconvergeMarkers {
		if _, err := os.Lstat(m); err == nil {
			return false
		}
	}
	_, err := os.Stat(devOpenMarker)
	return err == nil
}

// DiagBundle: status + logs, never secrets (no uci wireless / shadow / identity).
func (s realSys) DiagBundle() ([]byte, error) {
	var b bytes.Buffer
	for _, c := range [][]string{{"halow-status"}, {"batman-slot", "verify"}, {"logread", "-l", "300"}} {
		_, out := run(nil, c[0], c[1:]...)
		fmt.Fprintf(&b, "=== %s\n%s\n", strings.Join(c, " "), out)
	}
	return b.Bytes(), nil
}
func (s realSys) RemoveMeshMarkers() error {
	for _, f := range []string{"mesh-expected", "mesh-joined"} {
		if err := os.Remove(filepath.Join(s.p.State, f)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}
func (s realSys) Now() time.Time { return time.Now() }

func lastLine(s string) string {
	l := strings.Split(strings.TrimSpace(s), "\n")
	return l[len(l)-1]
}

// ---- modes ---------------------------------------------------------------------------------------------------------

func main() {
	if len(os.Args) == 2 && os.Args[1] == "--version" {
		os.Exit(version(os.Stdout, "/etc/batman-build"))
	}
	logw, _ = syslog.New(syslog.LOG_DAEMON|syslog.LOG_INFO, "batman-provhelper")
	if os.Geteuid() != 0 {
		fmt.Fprintln(os.Stderr, "batman-provhelper: root only")
		os.Exit(2)
	}
	p := provstore.Default()
	args := os.Args[1:]
	mode := ""
	if len(args) > 0 {
		mode = args[0]
	}
	switch mode {
	case "--ota-gate": // SL-3 §9: batman-slot asks the running helper (rc 0 ok, 1 refused, 2 not reachable)
		os.Exit(otaGateClient(p.RunDir, os.Stdout))
	case "--version-ge": // #255 SL-7: <version> <floor X.Y.Z> — batman-slot's floor rules (release-only comparison)
		os.Exit(versionAnswer(os.Stdout, args[1:], release.FloorOK))
	case "--version-cmp": // #255 SL-7: <a> <b> — is a not older than b (whole versions)
		os.Exit(versionAnswer(os.Stdout, args[1:], release.CompareVersions))
	case "--converge":
		os.Exit(runConverge(p.RunDir))
	case "--stage1":
		os.Exit(runStage1(args[1:]))
	case "qr":
		os.Exit(qr(p))
	case "":
	default:
		fmt.Fprintln(os.Stderr, "usage: batman-provhelper [--converge | --stage1 <root> <work> | --ota-gate | --version-ge <v> <floor> | --version-cmp <a> <b> | qr | --version]")
		os.Exit(2)
	}
	daemon(p)
}

func qr(p provstore.Paths) int {
	// SL-3 S7: the claim window is this boot's settled R verdict (f1), not the v1 overlay record
	if code := settledCode(p.RunDir)(); code != "f1" {
		fmt.Fprintf(os.Stderr, "qr: not in the claim window (verdict %q)\n", code)
		return 1
	}
	ks, err := keystore.Load(p.Identity())
	if err != nil {
		return 1
	}
	sec, _ := os.ReadFile(filepath.Join(p.Identity(), "claim.secret"))
	b, _ := cbor.Encode(cbor.M(1, ks.DeviceID(), 2, sec))
	fmt.Println(hex.EncodeToString(b))
	return 0
}

// stayUp keeps the helper alive without serving anything. It must not be `select {}`: once the S89 goroutine has
// finished there is no other goroutine left, the Go runtime calls an empty select a deadlock and kills the process,
// and procd starts it again every five seconds (seen on bench node 47ee, 2026-12-04: 44 starts in 239 s).
func stayUp() {
	for {
		time.Sleep(time.Hour)
	}
}

func daemon(p provstore.Paths) {
	if seam.Marker != "" {
		logf("%s", seam.Marker)
	}
	seam.Arm(logf)      // the killpoint file is read once per daemon start (prov_test builds only)
	go runS89(p.RunDir) // #255: stage 2, converge retry, guardian start — independent of the identity below
	if chipBuildWithoutBackend {
		logf("chip build without its identity backend (#255 chip backend slice 1): making no identity, serving nothing")
		stayUp()
	}
	// SL-3 S7 D1: the identity is R's (/v2/identity/file); the overlay copy is rewritten from it before it is loaded
	if err := ensureIdentity(nodeIdentityDeps(p)); err != nil {
		logf("%v", err)
	}
	ks, err := keystore.Load(p.Identity())
	if err != nil {
		logf("no usable identity (%v): serving nothing", err)
		stayUp() // stay up for procd; health still matters
	}
	stop := make(chan struct{})
	trial := newTrialCache(5*time.Second, execIsTrial) // info.state key 5 + Committed() share it (254-p2-impl §1.3)
	n := node.New(p, ks, realSys{p}, logf)
	// #255 §5.2 / §11: state changes follow this boot's RUNDIR verdict (claim only on F1, none while pending / F5)
	n.R2Verdict = settledCode(p.RunDir)
	// SL-3: R is the state; the S89 report of a change committed in an earlier boot (docs/design/255-sl3-write-side.md)
	go wireR(n, p.RunDir, trial.Trial)
	// §3.7 / §3.8: the update verbs (not on a card without A/B slots: E_UNSUPPORTED)
	rb := &realBulk{netDir: sysClassNet}
	if ru := newRealUpdate(p, trial.Trial); ru != nil {
		n.SetUpdateSource(ru, ru)
		n.SetBulkSource(rb) // §3.8: the upload window and the poll's http field
	}
	h := &health.Env{
		BootID: bootID, Uptime: uptime, ReadInfo: health.ReadInfo, ReadAdv: health.ReadAdvInstances, BTDPid: btdPid,
		ScFile: "/var/lib/bluetooth/batman-sc", Out: filepath.Join(p.RunDir, "batman-prov.health"),
		Committed: func() bool { return !trial.Trial() },
		// §6.4 ble-ok: both slots' [pi4] section from the bootinfo cache (the helper never mounts a FAT, §3.7.3)
		ConfigOK: func() bool { return n.BootConfigSectionsOK() && coreFreqMinOK() }, BleOK: filepath.Join(p.State, "ble-ok"),
	}
	go h.Run(stop)
	if err := sock.PrepareDir(sockDir, provdGID); err != nil {
		logf("%v", err)
		os.Exit(1)
	}
	n.Health, n.TrialCached = h.Get, trial.Trial
	// 254-p3-impl §3.4: status.get's caches, refreshed in the background (only while an app asked in the last 10 min)
	n.SetStatusSource(node.StatusSource{HalowStatus: halowStatusJSON, UciStaged: uciStaged}) // no p5_saved on R (S7)
	n.SetSettingsSource(readSettings)                                                        // §3.3, ticked by the same ticker
	n.SetPeerSource(node.DefaultPeerSource())                                                // 254-app-team-status §4.1: status keys 8 / 9, sampled every 15 s
	go func() {
		tk := time.NewTicker(time.Second)
		defer tk.Stop()
		for {
			select {
			case <-stop:
				return
			case <-tk.C:
				n.StatusTick()
			}
		}
	}()
	go func() { // §3.7.4 the disarm rule + slot-info retries, §3.8.2 the upload deletion, §3.8.1 the HTTP firewall
		// check: at start, then every 4 s
		tick := func() { rb.check(); n.UpdateTick(); n.MaintTick() } // + SL-3 §10: maintenance mode's 24 h
		tick()
		tk := time.NewTicker(4 * time.Second)
		defer tk.Stop()
		for {
			select {
			case <-stop:
				return
			case <-tk.C:
				tick()
			}
		}
	}()
	if _, err := listenRoot(p.RunDir, n.RootHandler()); err != nil { // SL-3 §9: ota-gate (batman-slot fails closed without it)
		logf("root channel: %v", err)
	}
	sw := &stableWriter{path: filepath.Join(p.RunDir, "provd-stable")}
	srv := &sock.Server{Path: filepath.Join(sockDir, "helper.sock"), PeerUID: provdUID, GID: provdGID, Idle: 30 * time.Second, Log: logf,
		OnPeer: sw.onPeer}
	if err := srv.Listen(); err != nil {
		logf("listen: %v", err)
		os.Exit(1)
	}
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGTERM, syscall.SIGINT)
	go func() { <-sig; close(stop); srv.Close(); os.Exit(0) }()
	logf("serving")
	srv.ServeConns(func() sock.Handler { return n.NewConn() })
}

func btdPid() int {
	ents, _ := os.ReadDir("/proc")
	for _, e := range ents {
		pid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		b, _ := os.ReadFile(filepath.Join("/proc", e.Name(), "comm"))
		if strings.TrimSpace(string(b)) == "bluetoothd" {
			return pid
		}
	}
	return 0
}

// version prints "batman-provhelper <BATMAN_VERSION>" (from the image stamp) and, in a prov_test build, the marker on
// line 2. The preflight uses the exit status to tell a seam-capable image (rc 0) from an older one (usage, rc 2).
func version(w io.Writer, stamp string) int {
	v := "unknown"
	if b, err := os.ReadFile(stamp); err == nil {
		for l := range strings.Lines(string(b)) {
			l = strings.TrimSpace(l)
			if strings.HasPrefix(l, "BATMAN_VERSION=") {
				v = strings.TrimPrefix(l, "BATMAN_VERSION=")
			}
		}
	}
	fmt.Fprintln(w, "batman-provhelper "+v)
	if seam.Marker != "" {
		fmt.Fprintln(w, seam.Marker)
	}
	return 0
}

// nodeIdentityDeps: ensureIdentity on the node — the same helper.flock and RUNDIR mount point as the R writer (wireR),
// which starts after it.
func nodeIdentityDeps(p provstore.Paths) idDeps {
	lk := &helperLock{path: filepath.Join(p.RunDir, "helper.flock")}
	mnt := newP5Mount(converge.P5Dev, filepath.Join(p.RunDir, "p5w"), logf)
	return idDeps{
		overlay: p.Identity(), root: mnt.dir, lock: lk.lock,
		mountRO:  func() (func(), error) { return mnt.mount(false) },
		mountRW:  func() (func(), error) { return mnt.mount(true) },
		trial:    realSys{p}.IsTrial,
		generate: keystore.Generate,
		log:      logf,
	}
}

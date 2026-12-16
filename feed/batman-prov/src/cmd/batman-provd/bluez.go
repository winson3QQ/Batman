package main

// The BLE side (254-p2-impl §4.1, §4.4): one GATT application (service + RX / TX / CTRL / STATUS) and one
// LEAdvertisement1, over the system bus at a fixed path (no /var in the jail, F-P30). The only BlueZ methods called
// are the eight the dbus policy allows (§4.7). Every exported method checks the caller is org.bluez's unique name.

import (
	"crypto/rand"
	"errors"
	"fmt"
	"math/big"
	"os"
	"sync"
	"syscall"
	"time"

	"github.com/godbus/dbus/v5"
	"github.com/godbus/dbus/v5/prop"

	"batman-prov/proto"
	"batman-prov/provd"
)

const (
	busAddr   = "unix:path=/tmp/run/dbus/system_bus_socket"
	bluez     = "org.bluez"
	adapter   = dbus.ObjectPath("/org/bluez/hci0")
	appPath   = dbus.ObjectPath("/org/batman/provd")
	svcPath   = appPath + "/service0"
	advPath   = appPath + "/adv0"
	SvcUUID   = "540aa38c-0086-4d58-a9c0-c7c9d1e1bd42" // D4 (254-p2-impl §4.1)
	rxUUID    = "540aa38c-0086-4d59-a9c0-c7c9d1e1bd42"
	txUUID    = "540aa38c-0086-4d5a-a9c0-c7c9d1e1bd42"
	ctrlUUID  = "540aa38c-0086-4d5b-a9c0-c7c9d1e1bd42"
	statUUID  = "540aa38c-0086-4d5c-a9c0-c7c9d1e1bd42"
	errFailed = "org.freedesktop.DBus.Error.Failed" // -> ATT 0x0E (F-P16)
	errDenied = "org.freedesktop.DBus.Error.AccessDenied"
	rpaBase   = 900 * time.Second
	advUUIDAD = 18 // BlueZ's AD for one 128-bit service UUID list: len(1) type(1) uuid(16)
	advMfrAD  = 10 // #329 Manufacturer Data AD: len(1) type(1) company id(2) nonce(3) tag(3)
	advFlags  = 3  // the Flags AD BlueZ adds (F-P11)
	advIDWait = 2 * time.Second
	advMax    = 31
)

type bleSide struct {
	srv  *provd.Server
	te   provd.TestEnv
	logf func(string, ...any)

	// #329 seams (tests replace them): advID asks the helper for nonce ‖ tag; adv, when set, stands in for the
	// advertisement's D-Bus calls
	advID func() ([]byte, error)
	adv   advAPI

	mu        sync.Mutex
	conn      *dbus.Conn
	advProps  *advProps // the advertisement's properties on conn: written and read together with conn
	bluezName string
	appOK     bool
	advOn     bool
	links     map[dbus.ObjectPath]*bleLink
	devConn   map[dbus.ObjectPath]*devEnt // Device1.Connected as BlueZ reports it (a link without Acquire*, e.g. a STATUS read)
	nextRPA   time.Time
	foreign   int
	advAt     time.Time // last register / withdraw
	lastWhy   string
	quit      chan struct{}
	kickc     chan struct{}
}

func newBLE(srv *provd.Server, te provd.TestEnv, logf func(string, ...any)) *bleSide {
	return &bleSide{srv: srv, te: te, logf: logf, links: map[dbus.ObjectPath]*bleLink{}, devConn: map[dbus.ObjectPath]*devEnt{},
		advID: func() ([]byte, error) { return srv.AdvID(advIDWait) },
		quit:  make(chan struct{}),
		kickc: make(chan struct{}, 1)}
}

// advAPI is what register / withdraw do to the advertisement (#329): the ManufacturerData property and the two
// LEAdvertisingManager1 calls. busAdv is the real one: one bus connection and that connection's property handle.
type advAPI interface {
	SetMfr(map[uint16]dbus.Variant)
	Register() error
	Unregister()
}

type busAdv struct {
	c *dbus.Conn
	p *advProps
}

func (a busAdv) SetMfr(m map[uint16]dbus.Variant) { a.p.setMfr(m) }

// advProps answers org.freedesktop.DBus.Properties for the advertisement. It is our own type because godbus's
// prop.Properties stores a map INTO the one it holds (dbus.Store -> storeMapIntoMap: keys are added or overwritten,
// never removed), so setting an empty ManufacturerData left the last identifier in place and BlueZ kept sending it
// (seen on a node, 2026-12-05: after an owner reset the advertisement still carried the old owner's field, with
// "adv field id=0" in the log). setMfr replaces the whole value.
type advProps struct {
	mu  sync.Mutex
	mfr map[uint16]dbus.Variant
}

const advIface = "org.bluez.LEAdvertisement1"

func (a *advProps) setMfr(m map[uint16]dbus.Variant) {
	c := make(map[uint16]dbus.Variant, len(m))
	for k, v := range m {
		c[k] = v
	}
	a.mu.Lock()
	a.mfr = c
	a.mu.Unlock()
}

func (a *advProps) all() map[string]dbus.Variant {
	a.mu.Lock()
	defer a.mu.Unlock()
	c := make(map[uint16]dbus.Variant, len(a.mfr))
	for k, v := range a.mfr {
		c[k] = v
	}
	return map[string]dbus.Variant{"Type": dbus.MakeVariant("peripheral"), "ServiceUUIDs": dbus.MakeVariant([]string{SvcUUID}),
		"Discoverable": dbus.MakeVariant(false), "ManufacturerData": dbus.MakeVariant(c)}
}

func (a *advProps) GetAll(iface string) (map[string]dbus.Variant, *dbus.Error) {
	if iface != advIface {
		return nil, prop.ErrIfaceNotFound
	}
	return a.all(), nil
}

func (a *advProps) Get(iface, name string) (dbus.Variant, *dbus.Error) {
	if iface != advIface {
		return dbus.Variant{}, prop.ErrIfaceNotFound
	}
	v, ok := a.all()[name]
	if !ok {
		return dbus.Variant{}, prop.ErrPropNotFound
	}
	return v, nil
}

// Set: nothing on the bus writes the advertisement.
func (a *advProps) Set(iface, name string, v dbus.Variant) *dbus.Error { return prop.ErrReadOnly }
func (a busAdv) Register() error {
	return a.c.Object(bluez, adapter).Call("org.bluez.LEAdvertisingManager1.RegisterAdvertisement", 0, advPath,
		map[string]dbus.Variant{}).Err
}
func (a busAdv) Unregister() {
	a.c.Object(bluez, adapter).Call("org.bluez.LEAdvertisingManager1.UnregisterAdvertisement", 0, advPath)
}

// advNow: the advertisement of the current bus connection (nil without one) and advOn, read in one section.
func (b *bleSide) advNow() (advAPI, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.adv != nil {
		return b.adv, b.advOn
	}
	if b.conn == nil {
		return nil, b.advOn
	}
	return busAdv{b.conn, b.advProps}, b.advOn
}

// preflight: the ADV length self-check (§4.4) — only our own program error; the kernel patch is the real guard.
func (b *bleSide) preflight() int {
	n := advUUIDAD + advMfrAD
	if b.te.AdvLenTest > 0 {
		n = b.te.AdvLenTest
	}
	if n+advFlags > advMax {
		b.logf("adv: payload would be %d B (max %d)", n, advMax-advFlags)
		return 3
	}
	return 0
}

func jitter(lo, hi int) time.Duration {
	v, _ := rand.Int(rand.Reader, big.NewInt(int64(hi-lo+1)))
	return time.Duration(lo+int(v.Int64())) * time.Second
}

// ---- exported objects ------------------------------------------------------------------------------------------

type gattObj struct {
	b    *bleSide
	kind string // rx / tx / ctrl / status
}

func (b *bleSide) fromBluez(sender dbus.Sender) *dbus.Error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.bluezName == "" || string(sender) != b.bluezName {
		return dbus.NewError(errDenied, []any{"not org.bluez"})
	}
	return nil
}

func devOf(opts map[string]dbus.Variant) dbus.ObjectPath {
	if v, ok := opts["device"]; ok {
		if p, ok := v.Value().(dbus.ObjectPath); ok {
			return p
		}
	}
	return ""
}

func mtuOf(opts map[string]dbus.Variant) int {
	if v, ok := opts["mtu"]; ok {
		if m, ok := v.Value().(uint16); ok {
			return int(m)
		}
	}
	return 23
}

func (g *gattObj) ReadValue(sender dbus.Sender, opts map[string]dbus.Variant) ([]byte, *dbus.Error) {
	if e := g.b.fromBluez(sender); e != nil {
		return nil, e
	}
	switch g.kind {
	case "ctrl":
		return provd.Ctrl(), nil
	case "status":
		if v, ok := g.b.srv.Status(); ok {
			return v, nil
		}
	}
	return nil, dbus.NewError(errFailed, nil) // not fresh: an error, never a guess (§4.1)
}

func (g *gattObj) WriteValue(sender dbus.Sender, value []byte, opts map[string]dbus.Variant) *dbus.Error {
	if e := g.b.fromBluez(sender); e != nil {
		return e
	}
	if g.kind != "rx" {
		return dbus.NewError("org.bluez.Error.NotSupported", nil)
	}
	l := g.b.link(devOf(opts))
	if l == nil {
		return dbus.NewError(errFailed, nil)
	}
	l.push(append([]byte(nil), value...))
	return nil
}

func seqpair() (mine *os.File, theirs int, err error) {
	fds, err := syscall.Socketpair(syscall.AF_UNIX, syscall.SOCK_SEQPACKET|syscall.SOCK_CLOEXEC, 0)
	if err != nil {
		return nil, -1, err
	}
	return os.NewFile(uintptr(fds[0]), "ble"), fds[1], nil
}

// closeLater: our copy of the end handed to BlueZ must go once the reply carried it, or the far end never sees HUP
func closeLater(fd int) { time.AfterFunc(5*time.Second, func() { syscall.Close(fd) }) }

func (g *gattObj) AcquireWrite(sender dbus.Sender, opts map[string]dbus.Variant) (dbus.UnixFD, uint16, *dbus.Error) {
	if e := g.b.fromBluez(sender); e != nil {
		return -1, 0, e
	}
	l := g.b.link(devOf(opts))
	if g.kind != "rx" || l == nil {
		return -1, 0, dbus.NewError(errFailed, nil)
	}
	mine, theirs, err := seqpair()
	if err != nil {
		return -1, 0, dbus.NewError(errFailed, nil)
	}
	l.setRX(mine)
	closeLater(theirs)
	return dbus.UnixFD(theirs), uint16(mtuOf(opts)), nil
}

func (g *gattObj) AcquireNotify(sender dbus.Sender, opts map[string]dbus.Variant) (dbus.UnixFD, uint16, *dbus.Error) {
	if e := g.b.fromBluez(sender); e != nil {
		return -1, 0, e
	}
	l := g.b.link(devOf(opts))
	if g.kind != "tx" || l == nil {
		return -1, 0, dbus.NewError("org.bluez.Error.NotSupported", nil)
	}
	mine, theirs, err := seqpair()
	if err != nil {
		l.Close()
		return -1, 0, dbus.NewError("org.bluez.Error.NotSupported", nil)
	}
	l.setTX(mine, mtuOf(opts))
	closeLater(theirs)
	return dbus.UnixFD(theirs), uint16(mtuOf(opts)), nil
}

// StartNotify: only AcquireNotify is supported (the notify socket has back-pressure, D-Bus notifications do not)
func (g *gattObj) StartNotify(sender dbus.Sender) *dbus.Error {
	return dbus.NewError("org.bluez.Error.NotSupported", nil)
}
func (g *gattObj) StopNotify(sender dbus.Sender) *dbus.Error { return nil }

type advObj struct{ b *bleSide }

func (a *advObj) Release(sender dbus.Sender) *dbus.Error {
	if e := a.b.fromBluez(sender); e != nil {
		return e
	}
	a.b.mu.Lock()
	a.b.advOn = false
	a.b.mu.Unlock()
	return nil
}

type objMgr struct {
	b    *bleSide
	objs map[dbus.ObjectPath]map[string]map[string]dbus.Variant
}

func (o *objMgr) GetManagedObjects(sender dbus.Sender) (map[dbus.ObjectPath]map[string]map[string]dbus.Variant, *dbus.Error) {
	if e := o.b.fromBluez(sender); e != nil {
		return nil, e
	}
	return o.objs, nil
}

func (b *bleSide) export(c *dbus.Conn) (*advProps, error) {
	chars := []struct {
		kind, uuid string
		flags      []string
		extra      map[string]any
	}{
		{"rx", rxUUID, []string{"write-without-response"}, map[string]any{"WriteAcquired": false}},
		{"tx", txUUID, []string{"notify"}, map[string]any{"NotifyAcquired": false}},
		{"ctrl", ctrlUUID, []string{"read"}, nil},
		{"status", statUUID, []string{"read"}, nil},
	}
	if b.te.GattEncryptCtrl {
		chars[2].flags = []string{"encrypt-read"} // the v1.6 GATT unit's negative control (h23 §4.8.3)
	}
	om := &objMgr{b: b, objs: map[dbus.ObjectPath]map[string]map[string]dbus.Variant{}}
	sp := map[string]*prop.Prop{"UUID": {Value: SvcUUID}, "Primary": {Value: true}}
	if _, err := prop.Export(c, svcPath, prop.Map{"org.bluez.GattService1": sp}); err != nil {
		return nil, err
	}
	om.objs[svcPath] = map[string]map[string]dbus.Variant{"org.bluez.GattService1": {
		"UUID": dbus.MakeVariant(SvcUUID), "Primary": dbus.MakeVariant(true)}}
	for i, ch := range chars {
		p := dbus.ObjectPath(fmt.Sprintf("%s/char%d", svcPath, i))
		props := map[string]*prop.Prop{"UUID": {Value: ch.uuid}, "Service": {Value: svcPath}, "Flags": {Value: ch.flags}}
		vm := map[string]dbus.Variant{"UUID": dbus.MakeVariant(ch.uuid), "Service": dbus.MakeVariant(svcPath),
			"Flags": dbus.MakeVariant(ch.flags)}
		for k, v := range ch.extra {
			props[k] = &prop.Prop{Value: v}
			vm[k] = dbus.MakeVariant(v)
		}
		if err := c.Export(&gattObj{b: b, kind: ch.kind}, p, "org.bluez.GattCharacteristic1"); err != nil {
			return nil, err
		}
		if _, err := prop.Export(c, p, prop.Map{"org.bluez.GattCharacteristic1": props}); err != nil {
			return nil, err
		}
		om.objs[p] = map[string]map[string]dbus.Variant{"org.bluez.GattCharacteristic1": vm}
	}
	if err := c.Export(om, appPath, "org.freedesktop.DBus.ObjectManager"); err != nil {
		return nil, err
	}
	// the advertisement: the UUID list, not discoverable, and ManufacturerData (a{qv}): empty = no field (21 B with
	// BlueZ's Flags) or the #329 identifier (31 B). register() is its only writer; no change signal (§4.4)
	ap := &advProps{}
	if err := c.Export(&advObj{b: b}, advPath, advIface); err != nil {
		return nil, err
	}
	return ap, c.Export(ap, advPath, "org.freedesktop.DBus.Properties")
}

// ---- links ---------------------------------------------------------------------------------------------------

// bleLink is one connected phone: RX frames from the AcquireWrite socket (or WriteValue), TX frames to the
// AcquireNotify socket.
type bleLink struct {
	b      *bleSide
	dev    dbus.ObjectPath
	in     chan []byte
	mu     sync.Mutex
	rx, tx *os.File
	mtu    int
	txOK   chan struct{}
	gone   chan struct{}
	closed bool
}

func (b *bleSide) link(dev dbus.ObjectPath) *bleLink {
	if dev == "" {
		return nil
	}
	b.mu.Lock()
	l, ok := b.links[dev]
	if ok {
		b.mu.Unlock()
		return l
	}
	l = &bleLink{b: b, dev: dev, in: make(chan []byte, 64), txOK: make(chan struct{}), gone: make(chan struct{})}
	b.links[dev] = l
	b.mu.Unlock()
	b.withdraw("connect")
	if b.srv.Accept(l) == nil {
		l.Close()
		return nil
	}
	return l
}

func (l *bleLink) push(f []byte) {
	select {
	case l.in <- f:
	case <-l.gone:
	}
}

func (l *bleLink) watch(f *os.File, deliver bool) {
	buf := make([]byte, provd.MaxFrame+1)
	for {
		n, err := f.Read(buf)
		if err != nil || n == 0 {
			l.Close() // HUP: BlueZ dropped the ATT link (F-P16)
			return
		}
		if deliver {
			l.push(append([]byte(nil), buf[:n]...))
		}
	}
}

func (l *bleLink) setRX(f *os.File) {
	l.mu.Lock()
	old := l.rx
	l.rx = f
	l.mu.Unlock()
	if old != nil {
		old.Close()
	}
	go l.watch(f, true)
}

func (l *bleLink) setTX(f *os.File, mtu int) {
	l.mu.Lock()
	first := l.tx == nil
	l.tx, l.mtu = f, mtu
	l.mu.Unlock()
	if first {
		close(l.txOK)
	}
	go l.watch(f, false) // nothing is ever read from it: EOF = gone
}

func (l *bleLink) ReadFrame() ([]byte, error) {
	select {
	case f := <-l.in:
		return f, nil
	case <-l.gone:
		return nil, errors.New("ble: link gone")
	}
}

func (l *bleLink) WriteFrame(f []byte) error {
	select {
	case <-l.txOK:
	case <-l.gone:
		return errors.New("ble: link gone")
	case <-time.After(5 * time.Second):
		return errors.New("ble: no AcquireNotify")
	}
	l.mu.Lock()
	tx := l.tx
	l.mu.Unlock()
	_, err := tx.Write(f)
	return err
}

func (l *bleLink) FrameLimit() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.mtu > 3 {
		return min(provd.OutFrame, l.mtu-3)
	}
	return 20
}

func (l *bleLink) Kind() string { return "ble" }

// Close: drop the sockets and ask BlueZ to disconnect the device (async; the session is already over)
func (l *bleLink) Close() {
	l.mu.Lock()
	if l.closed {
		l.mu.Unlock()
		return
	}
	l.closed = true
	if l.rx != nil {
		l.rx.Close()
	}
	if l.tx != nil {
		l.tx.Close()
	}
	close(l.gone)
	l.mu.Unlock()
	b := l.b
	b.mu.Lock()
	if b.links[l.dev] == l {
		delete(b.links, l.dev)
	}
	if e := b.devConn[l.dev]; e != nil {
		e.since, e.logged = time.Now(), false
	}
	c := b.conn
	b.mu.Unlock()
	if c != nil {
		go c.Object(bluez, l.dev).Call("org.bluez.Device1.Disconnect", 0)
	}
	b.kick()
}

// ---- lifecycle -------------------------------------------------------------------------------------------------

func (b *bleSide) kick() {
	select {
	case b.kickc <- struct{}{}:
	default:
	}
}

func (b *bleSide) stop() {
	b.withdraw("stop")
	b.mu.Lock()
	ls := make([]*bleLink, 0, len(b.links))
	for _, l := range b.links {
		ls = append(ls, l)
	}
	b.mu.Unlock()
	for _, l := range ls {
		l.Close()
	}
	select {
	case <-b.quit:
	default:
		close(b.quit)
	}
}

// connect: bus, BlueZ owner, exported objects, signal matches. Retried with backoff by run.
func (b *bleSide) connect() error {
	c, err := dbus.Dial(busAddr)
	if err != nil {
		return err
	}
	if err := c.Auth(nil); err != nil {
		c.Close()
		return err
	}
	if err := c.Hello(); err != nil {
		c.Close()
		return err
	}
	ap, err := b.export(c)
	if err != nil {
		c.Close()
		return err
	}
	c.AddMatchSignal(dbus.WithMatchInterface("org.freedesktop.DBus"), dbus.WithMatchMember("NameOwnerChanged"),
		dbus.WithMatchArg(0, bluez))
	c.AddMatchSignal(dbus.WithMatchInterface("org.freedesktop.DBus.ObjectManager"), dbus.WithMatchSender(bluez))
	// §4.4: a connection withdraws the advertisement — also one that never acquires RX / TX (a STATUS read)
	c.AddMatchSignal(dbus.WithMatchInterface("org.freedesktop.DBus.Properties"), dbus.WithMatchMember("PropertiesChanged"),
		dbus.WithMatchSender(bluez), dbus.WithMatchArg(0, "org.bluez.Device1"))
	b.mu.Lock()
	b.conn, b.advProps, b.appOK, b.advOn = c, ap, false, false
	b.mu.Unlock()
	b.refreshOwner()
	return nil
}

func (b *bleSide) refreshOwner() {
	b.mu.Lock()
	c := b.conn
	b.mu.Unlock()
	var owner string
	if c != nil {
		c.BusObject().Call("org.freedesktop.DBus.GetNameOwner", 0, bluez).Store(&owner)
	}
	b.mu.Lock()
	if owner != b.bluezName {
		b.appOK, b.advOn = false, false // a new bluetoothd knows neither
		b.resetDevs()
	}
	b.bluezName = owner
	b.mu.Unlock()
}

// adapterOK: Adapter1 exists, not Pairable, not Discoverable (§4.4 preconditions besides the health line)
func (b *bleSide) adapterOK() bool {
	b.mu.Lock()
	c := b.conn
	b.mu.Unlock()
	if c == nil {
		return false
	}
	o := c.Object(bluez, adapter)
	var pair, disc bool
	if o.Call("org.freedesktop.DBus.Properties.Get", 0, "org.bluez.Adapter1", "Pairable").Store(&pair) != nil {
		return false
	}
	if o.Call("org.freedesktop.DBus.Properties.Get", 0, "org.bluez.Adapter1", "Discoverable").Store(&disc) != nil {
		return false
	}
	return !pair && !disc
}

// staleLinks disconnects every LE link BlueZ still lists as connected that is not one of ours (a provd restart does
// not drop them, and the kernel may refuse a connectable advertisement while a peripheral link exists, F-P41).
func (b *bleSide) staleLinks() {
	b.mu.Lock()
	c := b.conn
	b.mu.Unlock()
	if c == nil {
		return
	}
	n := 0
	for round := 0; round < 3; round++ {
		var objs map[dbus.ObjectPath]map[string]map[string]dbus.Variant
		if c.Object(bluez, "/").Call("org.freedesktop.DBus.ObjectManager.GetManagedObjects", 0).Store(&objs) != nil {
			return
		}
		var todo []dbus.ObjectPath
		for p, ifs := range objs {
			d, ok := ifs["org.bluez.Device1"]
			if !ok {
				continue
			}
			if v, ok := d["Connected"]; ok && v.Value() == true {
				b.mu.Lock()
				_, ours := b.links[p]
				b.mu.Unlock()
				if !ours {
					todo = append(todo, p)
				}
			}
		}
		if len(todo) == 0 {
			break
		}
		var wg sync.WaitGroup
		for _, p := range todo {
			wg.Add(1)
			go func(p dbus.ObjectPath) {
				defer wg.Done()
				call := c.Object(bluez, p).Go("org.bluez.Device1.Disconnect", 0, make(chan *dbus.Call, 1))
				select { // async in BlueZ: 2 s timer, the reply when Connected turns false; none for an already-gone one
				case <-call.Done:
				case <-time.After(5 * time.Second):
				}
			}(p)
			n++
		}
		wg.Wait()
	}
	if n > 0 {
		b.logf("provd: disconnected %d stale link(s)", n)
	}
}

func (b *bleSide) registerApp() error {
	b.mu.Lock()
	c := b.conn
	b.mu.Unlock()
	err := c.Object(bluez, adapter).Call("org.bluez.GattManager1.RegisterApplication", 0, appPath,
		map[string]dbus.Variant{}).Err
	if err == nil {
		b.mu.Lock()
		b.appOK = true
		b.mu.Unlock()
	}
	return err
}

func (b *bleSide) register(why string) {
	a, on := b.advNow()
	if on || a == nil {
		return
	}
	b.staleLinks()
	b.mu.Lock()
	n, k := b.countLocked(time.Now())
	b.mu.Unlock()
	b.logStale(k)
	if n > 0 {
		return
	}
	// #329: every registration carries a new identifier from the helper, or none (never an old one). Any helper
	// error -> no field, and nothing is scheduled: the next ordinary registration asks again.
	mfr, field := map[uint16]dbus.Variant{}, "id=1"
	if b.te.AdvIDOff {
		field = "id=0 why=off"
	} else if id, err := b.advID(); err != nil {
		field = "id=0 why=helper"
	} else {
		mfr[proto.AdvCID] = dbus.MakeVariant(id)
	}
	a.SetMfr(mfr)
	if err := a.Register(); err != nil {
		b.logLimit("register", fmt.Sprintf("provd: adv register failed: %v", err))
		if len(mfr) == 0 {
			return
		}
		// refused with the field, whatever the error: once more without it (the node never stays silent for it)
		a.SetMfr(map[uint16]dbus.Variant{})
		if err := a.Register(); err != nil {
			b.logLimit("register", fmt.Sprintf("provd: adv register failed: %v", err))
			return
		}
		field = "id=0 why=register"
	}
	b.mu.Lock()
	b.advOn, b.nextRPA, b.advAt = true, time.Now().Add(rpaBase+jitter(30, 120)), time.Now()
	b.mu.Unlock()
	b.logf("provd: adv field %s", field)
	b.logf("provd: adv registered reason=%s", why)
}

func (b *bleSide) withdraw(why string) {
	a, on := b.advNow()
	b.mu.Lock()
	b.advOn = false
	if on {
		b.advAt = time.Now()
	}
	b.mu.Unlock()
	if !on || a == nil {
		return
	}
	a.Unregister()
	b.logf("provd: adv withdrawn reason=%s", why)
}

func (b *bleSide) logLimit(key, line string) {
	b.mu.Lock()
	same := b.lastWhy == key+line
	b.lastWhy = key + line
	b.mu.Unlock()
	if !same {
		b.logf("%s", line)
	}
}

// run keeps the BLE side converged: bus up, app registered, advertisement on exactly when the health preconditions
// hold, no link is open and the server is ready (§4.4).
func (b *bleSide) run() {
	back := time.Second
	var sig chan *dbus.Signal
	lastReason := "start"
	for {
		b.mu.Lock()
		c := b.conn
		b.mu.Unlock()
		if c == nil || !c.Connected() {
			if err := b.connect(); err != nil {
				b.logLimit("bus", fmt.Sprintf("provd: backoff %ds reason=bus (%v)", int(back/time.Second), err))
				select {
				case <-b.quit:
					return
				case <-time.After(back):
				}
				if back *= 2; back > 60*time.Second {
					back = 60 * time.Second
				}
				continue
			}
			back = time.Second
			sig = make(chan *dbus.Signal, 32)
			b.mu.Lock()
			b.conn.Signal(sig)
			b.mu.Unlock()
		}
		b.converge(&lastReason)
		select {
		case <-b.quit:
			return
		case s := <-sig:
			if s != nil && (s.Name == "org.freedesktop.DBus.Properties.PropertiesChanged" ||
				s.Name == "org.freedesktop.DBus.ObjectManager.InterfacesAdded" ||
				s.Name == "org.freedesktop.DBus.ObjectManager.InterfacesRemoved") {
				b.deviceChanged(s)
			}
			if s != nil && s.Name == "org.freedesktop.DBus.NameOwnerChanged" {
				b.refreshOwner()
				b.mu.Lock()
				gone := b.bluezName == ""
				b.mu.Unlock()
				if gone {
					b.logf("provd: adv withdrawn reason=bluetoothd")
				} else {
					lastReason = "bluetoothd"
				}
			}
		case <-b.srv.Changed():
		case <-b.kickc:
		case <-time.After(5 * time.Second):
		}
	}
}

// deviceChanged records Device1.Connected from org.bluez's own signals (any other sender is ignored: a local process
// must not be able to pause the advertisement by faking it). A device BlueZ creates for an incoming connection
// reports Connected=true only inside InterfacesAdded: gdbus folds a property change of an interface not yet announced
// into that signal (bluez-5.72 gdbus/object.c:1765, src/device.c:3271) — 04, 2026-10-31.
func (b *bleSide) deviceChanged(s *dbus.Signal) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if string(s.Sender) != b.bluezName || len(s.Body) < 2 {
		return
	}
	set := func(p dbus.ObjectPath, props map[string]dbus.Variant) {
		if v, ok := props["Connected"]; ok {
			if on, _ := v.Value().(bool); on {
				if b.devConn[p] == nil {
					b.devConn[p] = &devEnt{since: time.Now()}
				}
			} else {
				delete(b.devConn, p)
			}
		}
	}
	switch s.Name {
	case "org.freedesktop.DBus.Properties.PropertiesChanged":
		if iface, _ := s.Body[0].(string); iface != "org.bluez.Device1" {
			return
		}
		ch, _ := s.Body[1].(map[string]dbus.Variant)
		set(s.Path, ch)
	case "org.freedesktop.DBus.ObjectManager.InterfacesAdded":
		p, _ := s.Body[0].(dbus.ObjectPath)
		ifs, _ := s.Body[1].(map[string]map[string]dbus.Variant)
		if d, ok := ifs["org.bluez.Device1"]; ok {
			set(p, d)
		}
	case "org.freedesktop.DBus.ObjectManager.InterfacesRemoved":
		p, _ := s.Body[0].(dbus.ObjectPath)
		l, _ := s.Body[1].([]string)
		for _, i := range l {
			if i == "org.bluez.Device1" {
				delete(b.devConn, p)
			}
		}
	}
	select {
	case b.kickc <- struct{}{}:
	default:
	}
}

func (b *bleSide) converge(reason *string) {
	b.mu.Lock()
	name, appOK, advOn, next := b.bluezName, b.appOK, b.advOn, b.nextRPA
	nlinks, k := b.countLocked(time.Now())
	b.mu.Unlock()
	b.logStale(k)
	if name == "" {
		return // bluetoothd not on the bus: wait for NameOwnerChanged
	}
	ok, why := b.srv.HealthOK()
	if ok && !b.adapterOK() {
		ok, why = false, "health"
	}
	if !appOK && ok {
		b.staleLinks()
		if err := b.registerApp(); err != nil {
			b.logLimit("app", fmt.Sprintf("provd: GATT register failed: %v", err))
			return
		}
	}
	// foreign instances (root btmgmt / bluetoothctl advertise): log, do not act (L68)
	mine := 0
	if advOn {
		mine = 1
	}
	b.mu.Lock()
	since := b.advAt.Add(2 * time.Second) // the kernel count of a register / withdraw in flight is not foreign
	b.mu.Unlock()
	if k := b.srv.KernelInstances(since); k > mine {
		b.mu.Lock()
		changed := b.foreign != k-mine
		b.foreign = k - mine
		b.mu.Unlock()
		if changed {
			b.logf("provd: %d foreign advertising instance(s) on hci0 (not provd's)", k-mine)
		}
	}
	switch {
	case !ok:
		if advOn {
			b.withdraw(why)
			*reason = why
		}
	case nlinks > 0 || b.srv.Sessions() > 0:
		if advOn {
			b.withdraw("connect")
		}
		*reason = "disconnect"
	case advOn && time.Now().After(next):
		b.withdraw("rpa_timeout") // re-register so an expired RPA is really replaced (F-P17)
		b.register("rpa_timeout")
	case !advOn:
		b.register(*reason)
	}
}

// ---- N1: a connected device with no session stops counting after linkGrace (#329) ------------------------------

const linkGrace = 30 * time.Second

type devEnt struct {
	since  time.Time // Connected turned true, or the device's link was closed
	logged bool      // the "link without session" line was written for this stale period
}

// resetDevs: b.mu held
func (b *bleSide) resetDevs() { b.devConn = map[dbus.ObjectPath]*devEnt{} }

// liveLinks: n = devices with a link + devices BlueZ reports connected that have no link and are younger than
// linkGrace (each device once); stale = connected, no link, older.
func liveLinks(links map[dbus.ObjectPath]*bleLink, devConn map[dbus.ObjectPath]*devEnt, now time.Time) (n int, stale []dbus.ObjectPath) {
	n = len(links)
	for p, e := range devConn {
		if _, ok := links[p]; ok {
			continue
		}
		if now.Sub(e.since) < linkGrace {
			n++
		} else {
			stale = append(stale, p)
		}
	}
	return n, stale
}

// countLocked (b.mu held): liveLinks, and marks each stale entry not yet logged; returns how many it marked
func (b *bleSide) countLocked(now time.Time) (n, marked int) {
	n, stale := liveLinks(b.links, b.devConn, now)
	for _, p := range stale {
		if e := b.devConn[p]; !e.logged {
			e.logged = true
			marked++
		}
	}
	return n, marked
}

func (b *bleSide) logStale(k int) {
	for ; k > 0; k-- {
		b.logf("provd: link without session for 30 s")
	}
}

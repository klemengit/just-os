package wifi

import (
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/godbus/dbus/v5"
)

const (
	nmDest     = "org.freedesktop.NetworkManager"
	nmPath     = dbus.ObjectPath("/org/freedesktop/NetworkManager")
	nmSettings = dbus.ObjectPath("/org/freedesktop/NetworkManager/Settings")
	ifDev      = "org.freedesktop.NetworkManager.Device"
	ifWifi     = "org.freedesktop.NetworkManager.Device.Wireless"
	ifAP       = "org.freedesktop.NetworkManager.AccessPoint"
	ifConn     = "org.freedesktop.NetworkManager.Settings.Connection"
	ifIP4      = "org.freedesktop.NetworkManager.IP4Config"
	ifProps    = "org.freedesktop.DBus.Properties"

	devEthernet = 1
	devWifi     = 2
	stActivated = 100
	stFailed    = 120
)

type devChange struct{ state, reason uint32 }

// NM talks to NetworkManager over the system D-Bus.
type NM struct {
	bus *dbus.Conn
	ev  chan struct{}

	mu      sync.Mutex
	dev     dbus.ObjectPath
	saved   map[string]dbus.ObjectPath // SSID -> connection path
	last    State
	waiters map[chan devChange]struct{}
	watched bool
}

func NewNM() (*NM, error) {
	bus, err := dbus.SystemBus()
	if err != nil {
		return nil, err
	}
	return &NM{bus: bus, ev: make(chan struct{}, 1), waiters: map[chan devChange]struct{}{}}, nil
}

func (n *NM) obj(p dbus.ObjectPath) dbus.BusObject { return n.bus.Object(nmDest, p) }

func (n *NM) props(p dbus.ObjectPath, iface string) (map[string]dbus.Variant, error) {
	var m map[string]dbus.Variant
	err := n.obj(p).Call(ifProps+".GetAll", 0, iface).Store(&m)
	return m, err
}

func u32(v dbus.Variant) uint32 { x, _ := v.Value().(uint32); return x }

// findDevice returns the first Wi-Fi device path (cached).
func (n *NM) findDevice() (dbus.ObjectPath, error) {
	n.mu.Lock()
	d := n.dev
	n.mu.Unlock()
	if d != "" {
		return d, nil
	}
	var devs []dbus.ObjectPath
	if err := n.obj(nmPath).Call(nmDest+".GetDevices", 0).Store(&devs); err != nil {
		return "", err
	}
	for _, p := range devs {
		v, err := n.obj(p).GetProperty(ifDev + ".DeviceType")
		if err == nil && u32(v) == devWifi {
			n.mu.Lock()
			n.dev = p
			n.mu.Unlock()
			return p, nil
		}
	}
	return "", nil
}

func (n *NM) loadSaved() map[string]dbus.ObjectPath {
	var conns []dbus.ObjectPath
	if err := n.obj(nmSettings).Call(nmDest+".Settings.ListConnections", 0).Store(&conns); err != nil {
		return nil
	}
	res := make([]struct {
		ssid string
		ok   bool
	}, len(conns))
	var wg sync.WaitGroup
	for i, p := range conns {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var s map[string]map[string]dbus.Variant
			if n.obj(p).Call(ifConn+".GetSettings", 0).Store(&s) != nil {
				return
			}
			if t, _ := s["connection"]["type"].Value().(string); t != "802-11-wireless" {
				return
			}
			if b, ok := s["802-11-wireless"]["ssid"].Value().([]byte); ok {
				res[i].ssid, res[i].ok = string(b), true
			}
		}()
	}
	wg.Wait()
	m := map[string]dbus.ObjectPath{}
	for i, r := range res {
		if r.ok {
			m[r.ssid] = conns[i]
		}
	}
	return m
}

func secOf(flags, wpa, rsn uint32) Sec {
	const (
		privacy = 0x1
		psk     = 0x100
		x8021   = 0x200
		sae     = 0x400
	)
	switch {
	case rsn&x8021 != 0 || (rsn == 0 && wpa&x8021 != 0):
		return SecEnterprise
	case rsn&sae != 0 && rsn&psk == 0:
		return SecWPA3
	case rsn != 0:
		return SecWPA2
	case wpa != 0:
		return SecWPA
	case flags&privacy != 0:
		return SecWEP
	}
	return SecOpen
}

func (n *NM) Snapshot() (State, error) {
	var st State
	dev, err := n.findDevice()
	if err != nil {
		return st, err
	}

	var wg sync.WaitGroup
	var savedMap map[string]dbus.ObjectPath
	n.mu.Lock()
	cached := n.saved
	n.mu.Unlock()
	if cached == nil {
		wg.Add(1)
		go func() { defer wg.Done(); savedMap = n.loadSaved() }()
	} else {
		savedMap = cached
	}

	wg.Add(1)
	go func() { defer wg.Done(); st.Primary = n.primary() }()

	if v, err := n.obj(nmPath).GetProperty(nmDest + ".WirelessEnabled"); err == nil {
		st.RadioOn, _ = v.Value().(bool)
	}
	if dev == "" {
		wg.Wait()
		return st, nil
	}
	st.Present = true

	var dprops, wprops map[string]dbus.Variant
	var aps []dbus.ObjectPath
	wg.Add(3)
	go func() { defer wg.Done(); dprops, _ = n.props(dev, ifDev) }()
	go func() { defer wg.Done(); wprops, _ = n.props(dev, ifWifi) }()
	go func() {
		defer wg.Done()
		n.obj(dev).Call(ifWifi+".GetAllAccessPoints", 0).Store(&aps)
	}()
	wg.Wait()

	st.Device, _ = dprops["Interface"].Value().(string)
	devState := u32(dprops["State"])
	if v, ok := wprops["LastScan"].Value().(int64); ok {
		st.LastScan = v
	}
	activeAP, _ := wprops["ActiveAccessPoint"].Value().(dbus.ObjectPath)

	type apInfo struct {
		path     dbus.ObjectPath
		ssid     string
		strength int
		sec      Sec
	}
	infos := make([]apInfo, len(aps))
	for i, p := range aps {
		wg.Add(1)
		go func() {
			defer wg.Done()
			m, err := n.props(p, ifAP)
			if err != nil {
				return
			}
			b, _ := m["Ssid"].Value().([]byte)
			s, _ := m["Strength"].Value().(uint8)
			infos[i] = apInfo{p, string(b), int(s), secOf(u32(m["Flags"]), u32(m["WpaFlags"]), u32(m["RsnFlags"]))}
		}()
	}
	var ip string
	if ipPath, _ := dprops["Ip4Config"].Value().(dbus.ObjectPath); ipPath != "" && ipPath != "/" && devState == stActivated {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var ad []map[string]dbus.Variant
			if v, err := n.obj(ipPath).GetProperty(ifIP4 + ".AddressData"); err == nil {
				ad, _ = v.Value().([]map[string]dbus.Variant)
				if len(ad) > 0 {
					ip, _ = ad[0]["address"].Value().(string)
				}
			}
		}()
	}
	wg.Wait()
	st.IP = ip

	// Merge access points with the same SSID, keep the strongest.
	by := map[string]*Network{}
	for _, a := range infos {
		if a.ssid == "" {
			continue
		}
		active := a.path == activeAP && devState == stActivated
		x := by[a.ssid]
		if x == nil {
			x = &Network{SSID: a.ssid, ap: a.path, Sec: a.sec, conn: savedMap[a.ssid]}
			x.Saved = x.conn != ""
			by[a.ssid] = x
		}
		if a.strength > x.Strength {
			x.Strength, x.ap, x.Sec = a.strength, a.path, a.sec
		}
		if active {
			x.Active = true
		}
	}
	for _, x := range by {
		st.Networks = append(st.Networks, *x)
	}
	sort.Slice(st.Networks, func(i, j int) bool {
		a, b := st.Networks[i], st.Networks[j]
		if a.Active != b.Active {
			return a.Active
		}
		if a.Strength != b.Strength {
			return a.Strength > b.Strength
		}
		return a.SSID < b.SSID
	})

	n.mu.Lock()
	if n.saved == nil {
		n.saved = savedMap
	}
	n.last = st
	n.mu.Unlock()
	return st, nil
}

func (n *NM) Rescan() error {
	dev, err := n.findDevice()
	if err != nil || dev == "" {
		return err
	}
	return n.obj(dev).Call(ifWifi+".RequestScan", 0, map[string]dbus.Variant{}).Err
}

func (n *NM) Events() <-chan struct{} {
	n.mu.Lock()
	start := !n.watched
	n.watched = true
	n.mu.Unlock()
	if start {
		n.bus.AddMatchSignal(dbus.WithMatchSender(nmDest))
		ch := make(chan *dbus.Signal, 128)
		n.bus.Signal(ch)
		go n.loop(ch)
	}
	return n.ev
}

func (n *NM) loop(ch chan *dbus.Signal) {
	for s := range ch {
		if s.Name == ifDev+".StateChanged" && len(s.Body) >= 3 {
			a, _ := s.Body[0].(uint32)
			r, _ := s.Body[2].(uint32)
			n.mu.Lock()
			for w := range n.waiters {
				select {
				case w <- devChange{a, r}:
				default:
				}
			}
			n.mu.Unlock()
		}
		switch s.Name {
		case nmDest + ".Settings.NewConnection", nmDest + ".Settings.ConnectionRemoved":
			n.mu.Lock()
			n.saved = nil
			n.mu.Unlock()
		}
		select {
		case n.ev <- struct{}{}:
		default:
		}
	}
}

func (n *NM) invalidateSaved() {
	n.mu.Lock()
	n.saved = nil
	n.mu.Unlock()
}

func reasonText(r uint32) error {
	switch r {
	case 7, 9, 10, 11: // no secrets, supplicant config/failed/timeout: the usual wrong-password signs
		return ErrAuth
	case 5, 53:
		return fmt.Errorf("network not found")
	case 3:
		return fmt.Errorf("Wi-Fi was switched off")
	}
	return fmt.Errorf("connection failed (reason %d)", r)
}

// profile is the NetworkManager profile for a network that is not saved yet.
func profile(net Network, c Creds) (map[string]map[string]dbus.Variant, error) {
	sets := map[string]map[string]dbus.Variant{
		"connection":      {"type": dbus.MakeVariant("802-11-wireless"), "id": dbus.MakeVariant(net.SSID)},
		"802-11-wireless": {"ssid": dbus.MakeVariant([]byte(net.SSID))},
	}
	sec := func(mgmt, key string) {
		s := map[string]dbus.Variant{"key-mgmt": dbus.MakeVariant(mgmt)}
		if key != "" {
			s[key] = dbus.MakeVariant(c.Password)
		}
		sets["802-11-wireless-security"] = s
	}
	switch net.Sec {
	case SecWEP:
		sec("none", "wep-key0")
	case SecWPA3:
		sec("sae", "psk")
	case SecWPA, SecWPA2:
		sec("wpa-psk", "psk")
	case SecEnterprise:
		if c.Ent == nil {
			return nil, fmt.Errorf("802.1X networks need a username")
		}
		x, err := c.Ent.settings(c.Password)
		if err != nil {
			return nil, err
		}
		sec("wpa-eap", "")
		sets["802-1x"] = x
	}
	return sets, nil
}

func (n *NM) Connect(net Network, c Creds) error {
	dev, err := n.findDevice()
	if err != nil || dev == "" {
		return fmt.Errorf("no Wi-Fi device")
	}
	w := make(chan devChange, 16)
	n.mu.Lock()
	n.waiters[w] = struct{}{}
	n.mu.Unlock()
	defer func() {
		n.mu.Lock()
		delete(n.waiters, w)
		n.mu.Unlock()
	}()
	n.Events() // make sure signals are flowing

	var added dbus.ObjectPath
	if net.Saved {
		err = n.obj(nmPath).Call(nmDest+".ActivateConnection", 0, net.conn, dev, net.ap).Err
	} else {
		sets, perr := profile(net, c)
		if perr != nil {
			return perr
		}
		var active dbus.ObjectPath
		err = n.obj(nmPath).Call(nmDest+".AddAndActivateConnection", 0, sets, dev, net.ap).Store(&added, &active)
	}
	if err != nil {
		return err
	}

	timeout := time.After(45 * time.Second)
	for {
		select {
		case ch := <-w:
			switch ch.state {
			case stActivated:
				n.invalidateSaved()
				return nil
			case stFailed:
				if added != "" { // do not keep a profile that never worked
					n.obj(added).Call(ifConn+".Delete", 0)
					n.invalidateSaved()
				}
				err := reasonText(ch.reason)
				if err == ErrAuth && net.Sec == SecEnterprise {
					err = ErrLogin
				}
				return err
			}
		case <-timeout:
			if added != "" {
				n.obj(added).Call(ifConn+".Delete", 0)
				n.invalidateSaved()
			}
			return fmt.Errorf("timed out")
		}
	}
}

func (n *NM) Disconnect() error {
	dev, err := n.findDevice()
	if err != nil || dev == "" {
		return err
	}
	return n.obj(dev).Call(ifDev+".Disconnect", 0).Err
}

func (n *NM) Forget(net Network) error {
	if net.conn == "" {
		return fmt.Errorf("not saved")
	}
	err := n.obj(net.conn).Call(ifConn+".Delete", 0).Err
	n.invalidateSaved()
	return err
}

func (n *NM) SetRadio(on bool) error {
	return n.obj(nmPath).Call(ifProps+".Set", 0, nmDest, "WirelessEnabled", dbus.MakeVariant(on)).Err
}

// primary reads the connection that holds the default route. A VPN or tunnel
// is never shown: then the Ethernet or Wi-Fi device with the lowest default
// route metric is used. It returns nil when nothing is connected.
func (n *NM) primary() *Primary {
	if v, err := n.obj(nmPath).GetProperty(nmDest + ".PrimaryConnection"); err == nil {
		if ac, _ := v.Value().(dbus.ObjectPath); ac != "" && ac != "/" {
			m, err := n.props(ac, "org.freedesktop.NetworkManager.Connection.Active")
			if err == nil {
				id, _ := m["Id"].Value().(string)
				devs, _ := m["Devices"].Value().([]dbus.ObjectPath)
				if len(devs) > 0 {
					if p := n.primaryOn(devs[0], id); p != nil {
						return p
					}
				}
			}
		}
	}
	var devs []dbus.ObjectPath
	if n.obj(nmPath).Call(nmDest+".GetDevices", 0).Store(&devs) != nil {
		return nil
	}
	var best *Primary
	bestMetric := uint32(1<<32 - 1)
	for _, d := range devs {
		p := n.primaryOn(d, "")
		if p == nil {
			continue
		}
		if m := n.defaultMetric(d); m < bestMetric {
			best, bestMetric = p, m
		}
	}
	return best
}

// primaryOn describes an activated Ethernet or Wi-Fi device, or returns nil.
func (n *NM) primaryOn(dev dbus.ObjectPath, name string) *Primary {
	dp, err := n.props(dev, ifDev)
	if err != nil || u32(dp["State"]) != stActivated {
		return nil
	}
	p := &Primary{Name: name}
	p.Iface, _ = dp["Interface"].Value().(string)
	switch u32(dp["DeviceType"]) {
	case devEthernet:
		p.Kind = "ethernet"
	case devWifi:
		p.Kind = "wifi"
		if ap, _ := n.obj(dev).GetProperty(ifWifi + ".ActiveAccessPoint"); ap.Value() != nil {
			if path, _ := ap.Value().(dbus.ObjectPath); path != "" && path != "/" {
				if v, err := n.obj(path).GetProperty(ifAP + ".Ssid"); err == nil {
					if b, ok := v.Value().([]byte); ok {
						p.Name = string(b)
					}
				}
			}
		}
	default:
		return nil
	}
	if ip, _ := dp["Ip4Config"].Value().(dbus.ObjectPath); ip != "" && ip != "/" {
		if v, err := n.obj(ip).GetProperty(ifIP4 + ".AddressData"); err == nil {
			if ad, _ := v.Value().([]map[string]dbus.Variant); len(ad) > 0 {
				p.IP, _ = ad[0]["address"].Value().(string)
			}
		}
	}
	return p
}

// defaultMetric is the metric of the device's default route (max when none).
func (n *NM) defaultMetric(dev dbus.ObjectPath) uint32 {
	const none = uint32(1<<32 - 1)
	v, err := n.obj(dev).GetProperty(ifDev + ".Ip4Config")
	if err != nil {
		return none
	}
	ip, _ := v.Value().(dbus.ObjectPath)
	if ip == "" || ip == "/" {
		return none
	}
	rv, err := n.obj(ip).GetProperty(ifIP4 + ".RouteData")
	if err != nil {
		return none
	}
	routes, _ := rv.Value().([]map[string]dbus.Variant)
	best := none
	for _, r := range routes {
		if d, _ := r["dest"].Value().(string); d != "0.0.0.0" {
			continue
		}
		if pf, _ := r["prefix"].Value().(uint32); pf != 0 {
			continue
		}
		if m, ok := r["metric"].Value().(uint32); ok && m < best {
			best = m
		}
	}
	return best
}

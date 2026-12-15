package wifi

import (
	"errors"
	"sort"
	"strings"
	"sync"
	"time"
)

// Demo is a fake in-memory backend: it never touches the network.
// A password containing "wrong" is rejected. FS is a new 802.1X network.
type Demo struct {
	mu    sync.Mutex
	st    State
	ev    chan struct{}
	delay time.Duration
}

func NewDemo() *Demo {
	d := &Demo{ev: make(chan struct{}, 1), delay: 2500 * time.Millisecond}
	d.st = State{Device: "wlan0", Present: true, RadioOn: true, IP: "10.0.0.23", LastScan: 1,
		Primary: &Primary{Kind: "ethernet", Name: "Wired", Iface: "enp3s0", IP: "192.168.1.20"},
		Networks: []Network{
			{SSID: "HomeNet", Strength: 82, Sec: SecWPA2, Saved: true, Active: true},
			{SSID: "HomeNet_5G", Strength: 64, Sec: SecWPA2, Saved: true},
			{SSID: "eduroam", Strength: 71, Sec: SecEnterprise, Saved: true},
			{SSID: "FS", Strength: 60, Sec: SecEnterprise},
			{SSID: "Neighbour-2G", Strength: 55, Sec: SecWPA2},
			{SSID: "Office", Strength: 48, Sec: SecWPA3},
			{SSID: "CoffeeShop Guest", Strength: 42, Sec: SecOpen},
			{SSID: "Router-1234", Strength: 33, Sec: SecWPA2},
			{SSID: "DIRECT-tv-01", Strength: 27, Sec: SecWPA2},
			{SSID: "Hotel WiFi", Strength: 19, Sec: SecWPA2, Saved: true},
			{SSID: "NETGEAR-old", Strength: 12, Sec: SecWEP},
		}}
	return d
}

func (d *Demo) poke() {
	select {
	case d.ev <- struct{}{}:
	default:
	}
}

func (d *Demo) Snapshot() (State, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	s := d.st
	s.Networks = append([]Network(nil), d.st.Networks...)
	sort.SliceStable(s.Networks, func(i, j int) bool {
		a, b := s.Networks[i], s.Networks[j]
		if a.Active != b.Active {
			return a.Active
		}
		return a.Strength > b.Strength
	})
	if !s.RadioOn {
		s.Networks = nil
	}
	return s, nil
}

func (d *Demo) Rescan() error {
	go func() {
		time.Sleep(1200 * time.Millisecond)
		d.mu.Lock()
		d.st.LastScan++
		d.mu.Unlock()
		d.poke()
	}()
	return nil
}

func (d *Demo) Connect(n Network, c Creds) error {
	time.Sleep(d.delay)
	if strings.Contains(c.Password, "wrong") {
		if c.Ent != nil {
			return ErrLogin
		}
		return ErrAuth
	}
	d.mu.Lock()
	for i := range d.st.Networks {
		x := &d.st.Networks[i]
		x.Active = x.SSID == n.SSID
		if x.Active {
			x.Saved = true
		}
	}
	d.mu.Unlock()
	d.poke()
	return nil
}

func (d *Demo) Disconnect() error {
	d.mu.Lock()
	for i := range d.st.Networks {
		d.st.Networks[i].Active = false
	}
	d.mu.Unlock()
	d.poke()
	return nil
}

func (d *Demo) Forget(n Network) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	for i := range d.st.Networks {
		x := &d.st.Networks[i]
		if x.SSID == n.SSID {
			x.Saved, x.Active = false, false
		}
	}
	d.poke()
	return nil
}

func (d *Demo) SetRadio(on bool) error {
	d.mu.Lock()
	d.st.RadioOn = on
	d.mu.Unlock()
	d.poke()
	return errors.Join()
}

func (d *Demo) Events() <-chan struct{} { return d.ev }

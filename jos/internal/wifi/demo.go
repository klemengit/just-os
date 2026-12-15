package wifi

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"errors"
	"math/big"
	"os"
	"path/filepath"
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

// ---- eduroam finder: a made-up directory, nothing is downloaded ----

func demoProfile(id, name string) IdProfile {
	return IdProfile{ID: id, Name: name, Type: "eap-config", EapURL: "https://demo.invalid/" + id}
}

func (d *Demo) Directory(ctx context.Context) ([]Institution, error) {
	if err := d.wait(ctx); err != nil {
		return nil, err
	}
	mk := func(country string, p []IdProfile, names ...string) Institution {
		in := Institution{ID: names[0], Name: names[0], Names: names, Country: country, Profiles: p}
		in.hay = Fold(joinNames(names))
		return in
	}
	one := []IdProfile{demoProfile("one", "")}
	return []Institution{
		mk("CZ", one, "Czech Technical University in Prague", "České vysoké učení technické v Praze"),
		mk("HR", one, "University of Zagreb", "Sveučilište u Zagrebu"),
		mk("SI", []IdProfile{demoProfile("staff", "Staff and students"), demoProfile("guest", "Guests")},
			"University of Ljubljana", "Univerza v Ljubljani"),
		mk("SI", one, "University of Maribor", "Univerza v Mariboru"),
		mk("AT", one, "Vienna University of Technology", "Technische Universität Wien"),
	}, nil
}

func joinNames(n []string) string {
	s := ""
	for _, x := range n {
		s += x + "\n"
	}
	return s
}

func (d *Demo) Profile(ctx context.Context, p IdProfile) (EapConfig, error) {
	if err := d.wait(ctx); err != nil {
		return EapConfig{}, err
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return EapConfig{}, err
	}
	c := &x509.Certificate{SerialNumber: big.NewInt(7), NotAfter: time.Now().Add(24 * time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, c, c, &key.PublicKey, key)
	if err != nil {
		return EapConfig{}, err
	}
	return EapConfig{Method: 0, Domain: "radius.demo.si;radius2.demo.si", Anonymous: "anonymous@demo.si",
		UserHint: "user@demo.si", CAs: [][]byte{der}}, nil
}

func (d *Demo) wait(ctx context.Context) error {
	select {
	case <-time.After(d.delay / 4):
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// CADir keeps the demo certificates out of the real ~/.config.
func (d *Demo) CADir() string { return filepath.Join(os.TempDir(), "jos-demo-eduroam") }

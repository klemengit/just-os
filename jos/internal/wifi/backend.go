// Package wifi is the `jos wifi` TUI and its backends.
package wifi

import (
	"errors"

	"github.com/godbus/dbus/v5"
)

// Sec is the security type of an access point.
type Sec int

const (
	SecOpen Sec = iota
	SecWEP
	SecWPA
	SecWPA2
	SecWPA3
	SecEnterprise
)

func (s Sec) String() string {
	return [...]string{"open", "WEP", "WPA", "WPA2", "WPA3", "802.1X"}[s]
}

func (s Sec) Secured() bool { return s != SecOpen }

// Network is one visible Wi-Fi network (access points with the same SSID merged).
type Network struct {
	SSID     string
	Strength int // 0-100
	Sec      Sec
	Saved    bool
	Active   bool

	ap, conn dbus.ObjectPath // NetworkManager object paths (unused by demo)
}

// Primary is the connection that carries the internet traffic.
type Primary struct {
	Kind  string // "ethernet", "wifi" or "other"
	Name  string // Wi-Fi network name or connection name
	Iface string
	IP    string
}

// State is a snapshot of the Wi-Fi device. Networks has the active one first.
type State struct {
	Device   string
	Present  bool
	RadioOn  bool
	IP       string
	LastScan int64
	Networks []Network
	Primary  *Primary // nil when not connected
}

var (
	// ErrAuth means the password was rejected.
	ErrAuth = errors.New("wrong password")
	// ErrLogin means an 802.1X login failed; NetworkManager does not say which part.
	ErrLogin = errors.New("login rejected")
)

// Creds is what a new network needs to connect. Ent is set for 802.1X only.
type Creds struct {
	Password string
	Ent      *Enterprise
}

// Backend is everything the UI needs from the system.
type Backend interface {
	Snapshot() (State, error)
	Rescan() error
	Connect(n Network, c Creds) error // blocks until connected or failed
	Disconnect() error
	Forget(n Network) error
	SetRadio(on bool) error
	Events() <-chan struct{} // pulses when something changed
}

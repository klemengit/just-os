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

// State is a snapshot of the Wi-Fi device. Networks has the active one first.
type State struct {
	Device   string
	Present  bool
	RadioOn  bool
	IP       string
	LastScan int64
	Networks []Network
}

// ErrAuth means the password was rejected.
var ErrAuth = errors.New("wrong password")

// Backend is everything the UI needs from the system.
type Backend interface {
	Snapshot() (State, error)
	Rescan() error
	Connect(n Network, password string) error // blocks until connected or failed
	Disconnect() error
	Forget(n Network) error
	SetRadio(on bool) error
	Events() <-chan struct{} // pulses when something changed
}

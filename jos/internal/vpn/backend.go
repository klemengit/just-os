// Package vpn is the `jos vpn` TUI: connect and disconnect the GlobalProtect
// VPN through gpconnect (the free client built on openconnect), and show
// whether the tunnel really carries traffic.
package vpn

import "time"

// Phase names are the ones gpconnect's runner writes to its state file.
const (
	PhaseOff           = "off"
	PhaseLogin         = "login"         // gpconnect logs in (SAML window or saved login)
	PhasePassword      = "password"      // sudo waits for the root password
	PhaseConnecting    = "connecting"    // openconnect starts
	PhaseWaiting       = "waiting"       // connected, but no data tunnel (ESP) yet
	PhaseReady         = "ready"         // traffic flows
	PhaseReconnecting  = "reconnecting"  // link lost or ESP renewed
	PhaseDisconnecting = "disconnecting" // shutting down
	PhaseFailed        = "failed"
)

// State is one reading of the VPN. Zero times mean "unknown".
type State struct {
	Phase       string
	Portal      string   // portal in use or last chosen
	Recent      []string // portals used before, newest first
	Address     string   // tunnel address
	Transport   string   // ESP or HTTPS, once ready
	Note        string   // why HTTPS: disabled, blocked, udp, fallback
	Since       time.Time
	Started     time.Time // when the connect began
	Expires     time.Time // session valid until
	IdleMinutes int       // gateway idle timeout, 0 unknown
	HIP         bool      // gateway asks for a HIP report
	Detail      string    // last message or the reason for a failure
	Attempt     int       // password attempt, 1 = first
	Reader      string    // fingerprint reader name while sudo waits for a finger
	External    bool      // started by the Omarchy plugin, not by jos
}

// Idle reports whether no connection is running.
func (s State) Idle() bool { return s.Phase == "" || s.Phase == PhaseOff || s.Phase == PhaseFailed }

// Pending reports whether a connection is coming up, dropping or going down.
func (s State) Pending() bool {
	switch s.Phase {
	case PhaseLogin, PhasePassword, PhaseConnecting, PhaseWaiting, PhaseReconnecting, PhaseDisconnecting:
		return true
	}
	return false
}

// Backend is everything the UI needs from the system.
type Backend interface {
	Snapshot() (State, error)
	// Connect starts a connection in the background; it returns at once.
	Connect(portal string) error
	// Disconnect ends the connection or cancels one that is coming up.
	Disconnect() error
	// SetPortal remembers the portal for the next connect.
	SetPortal(portal string) error
	// SendPassword hands the root password to the waiting sudo. It is never
	// logged or stored.
	SendPassword(pw []byte) error
}

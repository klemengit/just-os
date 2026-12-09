// Package tailscale is the `jos tailscale` TUI: Tailscale on/off, exit node and peers.
package tailscale

// Connection states shown in the header.
const (
	StConnected    = "connected"
	StStopped      = "stopped"
	StNeedsLogin   = "needs login"
	StNotInstalled = "not installed"
	StUnknown      = "unknown"
)

// Node is one machine in the tailnet.
type Node struct {
	Name       string
	IP         string
	Online     bool
	ExitOption bool   // offers to be an exit node
	ExitActive bool   // this machine currently uses it as exit node
	Country    string // empty when the node has no location
}

// State is a snapshot of Tailscale.
type State struct {
	Status  string // one of the St* constants
	SelfIP  string
	SelfOS  string
	Name    string // this machine
	Tailnet string
	Peers   []Node
}

// Connected reports whether Tailscale is up.
func (s State) Connected() bool { return s.Status == StConnected }

// ExitNode returns the active exit node, if any.
func (s State) ExitNode() (Node, bool) {
	for _, p := range s.Peers {
		if p.ExitActive {
			return p, true
		}
	}
	return Node{}, false
}

// ExitOptions returns the nodes that can be exit nodes.
func (s State) ExitOptions() []Node {
	var out []Node
	for _, p := range s.Peers {
		if p.ExitOption {
			out = append(out, p)
		}
	}
	return out
}

// Backend is everything the UI needs from the system.
type Backend interface {
	Snapshot() (State, error)
	SetUp(up bool) error
	// SetExitNode selects the exit node (IP or name); "" turns it off.
	SetExitNode(node string) error
}

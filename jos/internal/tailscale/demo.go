package tailscale

import "sync"

// Demo is a fake backend: it runs no command and changes nothing real.
type Demo struct {
	mu   sync.Mutex
	up   bool
	exit string // IP of the active exit node
}

func NewDemo() *Demo { return &Demo{up: true} }

func (d *Demo) Snapshot() (State, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	st := State{Status: StStopped, SelfIP: "100.64.12.7", SelfOS: "linux", Name: "laptop", Tailnet: "example.org"}
	if d.up {
		st.Status = StConnected
	}
	peers := []Node{
		{Name: "vps-fra", IP: "100.64.0.21", Online: true, ExitOption: true, Country: "Germany"},
		{Name: "vps-nyc", IP: "100.64.0.22", Online: true, ExitOption: true, Country: "United States"},
		{Name: "home-nas", IP: "100.64.0.30", Online: false, ExitOption: true},
		{Name: "pixel-8", IP: "100.64.0.41", Online: true},
		{Name: "workstation", IP: "100.64.0.42", Online: true},
		{Name: "ipad", IP: "100.64.0.43", Online: false},
		{Name: "raspberrypi", IP: "100.64.0.44", Online: true},
		{Name: "printer-gw", IP: "100.64.0.45", Online: false},
	}
	for i := range peers {
		peers[i].ExitActive = d.up && peers[i].IP == d.exit
	}
	st.Peers = peers
	return st, nil
}

func (d *Demo) SetUp(up bool) error {
	d.mu.Lock()
	d.up = up
	if !up {
		d.exit = ""
	}
	d.mu.Unlock()
	return nil
}

func (d *Demo) SetExitNode(node string) error {
	d.mu.Lock()
	d.exit = node
	d.mu.Unlock()
	return nil
}

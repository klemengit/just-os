package display

import (
	"errors"
	"sync"
	"time"
)

// Demo is a fake in-memory backend: it never touches the system.
type Demo struct {
	mu          sync.Mutex
	base        []Monitor // what Hyprland would show with no saved layout
	mons        []Monitor
	files       map[string][]byte
	mirror      bool // fake jos-mirror state
	mirrorCalls int
}

func demoModes(list ...string) []Mode {
	var out []Mode
	for _, s := range list {
		m, _ := parseMode(s)
		out = append(out, m)
	}
	return out
}

func NewDemo() *Demo {
	lap := demoModes("1920x1200@60.00", "1920x1200@48.00", "1600x1000@60.00", "1280x800@60.00")
	dell := demoModes("3840x2160@60.00", "3840x2160@30.00", "2560x1440@59.95", "1920x1080@60.00", "1920x1080@50.00")
	ben := demoModes("1920x1080@60.00", "1680x1050@59.88", "1280x1024@60.02")
	mons := []Monitor{
		{Name: "eDP-1", Desc: "AU Optronics 0xD291", Make: "AU Optronics", Model: "0xD291",
			Mode: lap[0], Modes: lap, Preferred: lap[0], Scale: 1.5, Enabled: true, Focused: true, X: 0, Y: 640},
		{Name: "DP-1", Desc: "Dell Inc. DELL U2723QE 7K2M9P3", Make: "Dell Inc.", Model: "DELL U2723QE",
			Mode: dell[0], Modes: dell, Preferred: dell[0], Scale: 1.5, Enabled: true, X: 1280, Y: 0},
		{Name: "HDMI-A-1", Desc: "BNQ BenQ GW2480 ET1234", Make: "BNQ", Model: "BenQ GW2480",
			Mode: ben[0], Modes: ben, Preferred: ben[0], Scale: 1, Transform: 1, Enabled: true, X: 3840, Y: 0},
	}
	return &Demo{base: clone(mons), mons: clone(mons), files: map[string][]byte{}}
}

func (d *Demo) Monitors() ([]Monitor, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return clone(d.mons), nil
}

func (d *Demo) ReadFile(name string) ([]byte, bool, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	b, ok := d.files[name]
	return b, ok, nil
}

func (d *Demo) WriteFile(name string, data []byte) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.files[name] = append([]byte(nil), data...)
	return nil
}

// Reload does what monitors.lua does: apply the set saved for these monitors.
func (d *Demo) Reload() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	time.Sleep(200 * time.Millisecond)
	ms := clone(d.base)
	if s := parseStore(d.files[layoutFile]).Find(deskKey(ms)); s != nil {
		applySet(ms, s)
	}
	d.mons = ms
	return nil
}

func (d *Demo) Live(ms []Monitor) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, m := range ms {
		for i := range d.mons {
			if d.mons[i].Name == m.Name {
				d.mons[i] = m
			}
		}
	}
	return nil
}

func (d *Demo) MoveWorkspace(ws int, desc string) error { return nil }
func (d *Demo) Mirror() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.mirror = !d.mirror
	d.mirrorCalls++
	return nil
}

func (d *Demo) MirrorActive() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.mirror
}

func (d *Demo) Raise() error { return nil }

func (d *Demo) Brightness(m Monitor) (int, error) {
	switch m.Name {
	case "eDP-1":
		return 62, nil
	case "DP-1":
		time.Sleep(700 * time.Millisecond) // DDC is slow
		return 40, nil
	}
	time.Sleep(1200 * time.Millisecond)
	return 0, errors.New("not supported")
}

func (d *Demo) SetBrightness(m Monitor, pct int) error { return nil }

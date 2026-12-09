package power

import (
	"sync"
	"time"
)

// Demo is a fake backend: it reads nothing and writes nothing.
type Demo struct {
	mu     sync.Mutex
	active string
	limit  int
	t0     time.Time
}

func NewDemo() *Demo { return &Demo{active: "balanced", limit: 80, t0: time.Now()} }

func (d *Demo) Snapshot() (State, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	w := 7.4 + float64(int(time.Since(d.t0).Seconds())%5)*0.3
	return State{
		Bat: Battery{Present: true, Percent: 68, Status: "Discharging", Watts: w, Seconds: 4*3600 + 12*60,
			Health: 91.4, Cycles: 126, Limit: d.limit, ACKnown: true},
		Daemon: true, Profiles: []string{"power-saver", "balanced", "performance"}, Active: d.active,
	}, nil
}

func (d *Demo) SetProfile(name string) error {
	d.mu.Lock()
	d.active = name
	d.mu.Unlock()
	return nil
}

func (d *Demo) SetLimit(pct int) error {
	d.mu.Lock()
	d.limit = pct
	d.mu.Unlock()
	return nil
}

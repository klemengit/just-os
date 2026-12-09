package vpn

import (
	"errors"
	"os"
	"sync"
	"time"
)

// Demo is a fake backend: it reads nothing and runs nothing. JOS_DEMO_STATE
// (off, connecting, password, ready, failed) pins the first state, for screenshots.
type Demo struct {
	mu     sync.Mutex
	st     State
	t0     time.Time
	recent []string
	pinned bool
}

func NewDemo() *Demo {
	d := &Demo{t0: time.Now(), recent: []string{"vpn.example.org", "vpn-eu.example.org"}}
	d.st = State{Phase: PhaseOff, Portal: "vpn.example.org"}
	now := time.Now()
	switch os.Getenv("JOS_DEMO_STATE") {
	case "connecting":
		d.st.Phase, d.st.Started, d.st.Since = PhaseWaiting, now.Add(-83*time.Second), now.Add(-70*time.Second)
		d.st.Address, d.st.Detail = "10.64.12.37", "connected to the gateway; waiting for ESP"
		d.pinned = true
	case "password":
		d.st.Phase, d.st.Started, d.st.Since, d.st.Attempt = PhasePassword, now.Add(-6*time.Second), now.Add(-6*time.Second), 1
		d.pinned = true
	case "ready":
		d.st.Phase, d.st.Started, d.st.Since = PhaseReady, now.Add(-47*time.Minute-9*time.Second), now.Add(-47*time.Minute)
		d.st.Address, d.st.Transport = "10.64.12.37", "ESP"
		d.st.Expires, d.st.IdleMinutes = now.Add(11*time.Hour+58*time.Minute), 180
		d.pinned = true
	case "https":
		d.st.Phase, d.st.Started, d.st.Since = PhaseReady, now.Add(-4*time.Minute-30*time.Second), now.Add(-2*time.Minute)
		d.st.Address, d.st.Transport, d.st.Note = "10.64.12.37", "HTTPS", "fallback"
		d.st.Expires, d.st.IdleMinutes, d.st.HIP = now.Add(20*time.Minute), 180, true
		d.pinned = true
	case "failed":
		d.st.Phase, d.st.Since = PhaseFailed, now
		d.st.Detail = "login failed: the portal did not return a cookie"
		d.pinned = true
	}
	return d
}

// Snapshot moves a connect that was started in the demo through its phases by time.
func (d *Demo) Snapshot() (State, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	s := d.st
	if !d.pinned && !s.Started.IsZero() && s.Phase != PhaseOff && s.Phase != PhaseDisconnecting {
		el := time.Since(s.Started)
		switch {
		case el < 2*time.Second:
			s.Phase = PhaseLogin
		case el < 4*time.Second:
			s.Phase = PhasePassword
			s.Attempt = 1
		case el < 6*time.Second:
			s.Phase, s.Address = PhaseConnecting, "10.64.12.37"
		case el < 9*time.Second:
			s.Phase, s.Detail = PhaseWaiting, "connected to the gateway; waiting for ESP"
		default:
			s.Phase, s.Transport, s.Since = PhaseReady, "ESP", s.Started.Add(9*time.Second)
			s.Expires, s.IdleMinutes = s.Started.Add(12*time.Hour), 180
		}
	}
	s.Recent = d.recent
	return s, nil
}

func (d *Demo) Connect(portal string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.pinned = false
	d.st = State{Phase: PhaseLogin, Portal: portal, Started: time.Now(), Since: time.Now()}
	return nil
}

func (d *Demo) Disconnect() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.pinned = false
	d.st = State{Phase: PhaseOff, Portal: d.st.Portal, Since: time.Now()}
	return nil
}

func (d *Demo) SetPortal(p string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.st.Portal = p
	return nil
}

func (d *Demo) SendPassword(pw []byte) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(pw) == 0 {
		return errors.New("empty password")
	}
	d.pinned = false
	d.st.Started = time.Now().Add(-4 * time.Second) // jumps past the password phase
	d.st.Phase = PhaseConnecting
	return nil
}

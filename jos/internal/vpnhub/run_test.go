package vpnhub

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/just-os/jos/internal/tailscale"
	"github.com/just-os/jos/internal/vpn"
)

type fakeVPN struct {
	vpn.Backend
	wait time.Duration
	st   vpn.State
}

func (f fakeVPN) Snapshot() (vpn.State, error) { time.Sleep(f.wait); return f.st, nil }

type fakeTS struct{ tailscale.Backend }

func (fakeTS) Snapshot() (tailscale.State, error) {
	return tailscale.State{Status: tailscale.StConnected, SelfIP: "100.1.2.3"}, nil
}

func class(t *testing.T, line string) (string, string) {
	t.Helper()
	var w waybar
	if err := json.Unmarshal([]byte(line), &w); err != nil {
		t.Fatal(err)
	}
	return w.Class, w.Tooltip
}

// A VPN that answers too slowly is not an error: the icon follows Tailscale.
func TestSlowVPNIsNotRed(t *testing.T) {
	c, tip := class(t, StatusLine(fakeVPN{wait: 4 * time.Second}, fakeTS{}))
	if c != "ts" || !strings.Contains(tip, "no answer") {
		t.Fatalf("class %q, tooltip %q", c, tip)
	}
}

// A failed connection is red.
func TestFailedVPNIsRed(t *testing.T) {
	c, _ := class(t, StatusLine(fakeVPN{st: vpn.State{Phase: vpn.PhaseFailed, Detail: "login failed"}}, fakeTS{}))
	if c != "error" {
		t.Fatalf("class %q", c)
	}
}

func TestVPNOffFollowsTailscale(t *testing.T) {
	c, _ := class(t, StatusLine(fakeVPN{st: vpn.State{Phase: vpn.PhaseOff}}, fakeTS{}))
	if c != "ts" {
		t.Fatalf("class %q", c)
	}
}

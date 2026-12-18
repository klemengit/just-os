package vpnhub

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/just-os/jos/internal/extras"
	"github.com/just-os/jos/internal/tailscale"
	"github.com/just-os/jos/internal/vpn"
)

// Run starts `jos vpn` (or `jos tailscale`, which opens on the Tailscale
// section). Each section shows only when its extra (vpn, tailscale) is on.
// It returns the process exit code.
func Run(args []string, t0 time.Time, tailscaleAlias bool) int {
	if code, ok := vpn.Internal(args); ok {
		return code
	}
	demo := vpn.DemoRequested(args)
	once := slices.Contains(args, "--once")
	status := slices.Contains(args, "--status")
	timing := slices.Contains(args, "--timing") || os.Getenv("JOS_TIMING") != ""

	vpnOn, tsOn := demo || extras.Enabled("vpn"), demo || extras.Enabled("tailscale")
	var vb vpn.Backend
	var tb tailscale.Backend
	if demo {
		vb, tb = vpn.NewDemo(), tailscale.NewDemo()
	} else {
		if vpnOn {
			s := vpn.NewSys()
			s.SkipFinger = status
			vb = s
		}
		if tsOn {
			tb = tailscale.NewSys()
		}
	}

	if status {
		fmt.Println(StatusLine(vb, tb))
		return 0
	}
	switch {
	case tailscaleAlias && !tsOn:
		fmt.Fprintln(os.Stderr, extras.NotEnabled("tailscale"))
		return 1
	case !vpnOn && !tsOn:
		fmt.Fprintln(os.Stderr, extras.NotEnabled("vpn"))
		return 1
	}

	// read both backends at once
	var (
		wg          sync.WaitGroup
		vs          vpn.State
		ts          tailscale.State
		verr, tserr error
	)
	if vb != nil {
		wg.Go(func() { vs, verr = vb.Snapshot() })
	}
	if tb != nil {
		wg.Go(func() { ts, tserr = tb.Snapshot() })
	}
	wg.Wait()

	var vm *vpn.Model
	var tm *tailscale.Model
	if vb != nil {
		vm = vpn.New(vb, vs, t0)
		if verr != nil {
			fmt.Fprintln(os.Stderr, "jos vpn:", verr)
		}
	}
	if tb != nil {
		tm = tailscale.New(tb, ts, t0)
		if tserr != nil {
			tm.SetError(tserr.Error())
		}
	}
	start := StartSection(vs, ts)
	if tailscaleAlias || vm == nil {
		start = secTailscale
	} else if tm == nil {
		start = secVPN
	}
	m := New(vm, tm, start, t0)
	if once {
		fmt.Println(m.Render(85, 20))
		if timing {
			fmt.Fprintf(os.Stderr, "snapshot+render: %s\n", time.Since(t0))
		}
		return 0
	}
	if _, err := tea.NewProgram(m).Run(); err != nil {
		fmt.Fprintln(os.Stderr, "jos vpn:", err)
		return 1
	}
	if timing {
		fmt.Fprintf(os.Stderr, "first frame: %s after start\n", m.FirstFrame)
	}
	return 0
}

type waybar struct {
	Text    string `json:"text"`
	Class   string `json:"class"`
	Tooltip string `json:"tooltip"`
}

const statusIcon = "\U000F099D" // nf-md-shield_lock

var errSlow = fmt.Errorf("no answer within 3 s")

// StatusLine returns one line of Waybar JSON for both. A nil backend is an
// extra that is off. It reads the backends in parallel and never takes longer than 3 s.
func StatusLine(vb vpn.Backend, tb tailscale.Backend) string {
	type vres struct {
		st  vpn.State
		err error
	}
	type tres struct {
		st  tailscale.State
		err error
	}
	if vb == nil && tb == nil {
		// no extra on: empty text hides the bar icon
		b, _ := json.Marshal(waybar{})
		return string(b)
	}
	vc, tc := make(chan vres, 1), make(chan tres, 1)
	if vb != nil {
		go func() { st, err := vb.Snapshot(); vc <- vres{st, err} }()
	}
	if tb != nil {
		go func() { st, err := tb.Snapshot(); tc <- tres{st, err} }()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	// A slow answer (for example just after waking up) is not a VPN error: the
	// bar stays as it is for the other parts, not red.
	timeout := errSlow
	var v vres
	var t tres
	if vb != nil {
		select {
		case v = <-vc:
		case <-ctx.Done():
			v.err = timeout
		}
	}
	if tb != nil {
		select {
		case t = <-tc:
		case <-ctx.Done():
			t.err = timeout
		}
	}

	w := waybar{Text: statusIcon, Class: "off"}
	var lines []string
	vpnOn, vpnErr, vpnPending := false, false, false
	switch {
	case vb == nil: // vpn extra off
	case v.err == errSlow:
		lines = append(lines, "VPN: "+v.err.Error())
	case v.err != nil:
		lines = append(lines, "VPN: "+v.err.Error())
		vpnErr = true
	default:
		st := v.st
		vpnLine := "VPN: " + vpn.StatusText(st, time.Now())
		if st.Address != "" && !st.Idle() {
			vpnLine += ", " + st.Address
		}
		if st.Phase == vpn.PhaseFailed && st.Detail != "" {
			vpnLine += ": " + st.Detail
		}
		switch {
		case st.Phase == vpn.PhaseReady:
			vpnOn = true
		case st.Phase == vpn.PhaseFailed || st.Phase == vpn.PhasePassword:
			vpnErr = true
		case st.Pending():
			vpnPending = true
			w.Text += " " + vpn.Clock(time.Since(vpn.PendingSince(st)))
		}
		lines = append(lines, vpnLine)
	}

	tsLine := "Tailscale: "
	tsOn, tsExit := false, false
	if tb == nil {
		tsLine = "" // tailscale extra off
	} else if t.err != nil {
		tsLine += t.err.Error()
	} else if t.st.Connected() {
		tsOn = true
		tsLine += "connected, " + t.st.SelfIP
		if n, ok := t.st.ExitNode(); ok {
			tsExit = true
			tsLine += ", exit node " + n.Name
		} else {
			tsLine += ", no exit node"
		}
	} else {
		tsLine += t.st.Status
	}

	switch {
	case vpnErr:
		w.Class = "error"
	case vpnPending:
		w.Class = "connecting"
	case vpnOn || tsExit:
		w.Class = "on"
	case tsOn:
		w.Class = "ts"
	}
	if tsLine != "" {
		lines = append(lines, tsLine)
	}
	w.Tooltip = strings.Join(lines, "\n")
	b, _ := json.Marshal(w)
	return string(b)
}

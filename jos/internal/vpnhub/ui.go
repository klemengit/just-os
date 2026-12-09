// Package vpnhub is the `jos vpn` window: the GlobalProtect VPN and Tailscale
// as two tabs of one popup, plus one combined Waybar status.
package vpnhub

import (
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/just-os/jos/internal/style"
	"github.com/just-os/jos/internal/tailscale"
	"github.com/just-os/jos/internal/vpn"
)

const (
	secVPN = iota
	secTailscale
)

var tabNames = [...]string{"VPN", "Tailscale"}

// Model owns the window and holds the section models; a nil section is an
// extra that is off and gets no tab.
type Model struct {
	vpn    *vpn.Model
	ts     *tailscale.Model
	shown  []int // sections shown, in order
	active int
	w, h   int

	t0         time.Time
	FirstFrame time.Duration
}

// New builds the window. start is the section shown first.
func New(v *vpn.Model, t *tailscale.Model, start int, t0 time.Time) *Model {
	m := &Model{vpn: v, ts: t, active: start, w: 85, h: 20, t0: t0}
	if v != nil {
		v.Embedded = true
		m.shown = append(m.shown, secVPN)
	}
	if t != nil {
		t.Embedded = true
		m.shown = append(m.shown, secTailscale)
	}
	return m
}

// capturing reports whether the VPN section waits for typed text.
func (m *Model) capturing() bool { return m.vpn != nil && m.vpn.Capturing() }

// step moves to the next (d=1) or previous (d=-1) shown tab.
func (m *Model) step(d int) {
	i := slices.Index(m.shown, m.active)
	m.active = m.shown[(i+d+len(m.shown))%len(m.shown)]
}

// StartSection picks the section that is in use: VPN if it is connected or
// connecting, else Tailscale if it is connected, else VPN.
func StartSection(v vpn.State, t tailscale.State) int {
	switch {
	case v.Phase == vpn.PhaseReady || v.Pending():
		return secVPN
	case t.Connected():
		return secTailscale
	}
	return secVPN
}

func (m *Model) Init() tea.Cmd {
	var cs []tea.Cmd
	if m.vpn != nil {
		cs = append(cs, m.vpn.Init())
	}
	if m.ts != nil {
		cs = append(cs, m.ts.Init())
	}
	return tea.Batch(cs...)
}

func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
	case tea.PasteMsg:
		// only the VPN fields take text
		if m.vpn == nil {
			return m, nil
		}
		_, c := m.vpn.Update(msg)
		return m, c
	case tea.KeyPressMsg:
		return m.key(msg)
	}
	// ticks, snapshots, results: both sections keep running
	var c1, c2 tea.Cmd
	if m.vpn != nil {
		_, c1 = m.vpn.Update(msg)
	}
	if m.ts != nil {
		_, c2 = m.ts.Update(msg)
	}
	if m.capturing() {
		m.active = secVPN // a password prompt must be seen
	}
	return m, tea.Batch(c1, c2)
}

func (m *Model) key(k tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if m.capturing() {
		return m.forward(secVPN, k)
	}
	switch k.String() {
	case "q", "esc", "ctrl+c":
		return m, tea.Quit
	case "tab", "right", "l":
		m.step(1)
		return m, nil
	case "shift+tab", "left", "h":
		m.step(-1)
		return m, nil
	case "1", "2":
		if i := int(k.String()[0] - '1'); i < len(m.shown) {
			m.active = m.shown[i]
		}
		return m, nil
	}
	return m.forward(m.active, k)
}

func (m *Model) forward(sec int, k tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	var c tea.Cmd
	if sec == secVPN {
		_, c = m.vpn.Update(k)
	} else {
		_, c = m.ts.Update(k)
	}
	if m.capturing() {
		m.active = secVPN
	}
	return m, c
}

func (m *Model) View() tea.View {
	if m.FirstFrame == 0 {
		m.FirstFrame = time.Since(m.t0)
	}
	v := tea.NewView(m.Render(m.w, m.h))
	v.AltScreen = true
	return v
}

// Render draws the window into a w x h string (used by View and --once).
func (m *Model) Render(w, h int) string {
	if h < 10 || w < 30 {
		return "terminal too small"
	}
	iw := w - 4
	// The tabs are the title: icon, then "1 VPN | 2 Tailscale".
	lines := []string{style.Text("\U000F099D", style.Blue, nil, true) + "  " + m.tabs(), ""}
	bodyH := h - 4 - len(lines) - 2
	var status, help string
	var body []string
	if m.active == secVPN {
		body, status, help = m.vpn.Body(iw, bodyH), m.vpn.StatusLine(), m.vpn.Help()
	} else {
		body, status, help = m.ts.Body(iw, bodyH), m.ts.StatusLine(), m.ts.Help()
	}
	if !m.capturing() && len(m.shown) > 1 {
		help += "  " + style.Help("tab", "switch")
	}
	// Split any multi-line entries and pad, so the help line always sits at
	// the bottom and both tabs keep the same layout.
	body = strings.Split(strings.Join(body, "\n"), "\n")
	if len(body) > bodyH {
		body = body[:bodyH]
	}
	for len(body) < bodyH {
		body = append(body, "")
	}
	lines = append(lines, body...)
	lines = append(lines, status, help)
	return lipgloss.Place(w, h, lipgloss.Center, lipgloss.Center, style.Box(lines, w, h))
}

// tabs draws a segmented control: the active tab on a highlighted background.
func (m *Model) tabs() string {
	var parts []string
	for i, sec := range m.shown {
		label := " " + string(rune('1'+i)) + " " + tabNames[sec] + " "
		if len(m.shown) == 1 {
			label = " " + tabNames[sec] + " "
		}
		if sec == m.active {
			parts = append(parts, style.Text(label, style.Fg, style.Sel, true))
		} else {
			parts = append(parts, style.Text(label, style.Muted, nil, false))
		}
	}
	return strings.Join(parts, style.Text("│", style.Dim, nil, false))
}

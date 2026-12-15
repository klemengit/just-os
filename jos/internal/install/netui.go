package install

import (
	"errors"
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/just-os/jos/internal/style"
)

// Phases of the network screen.
const (
	npCheck   = iota // asking a mirror whether we are online
	npOnline         // online: shown briefly, then step 2
	npList           // Wi-Fi networks
	npPass           // password field under the chosen network
	npConnect        // iwd is connecting
	npVerify         // connected, waiting for a mirror to answer
)

type (
	onlineMsg struct{ err error }
	scanMsg   struct {
		st  WifiState
		err error
	}
	wconnMsg struct {
		net WifiNet
		err error
	}
	netNextMsg struct{}
)

// netCheck asks a mirror once; the answer decides between "online" and the list.
func (m *Model) netCheck() tea.Cmd {
	m.np, m.netErr = npCheck, ""
	return tea.Batch(func() tea.Msg { return onlineMsg{m.be.Online()} }, tick())
}

func (m *Model) netScan() tea.Cmd {
	m.scanning = true
	return func() tea.Msg {
		st, err := m.be.WifiScan()
		return scanMsg{st, err}
	}
}

// netVerify waits up to 20 s for a mirror to answer after joining a network
// (the address comes by DHCP a moment after the connection).
func (m *Model) netVerify() tea.Cmd {
	m.np = npVerify
	return tea.Batch(func() tea.Msg {
		var err error
		for end := time.Now().Add(20 * time.Second); ; {
			if err = m.be.Online(); err == nil || time.Now().After(end) {
				return onlineMsg{err}
			}
			time.Sleep(time.Second)
		}
	}, tick())
}

func (m *Model) netConnect(n WifiNet, pass string) tea.Cmd {
	m.np, m.netErr, m.netFor = npConnect, "", n.SSID
	return tea.Batch(func() tea.Msg { return wconnMsg{n, m.be.WifiConnect(n, pass)} }, tick())
}

func (m *Model) netDone() tea.Cmd {
	m.np = npOnline
	return tea.Tick(900*time.Millisecond, func(time.Time) tea.Msg { return netNextMsg{} })
}

// netUpdate handles the messages of the network screen.
func (m *Model) netUpdate(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case onlineMsg:
		if m.step != stNet { // an offline install went on without waiting for the answer
			return m, nil
		}
		if msg.err == nil {
			return m, tea.Batch(m.netDone(), m.startPrefetch())
		}
		if m.np == npVerify {
			m.np = npList
			if m.offline {
				m.netErr = fmt.Sprintf("Connected to %s, but the internet does not answer. r checks again; you can also continue without it.", m.netFor)
			} else {
				m.netErr = fmt.Sprintf("Connected to %s, but no Arch mirror answers. r checks again, s goes on anyway.", m.netFor)
			}
			return m, nil
		}
		m.np = npList
		return m, m.netScan()
	case scanMsg:
		m.scanning = false
		if msg.err != nil {
			m.netErr = msg.err.Error()
			return m, nil
		}
		keep := ""
		if n, ok := m.curNet(); ok {
			keep = n.SSID
		}
		m.wifi, m.nCur = msg.st, 0
		for i, n := range m.wifi.Networks {
			if keep != "" && n.SSID == keep {
				m.nCur = i + m.skipRows()
			}
		}
	case wconnMsg:
		switch {
		case msg.err == nil:
			m.wifi.Networks = markConnected(m.wifi.Networks, msg.net.SSID)
			return m, m.netVerify()
		case errors.Is(msg.err, ErrWrongPass):
			m.np, m.npw, m.nshow = npPass, nil, false
			m.netErr = "Wrong password for " + msg.net.SSID + ". Try again."
		default:
			m.np = npList
			m.netErr = fmt.Sprintf("Could not connect to %s: %v", msg.net.SSID, msg.err)
		}
	case netNextMsg:
		if m.step == stNet {
			m.gotoStep(stDisk, false)
		}
	}
	return m, nil
}

// skipRows is 1 on an offline ISO: the first row of the list is "Continue
// without a network" (row 0, the default); the networks follow.
func (m *Model) skipRows() int {
	if m.offline {
		return 1
	}
	return 0
}

// curNet is the network under the cursor; false on the skip row.
func (m *Model) curNet() (WifiNet, bool) {
	i := m.nCur - m.skipRows()
	if i < 0 || i >= len(m.wifi.Networks) {
		return WifiNet{}, false
	}
	return m.wifi.Networks[i], true
}

// netSkip goes on to the disk screen without a network (offline ISO only).
func (m *Model) netSkip() {
	if m.np != npPass {
		m.np = npList
	}
	m.gotoStep(stDisk, false)
}

func markConnected(nets []WifiNet, ssid string) []WifiNet {
	out := make([]WifiNet, len(nets))
	for i, n := range nets {
		n.Connected = n.SSID == ssid
		out[i] = n
	}
	return out
}

func (m *Model) netBusy() bool {
	return m.step == stNet && (m.np == npCheck || m.np == npConnect || m.np == npVerify || m.scanning)
}

func (m *Model) netKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	s := msg.String()
	if s == "ctrl+c" {
		return m, tea.Quit
	}
	switch m.np {
	case npCheck, npConnect, npVerify, npOnline:
		if s == "q" {
			return m, tea.Quit
		}
		if m.offline && (s == "s" || s == "enter") { // never wait for the network
			m.netSkip()
		}
		return m, nil
	case npPass:
		n, _ := m.curNet()
		switch s {
		case "esc":
			m.np, m.netErr = npList, ""
		case "tab":
			m.nshow = !m.nshow
		case "backspace":
			if len(m.npw) > 0 {
				m.npw = m.npw[:len(m.npw)-1]
			}
		case "ctrl+u":
			m.npw = nil
		case "enter":
			if n.Sec == "psk" && (len(m.npw) < 8 || len(m.npw) > 63) {
				m.netErr = "A Wi-Fi password has 8 to 63 characters."
				return m, nil
			}
			return m, m.netConnect(n, string(m.npw))
		default:
			if t := msg.Key().Text; t != "" && !strings.ContainsAny(t, "\r\n\x1b") {
				m.npw = append(m.npw, []rune(t)...)
			}
		}
		return m, nil
	}
	switch s {
	case "q":
		return m, tea.Quit
	case "j", "down", "ctrl+n":
		if m.nCur < len(m.wifi.Networks)-1+m.skipRows() {
			m.nCur++
		}
	case "k", "up", "ctrl+p":
		if m.nCur > 0 {
			m.nCur--
		}
	case "r":
		if !m.scanning {
			return m, m.netCheck()
		}
	case "s":
		m.gotoStep(stDisk, false)
	case "enter":
		if m.offline && m.nCur == 0 {
			m.netSkip()
			return m, nil
		}
		n, ok := m.curNet()
		if !ok || m.scanning {
			return m, nil
		}
		m.netErr = ""
		switch {
		case n.Connected:
			m.netFor = n.SSID
			return m, m.netVerify()
		case n.Sec == "8021x" && !n.Known && m.offline:
			m.netErr = "802.1X (enterprise) networks such as eduroam cannot be joined here. Continue without a network; after the install, jos wifi joins it."
		case n.Sec == "8021x" && !n.Known:
			m.netErr = "802.1X (enterprise) networks cannot be joined here. Pick another one, or plug in a cable."
		case n.Secured() && !n.Known:
			m.np, m.npw, m.nshow = npPass, nil, false
		default:
			return m, m.netConnect(n, "")
		}
	}
	return m, nil
}

// ---- view ----

// The meter uses only characters the Linux console font has.

func sigMeter(strength int) string {
	lit := 0
	switch {
	case strength >= 75:
		lit = 4
	case strength >= 50:
		lit = 3
	case strength >= 25:
		lit = 2
	case strength > 0:
		lit = 1
	}
	col := style.Green
	switch {
	case lit <= 1:
		col = style.Red
	case lit == 2:
		col = style.Yellow
	}
	return style.Text(strings.Repeat("█", lit), col, nil, false) +
		style.Text(strings.Repeat(style.Dot, 4-lit), style.Dim, nil, false)
}

func (m *Model) netRow(n WifiNet, sel bool, iw int) string {
	right := fmt.Sprintf("%-7s %3d%%", n.SecLabel(), n.Strength)
	switch {
	case m.np == npConnect && n.SSID == m.netFor:
		right = style.Text(style.Spinner(m.spin)+" connecting", style.Yellow, nil, false)
	case n.Connected:
		right = green("connected")
	case n.Known:
		right = muted("saved   ") + muted(right)
	default:
		right = muted(right)
	}
	nameW := iw - 2 - 4 - 2 - ansi.StringWidth(right) - 2
	name := style.Fit(n.SSID, max(nameW, 4))
	name += strings.Repeat(" ", max(0, nameW-ansi.StringWidth(name)))
	return bar(sel) + sigMeter(n.Strength) + "  " + style.Text(name, style.Fg, nil, sel) + "  " + right
}

func (m *Model) viewNet(iw, room int) ([]string, string) {
	out := []string{bold("Network"), muted("The install downloads its packages, so it needs the internet."), ""}
	if m.offline {
		out = []string{bold("Network (optional)")}
		for _, l := range strings.Split(ansi.Wordwrap("Everything needed is on this stick, so you can install without a network. "+
			"A network is only used for your jos-home, which is applied at your first login, once the new system is online. "+
			"A Wi-Fi network joined here is kept for the new system.", iw-2, ""), "\n") {
			out = append(out, muted(l))
		}
		out = append(out, "")
	}
	spin := style.Text(style.Spinner(m.spin), style.Blue, nil, false) + " "
	switch m.np {
	case npCheck:
		out = append(out, spin+fg("Checking the connection ..."))
		if m.offline {
			out = append(out, "", muted("No need to wait: press Enter to continue without a network."))
			return out, style.Help(style.Enter, "continue", "q", "quit")
		}
		return out, style.Help("q", "quit")
	case npOnline:
		out = append(out, green(style.Check+" Connected to the internet."))
		return out, ""
	}
	if m.offline {
		out = append(out, m.netSkipRow(m.nCur == 0), "")
	}
	head := fg("Wi-Fi")
	if m.wifi.Device != "" {
		head += "  " + muted(m.wifi.Device)
	}
	if m.scanning {
		head += "  " + style.Text(style.Spinner(m.spin)+" scanning", style.Cyan, nil, false)
	}
	out = append(out, head)
	errLines := m.netErrLines(iw)
	switch {
	case m.wifi.Device == "" && !m.scanning && m.offline:
		out = append(out, "", yellow("No Wi-Fi device found."),
			muted("Continue without a network, or plug in a cable and press r."))
	case m.wifi.Device == "" && !m.scanning:
		out = append(out, "", yellow("No Wi-Fi device found and not online."),
			muted("Plug in a network cable, then press r."))
	case len(m.wifi.Networks) == 0:
		if !m.scanning {
			out = append(out, "", muted("No networks found. Press r to scan again."))
		}
	default:
		label := fmt.Sprintf("%d networks", len(m.wifi.Networks))
		if len(m.wifi.Networks) == 1 {
			label = "1 network"
		}
		out = append(out, style.Rule(label, "", iw))
		var rows []string
		selAt := 0
		for i, n := range m.wifi.Networks {
			sel := i+m.skipRows() == m.nCur
			if sel {
				selAt = len(rows)
			}
			rows = append(rows, m.netRow(n, sel, iw))
			if sel && m.np == npPass {
				rows = append(rows, m.netPassLine())
			}
		}
		left := room - len(out) - len(errLines)
		if m.np == npVerify {
			left -= 2
		}
		a, b := window(len(rows), selAt, left)
		out = append(out, rows[a:b]...)
	}
	if m.np == npVerify {
		out = append(out, "", spin+fg("Connected to "+m.netFor+". Checking the internet ..."))
	}
	out = append(out, errLines...)
	help := style.Help("j/k", "move", style.Enter, "connect", "r", "rescan", "s", "skip", "q", "quit")
	if m.offline {
		help = style.Help("j/k", "move", style.Enter, "select", "r", "rescan", "s", "continue without", "q", "quit")
	}
	switch m.np {
	case npPass:
		help = style.Help("type", "password", "tab", "show", style.Enter, "connect", "esc", "cancel")
	case npConnect, npVerify:
		help = style.Help("q", "quit")
	}
	return out, help
}

// netSkipRow is the first row of the list on an offline ISO, the default.
func (m *Model) netSkipRow(sel bool) string {
	return bar(sel) + style.Text("Continue without a network", style.Fg, nil, sel) + "  " + muted("everything is on the stick")
}

func (m *Model) netPassLine() string {
	shown := string(m.npw)
	if !m.nshow {
		shown = strings.Repeat(style.Bullet, len(m.npw))
	}
	return "        " + muted("Password ") + fg(shown) + style.Text(style.Cursor, style.Blue, nil, false)
}

func (m *Model) netErrLines(iw int) []string {
	if m.netErr == "" {
		return nil
	}
	out := []string{""}
	for _, l := range strings.Split(ansi.Wordwrap(m.netErr, iw-2, ""), "\n") {
		out = append(out, red(l))
	}
	return out
}

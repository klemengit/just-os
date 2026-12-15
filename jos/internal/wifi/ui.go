package wifi

import (
	"context"
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/just-os/jos/internal/style"
)

type mode int

const (
	modeList mode = iota
	modePassword
	modeEnterprise
	modeForget
	modeFind // picking an institution from the 802.1X form
)

type statusKind int

const (
	stInfo statusKind = iota
	stOK
	stErr
)

type (
	snapMsg struct {
		st  State
		err error
	}
	evMsg   struct{}
	tickMsg time.Time
	connMsg struct {
		ssid string
		err  error
	}
	actMsg struct {
		ok  string
		err error
	}
)

// Model is the Bubble Tea model of the Wi-Fi screen.
type Model struct {
	be Backend
	st State

	cur   int
	off   int
	mode  mode
	pw    []rune
	show  bool
	pwErr string
	ent   *entForm

	// eduroam finder
	fin        Finder
	dir        []Institution
	find       *findState
	findCancel context.CancelFunc
	findGen    int
	w, h       int
	status     string
	skind      statusKind

	connecting string
	failed     map[string]string
	scanning   bool
	scanFrom   int64
	scanUntil  time.Time
	spin       int
	ticking    bool
	refreshing bool
	dirty      bool

	t0         time.Time
	FirstFrame time.Duration
}

// New builds the model from an already loaded snapshot so the first frame has data.
func New(be Backend, st State, t0 time.Time) *Model {
	m := &Model{be: be, st: st, t0: t0, failed: map[string]string{}, w: 72, h: 22}
	if f, ok := be.(Finder); ok {
		m.fin = f
	}
	return m
}

func (m *Model) Init() tea.Cmd {
	m.startScan()
	return tea.Batch(m.rescanCmd(), m.waitEvent(), m.tickCmd())
}

func (m *Model) startScan() {
	m.scanning = true
	m.scanFrom = m.st.LastScan
	m.scanUntil = time.Now().Add(8 * time.Second)
}

func (m *Model) rescanCmd() tea.Cmd {
	return func() tea.Msg { m.be.Rescan(); return nil }
}

func (m *Model) waitEvent() tea.Cmd {
	ch := m.be.Events()
	return func() tea.Msg {
		<-ch
		time.Sleep(200 * time.Millisecond) // coalesce bursts of signals
		return evMsg{}
	}
}

func (m *Model) snapCmd() tea.Cmd {
	m.refreshing = true
	return func() tea.Msg {
		st, err := m.be.Snapshot()
		return snapMsg{st, err}
	}
}

func (m *Model) tickCmd() tea.Cmd {
	if m.ticking || !(m.scanning || m.connecting != "" || m.busy()) {
		return nil
	}
	m.ticking = true
	return tea.Tick(100*time.Millisecond, func(t time.Time) tea.Msg { return tickMsg(t) })
}

func (m *Model) selected() (Network, bool) {
	if m.cur < 0 || m.cur >= len(m.st.Networks) {
		return Network{}, false
	}
	return m.st.Networks[m.cur], true
}

func (m *Model) setStatus(k statusKind, f string, a ...any) {
	m.skind, m.status = k, fmt.Sprintf(f, a...)
}

func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
	case tickMsg:
		m.ticking = false
		m.spin++
		if m.scanning && time.Now().After(m.scanUntil) {
			m.scanning = false
		}
		return m, m.tickCmd()
	case evMsg:
		if m.refreshing {
			m.dirty = true
			return m, m.waitEvent()
		}
		return m, tea.Batch(m.snapCmd(), m.waitEvent())
	case snapMsg:
		m.refreshing = false
		if msg.err != nil {
			m.setStatus(stErr, "%v", msg.err)
			break
		}
		var keep string
		if n, ok := m.selected(); ok {
			keep = n.SSID
		}
		m.st = msg.st
		m.cur = 0
		for i, n := range m.st.Networks {
			if n.SSID == keep {
				m.cur = i
			}
		}
		// the form belongs to the network it was opened on
		if n, _ := m.selected(); m.mode != modeList && n.SSID != keep {
			m.stopFind()
			m.mode = modeList
			m.setStatus(stErr, "%s is out of range", keep)
		} else if n.Active && m.mode != modeForget {
			m.stopFind()
			m.mode = modeList // connected meanwhile, nothing left to ask
		}
		if m.scanning && m.st.LastScan != m.scanFrom {
			m.scanning = false
		}
		if m.dirty {
			m.dirty = false
			return m, m.snapCmd()
		}
	case connMsg:
		m.connecting = ""
		if msg.err != nil {
			m.failed[msg.ssid] = msg.err.Error()
			m.setStatus(stErr, "%s: %v", msg.ssid, msg.err)
			switch msg.err {
			case ErrAuth:
				m.status += " (saved? f forgets it)"
			case ErrLogin:
				if m.ent != nil && m.ent.ssid == msg.ssid {
					m.status += ": username, password or server check"
				} else { // a saved profile
					m.status += " (f forgets it)"
				}
			}
		} else {
			if m.ent != nil && m.ent.ssid == msg.ssid {
				m.ent = nil
			}
			delete(m.failed, msg.ssid)
			m.setStatus(stOK, "Connected to %s", msg.ssid)
		}
		return m, m.snapCmd()
	case actMsg:
		if msg.err != nil {
			m.setStatus(stErr, "%v", msg.err)
		} else if msg.ok != "" {
			m.setStatus(stOK, "%s", msg.ok)
		}
		return m, m.snapCmd()
	case dirMsg, profMsg:
		return m, m.findMsg(msg)
	case tea.PasteMsg:
		if m.mode == modeFind && m.find != nil && m.find.step == findPick {
			m.find.query += strings.TrimSpace(msg.Content)
			m.refilter()
		}
		if m.mode == modePassword {
			m.pw = append(m.pw, []rune(strings.TrimSpace(msg.Content))...)
		}
		if m.mode == modeEnterprise {
			m.ent.paste(msg.Content)
		}
	case tea.KeyPressMsg:
		return m.key(msg)
	}
	return m, nil
}

func (m *Model) key(k tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	s := k.String()
	if s == "ctrl+c" {
		return m, tea.Quit
	}
	switch m.mode {
	case modePassword:
		return m.keyPassword(k, s)
	case modeEnterprise:
		return m.keyEnterprise(k, s)
	case modeFind:
		return m.keyFind(k, s)
	case modeForget:
		if n, ok := m.selected(); ok && s == "y" {
			m.mode = modeList
			return m, func() tea.Msg {
				return actMsg{ok: "Forgot " + n.SSID, err: m.be.Forget(n)}
			}
		}
		m.mode = modeList
		return m, nil
	}

	m.status = ""
	n, have := m.selected()
	switch s {
	case "q", "esc":
		return m, tea.Quit
	case "j", "down", "ctrl+n":
		if m.cur < len(m.st.Networks)-1 {
			m.cur++
		}
	case "k", "up", "ctrl+p":
		if m.cur > 0 {
			m.cur--
		}
	case "g", "home":
		m.cur = 0
	case "G", "end":
		m.cur = max(0, len(m.st.Networks)-1)
	case "r":
		m.startScan()
		return m, tea.Batch(m.rescanCmd(), m.tickCmd())
	case "w":
		on := !m.st.RadioOn
		return m, func() tea.Msg {
			return actMsg{err: m.be.SetRadio(on)}
		}
	case "d":
		if have && n.Active {
			return m, func() tea.Msg { return actMsg{ok: "Disconnected", err: m.be.Disconnect()} }
		}
	case "f":
		if have && n.Saved {
			m.mode = modeForget
		}
	case "enter":
		if !have || m.connecting != "" {
			break
		}
		if n.Active {
			m.setStatus(stInfo, "Already connected to %s", n.SSID)
			break
		}
		if n.Sec == SecEnterprise && !n.Saved {
			if m.ent == nil || m.ent.ssid != n.SSID {
				m.ent = &entForm{ssid: n.SSID}
			}
			m.ent.edited()
			m.mode = modeEnterprise
			break
		}
		if n.Sec.Secured() && !n.Saved {
			m.mode, m.pw, m.show, m.pwErr = modePassword, nil, false, ""
			break
		}
		return m, m.connect(n, Creds{})
	}
	return m, nil
}

func (m *Model) connect(n Network, c Creds) tea.Cmd {
	m.connecting = n.SSID
	delete(m.failed, n.SSID)
	return tea.Batch(m.tickCmd(), func() tea.Msg {
		return connMsg{n.SSID, m.be.Connect(n, c)}
	})
}

func (m *Model) keyPassword(k tea.KeyPressMsg, s string) (tea.Model, tea.Cmd) {
	n, _ := m.selected()
	switch s {
	case "esc":
		m.mode = modeList
	case "tab":
		m.show = !m.show
	case "backspace":
		if len(m.pw) > 0 {
			m.pw = m.pw[:len(m.pw)-1]
		}
	case "ctrl+u":
		m.pw = nil
	case "enter":
		if n.Sec != SecWEP && (len(m.pw) < 8 || len(m.pw) > 63) {
			m.pwErr = "8-63 characters"
			break
		}
		m.mode = modeList
		return m, m.connect(n, Creds{Password: string(m.pw)})
	default:
		if t := k.Key().Text; t != "" {
			m.pw = append(m.pw, []rune(t)...)
			m.pwErr = ""
		}
	}
	return m, nil
}

// ---- view ----

var bars = []string{"▂", "▄", "▆", "█"}

func meter(strength int, bg any) string {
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
	var b strings.Builder
	for i, ch := range bars {
		if i < lit {
			b.WriteString(style.Text(ch, col, selBG(bg), false))
		} else {
			b.WriteString(style.Text(ch, style.Dim, selBG(bg), false))
		}
	}
	return b.String()
}

func selBG(b any) (c interface {
	RGBA() (r, g, b, a uint32)
}) {
	if on, _ := b.(bool); on {
		return style.Sel
	}
	return nil
}

func (m *Model) row(n Network, sel bool, w int) string {
	bg := selBG(sel)
	t := func(s string, c interface{ RGBA() (r, g, b, a uint32) }, bold bool) string {
		return style.Text(s, c, bg, bold)
	}
	sp := t(" ", style.Fg, false)

	mark := sp
	if sel {
		mark = t("▌", style.Blue, false)
	}
	left := mark + sp + meter(n.Strength, sel) + sp + sp

	// right-hand part
	var right string
	switch {
	case m.connecting == n.SSID:
		right = t(style.Spinner(m.spin)+" connecting…", style.Yellow, false)
	case m.failed[n.SSID] != "":
		right = t("✗ "+m.failed[n.SSID], style.Red, false)
	case n.Active:
		right = t(m.st.IP, style.Cyan, false)
	default:
		icon, col := "\uf023", style.Muted
		if n.Sec.Secured() {
			icon = "\uf023"
		} else {
			icon, col = "\uf09c", style.Yellow
		}
		saved := " "
		if n.Saved {
			saved = "\uf005"
		}
		right = t(icon, col, false) + sp + t(fmt.Sprintf("%-6s", n.Sec), col, false) + sp +
			t(saved, style.Blue, false) + sp + t(fmt.Sprintf("%3d%%", n.Strength), style.Muted, false)
	}
	rw := lipgloss.Width(right)
	nameW := w - lipgloss.Width(left) - rw - 1
	name := n.SSID
	nameCol := style.Fg
	if n.Active {
		nameCol = style.Green
	}
	name = style.Fit(t(name, nameCol, n.Active || sel), nameW)
	if lipgloss.Width(name) > 0 && nameW > 0 {
		// Fit pads with plain spaces; repaint the pad in the row colour
		name = fitBG(t(n.SSID, nameCol, n.Active || sel), nameW, bg)
	}
	return left + name + sp + right
}

func fitBG(s string, w int, bg interface{ RGBA() (r, g, b, a uint32) }) string {
	if lipgloss.Width(s) > w {
		return style.Fit(s, w)
	}
	return s + style.Text(strings.Repeat(" ", w-lipgloss.Width(s)), style.Fg, bg, false)
}

func (m *Model) View() tea.View {
	if m.FirstFrame == 0 {
		m.FirstFrame = time.Since(m.t0)
	}
	v := tea.NewView(m.render(m.w, m.h))
	v.AltScreen = true
	return v
}

// Render draws the screen into a w x h string (used by View and --once).
func (m *Model) Render(w, h int) string { return m.render(w, h) }

func (m *Model) render(termW, termH int) string {
	bw := termW
	bh := termH
	if bh < 6 || bw < 24 {
		return "terminal too small"
	}
	iw := bw - 4
	var lines []string

	// title
	title := style.Text("\uf1eb", style.Blue, nil, true) + "  " + style.Text("Wi-Fi", style.Fg, nil, true)
	if m.st.Device != "" {
		title += "  " + style.Text(m.st.Device, style.Muted, nil, false)
	}
	var right string
	if m.scanning && m.st.RadioOn {
		right = style.Text(style.Spinner(m.spin)+" scanning", style.Cyan, nil, false) + "  "
	}
	if m.st.RadioOn {
		right += style.Text("● on", style.Green, nil, false)
	} else {
		right += style.Text("○ off", style.Red, nil, false)
	}
	gap := iw - lipgloss.Width(title) - lipgloss.Width(right)
	if gap < 1 {
		gap = 1
	}
	lines = append(lines, title+strings.Repeat(" ", gap)+right, m.inUseLine(), "")

	nets := m.st.Networks
	bodyH := (bh - 2) - 3 - 2 // inner minus title+in-use+blank minus status+help
	switch {
	case !m.st.Present:
		lines = append(lines, style.Text("No Wi-Fi device found.", style.Muted, nil, false))
	case !m.st.RadioOn:
		lines = append(lines, style.Text("Wi-Fi is off. Press ", style.Muted, nil, false)+
			style.Text("w", style.Fg, nil, false)+style.Text(" to turn it on.", style.Muted, nil, false))
	case len(nets) == 0:
		lines = append(lines, style.Text("No networks yet. Scanning…", style.Muted, nil, false))
	default:
		start := 0
		if nets[0].Active {
			lines = append(lines, m.row(nets[0], m.cur == 0, iw))
			bodyH--
			start = 1
		}
		rest := nets[start:]
		lines = append(lines, "") // rule line, filled below
		ruleAt := len(lines) - 1
		bodyH--

		// build list lines, with the password input under the selected row
		var ll []string
		selFirst, selLast := 0, 0
		for i, n := range rest {
			sel := m.cur == i+start
			if sel {
				selFirst = len(ll)
			}
			ll = append(ll, m.row(n, sel, iw))
			if sel && m.mode == modePassword {
				ll = append(ll, m.pwLine(iw))
			}
			if sel && m.mode == modeEnterprise {
				ll = append(ll, m.ent.lines(iw)...)
			}
			if sel && m.mode == modeFind && m.find != nil {
				ll = append(ll, m.findLines(iw, bodyH-1)...)
			}
			if sel {
				selLast = len(ll) - 1
				// a short window cannot show the whole form: follow the field
				if m.mode == modeEnterprise && selLast-selFirst >= bodyH {
					selLast = selFirst + 1 + m.ent.cur
					if m.ent.cur > 0 {
						selFirst = selLast
					}
				}
			}
		}
		if bodyH < 1 {
			bodyH = 1
		}
		if selFirst < m.off {
			m.off = selFirst
		}
		if selLast >= m.off+bodyH {
			m.off = selLast - bodyH + 1
		}
		m.off = max(0, min(m.off, max(0, len(ll)-bodyH)))
		end := min(len(ll), m.off+bodyH)
		arrows := ""
		if m.off > 0 {
			arrows += "↑"
		}
		if end < len(ll) {
			arrows += "↓"
		}
		label := fmt.Sprintf("%d networks", len(rest))
		if len(rest) == 1 {
			label = "1 network"
		}
		lines[ruleAt] = style.Rule(label, arrows, iw)
		lines = append(lines, ll[m.off:end]...)
	}

	// pad to the bottom, then status and help
	for len(lines) < bh-2-2 {
		lines = append(lines, "")
	}
	lines = lines[:bh-2-2]
	lines = append(lines, m.statusLine(), m.helpLine())
	box := style.Box(lines, bw, bh)
	return lipgloss.Place(termW, termH, lipgloss.Center, lipgloss.Center, box)
}

// inUseLine says which connection carries the internet traffic.
func (m *Model) inUseLine() string {
	label := style.Text("In use: ", style.Muted, nil, false)
	p := m.st.Primary
	if p == nil {
		return label + style.Text("Not connected", style.Muted, nil, false)
	}
	kind := "Ethernet"
	detail := p.Iface
	switch p.Kind {
	case "wifi":
		kind = "Wi-Fi"
		if p.Name != "" {
			detail = p.Name
		}
	case "other":
		kind = p.Name
	}
	out := label + style.Text(kind, style.Green, nil, true) + "  " + style.Text(detail, style.Fg, nil, false)
	if p.IP != "" {
		out += "  " + style.Text(p.IP, style.Cyan, nil, false)
	}
	return out
}

func (m *Model) pwLine(w int) string {
	shown := string(m.pw)
	if !m.show {
		shown = strings.Repeat("•", len(m.pw))
	}
	l := "     " + style.Text("Password ", style.Muted, nil, false) +
		style.Text(shown, style.Fg, nil, false) + style.Text("▏", style.Blue, nil, false)
	if m.pwErr != "" {
		l += "  " + style.Text(m.pwErr, style.Red, nil, false)
	}
	return l
}

func (m *Model) statusLine() string {
	if m.mode == modeForget {
		if n, ok := m.selected(); ok {
			return style.Text("Forget ", style.Yellow, nil, false) + style.Text(n.SSID, style.Fg, nil, true) +
				style.Text("?", style.Yellow, nil, false)
		}
	}
	if m.mode == modeEnterprise && m.ent.warned {
		return style.Text("Not verified, may be a fake. ⏎ again: connect", style.Yellow, nil, false)
	}
	if m.mode == modeEnterprise && m.status == "" && m.ent.ssid == "eduroam" {
		return style.Text("Press ^f to find your institution: fills in the server and the CA", style.Dim, nil, false)
	}
	switch m.skind {
	case stOK:
		if m.status != "" {
			return style.Text("✓ "+m.status, style.Green, nil, false)
		}
	case stErr:
		if m.status != "" {
			return style.Text("✗ "+m.status, style.Red, nil, false)
		}
	default:
		if m.status != "" {
			return style.Text(m.status, style.Muted, nil, false)
		}
	}
	return ""
}

func (m *Model) helpLine() string {
	switch m.mode {
	case modePassword:
		return style.Help("⏎", "connect", "tab", "show", "^u", "clear", "esc", "cancel")
	case modeEnterprise:
		return style.Help("tab", "next", "⏎", "connect", "^f", "find eduroam", "^s", "show", "esc", "cancel")
	case modeFind:
		return findHelp()
	case modeForget:
		return style.Help("y", "forget", "esc", "cancel")
	}
	return style.Help("j/k", "move", "⏎", "connect", "d", "disconnect", "f", "forget", "r", "scan", "w", "radio", "q", "quit")
}

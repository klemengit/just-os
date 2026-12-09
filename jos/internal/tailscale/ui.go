package tailscale

import (
	"image/color"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/just-os/jos/internal/style"
)

type (
	snapMsg struct {
		st  State
		err error
	}
	tickMsg time.Time
	doneMsg struct {
		ok  string
		err error
	}
)

// Model is the Bubble Tea model of the Tailscale screen.
//
// Selectable rows, in order: 0 = Tailscale switch, 1 = exit node switch,
// then one row per exit node option, then one row per peer (dim, read only).
type Model struct {
	be     Backend
	st     State
	cur    int
	scroll int
	w, h   int
	status string
	isErr  bool
	busy   bool

	// Embedded replaces the title row by a state line; the parent shows the title.
	Embedded bool

	t0         time.Time
	FirstFrame time.Duration
}

// New builds the model from an already loaded snapshot so the first frame has data.
func New(be Backend, st State, t0 time.Time) *Model {
	return &Model{be: be, st: st, t0: t0, w: 72, h: 24}
}

// SetError shows err in the status line.
func (m *Model) SetError(s string) { m.status, m.isErr = s, true }

func (m *Model) rows() int { return 2 + len(m.st.ExitOptions()) + len(m.st.Peers) }

func (m *Model) Init() tea.Cmd { return m.tickCmd() }

func (m *Model) tickCmd() tea.Cmd {
	return tea.Tick(5*time.Second, func(t time.Time) tea.Msg { return tickMsg(t) })
}

func (m *Model) snapCmd() tea.Cmd {
	return func() tea.Msg {
		st, err := m.be.Snapshot()
		return snapMsg{st, err}
	}
}

func (m *Model) act(ok string, f func() error) tea.Cmd {
	m.busy = true
	m.status, m.isErr = "working...", false
	return func() tea.Msg { return doneMsg{ok, f()} }
}

func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
	case tickMsg:
		return m, tea.Batch(m.snapCmd(), m.tickCmd())
	case snapMsg:
		if msg.err != nil {
			m.status, m.isErr = msg.err.Error(), true
		}
		m.st = msg.st
		m.cur = max(0, min(m.cur, m.rows()-1))
	case doneMsg:
		m.busy = false
		if msg.err != nil {
			m.status, m.isErr = msg.err.Error(), true
		} else {
			m.status, m.isErr = msg.ok, false
		}
		return m, m.snapCmd()
	case tea.KeyPressMsg:
		return m.key(msg.String())
	}
	return m, nil
}

func (m *Model) key(s string) (tea.Model, tea.Cmd) {
	switch s {
	case "q", "esc", "ctrl+c":
		return m, tea.Quit
	case "j", "down", "ctrl+n":
		m.cur = min(m.cur+1, m.rows()-1)
	case "k", "up", "ctrl+p":
		m.cur = max(m.cur-1, 0)
	case "g", "home":
		m.cur = 0
	case "G", "end":
		m.cur = m.rows() - 1
	case "r":
		m.status = ""
		return m, m.snapCmd()
	case "enter", "space", " ":
		if m.busy {
			return m, nil
		}
		return m, m.activate()
	}
	return m, nil
}

// activate handles Enter or space on the current row.
func (m *Model) activate() tea.Cmd {
	m.status = ""
	st := m.st
	opts := st.ExitOptions()
	switch {
	case st.Status == StNotInstalled:
		m.status, m.isErr = "tailscale is not installed", true
	case m.cur == 0:
		if st.Status == StNeedsLogin {
			m.status, m.isErr = "needs login: run `tailscale up` in a terminal", true
			return nil
		}
		if st.Connected() {
			return m.act("Tailscale is down", func() error { return m.be.SetUp(false) })
		}
		return m.act("Tailscale is up", func() error { return m.be.SetUp(true) })
	case m.cur >= 1 && m.cur < 2+len(opts):
		if !st.Connected() {
			m.status, m.isErr = "connect Tailscale first", true
			return nil
		}
		if _, on := st.ExitNode(); on && m.cur == 1 {
			return m.act("Exit node off", func() error { return m.be.SetExitNode("") })
		}
		var n Node
		if m.cur == 1 {
			found := false
			for _, o := range opts {
				if o.Online {
					n, found = o, true
					break
				}
			}
			if !found {
				m.status, m.isErr = "no exit node is online", true
				return nil
			}
		} else {
			n = opts[m.cur-2]
		}
		if n.ExitActive {
			return m.act("Exit node off", func() error { return m.be.SetExitNode("") })
		}
		if !n.Online {
			m.status, m.isErr = n.Name+" is offline", true
			return nil
		}
		return m.act("Exit node: "+n.Name, func() error { return m.be.SetExitNode(n.IP) })
	}
	return nil
}

// ---- view ----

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

type colour = color.Color

const (
	icon      = "\U000F0582" // nf-md-vpn
	toggleOn  = ""
	toggleOff = ""
)

func field(label, value string) string {
	return style.Text(label+strings.Repeat(" ", max(0, 10-len(label))), style.Muted, nil, false) + style.Text(value, style.Fg, nil, false)
}

func (m *Model) stateColour() colour {
	switch m.st.Status {
	case StConnected:
		return style.Green
	case StNeedsLogin:
		return style.Yellow
	case StUnknown:
		return style.Red
	}
	return style.Muted
}

func (m *Model) render(termW, termH int) string {
	bw, bh := termW, termH
	if bh < 8 || bw < 30 {
		return "terminal too small"
	}
	lines := m.Body(bw-4, bh-4)
	lines = append(lines, m.StatusLine(), m.Help())
	return lipgloss.Place(termW, termH, lipgloss.Center, lipgloss.Center, style.Box(lines, bw, bh))
}

// Help is the key help line.
func (m *Model) Help() string {
	return style.Help("j/k", "move", "⏎", "toggle/pick", "r", "refresh", "q", "quit")
}

// Body draws the content into exactly h lines of iw cells (no frame, no help).
func (m *Model) Body(iw, h int) []string {
	st := m.st

	var head []string
	title := style.Text(icon, style.Blue, nil, true) + "  " + style.Text("Tailscale", style.Fg, nil, true)
	right := style.Text("● ", m.stateColour(), nil, false) + style.Text(st.Status, m.stateColour(), nil, false)
	gap := max(1, iw-lipgloss.Width(title)-lipgloss.Width(right))
	if m.Embedded {
		// compact: state, IP, machine and tailnet on one row
		row := right
		for _, v := range []string{st.SelfIP, st.Name, st.Tailnet} {
			if v != "" && (st.Status == StConnected || st.Status == StStopped) {
				row += style.Text("   ", style.Fg, nil, false) + style.Text(v, style.Fg, nil, false)
			}
		}
		head = append(head, row, "")
	} else {
		head = append(head, title+strings.Repeat(" ", gap)+right, "")
	}
	if m.Embedded {
		if st.Status == StNotInstalled {
			head = append(head[:len(head)-1], style.Text("Install the tailscale package first.", style.Muted, nil, false), "")
		} else if st.Status == StNeedsLogin {
			head = append(head[:len(head)-1], style.Text("Sign in with `tailscale up` in a terminal.", style.Muted, nil, false), "")
		}
	} else if st.Status == StConnected || st.Status == StStopped {
		if st.SelfIP != "" {
			head = append(head, field("IP", st.SelfIP))
		}
		if st.Name != "" {
			head = append(head, field("Machine", st.Name))
		}
		if st.Tailnet != "" {
			head = append(head, field("Tailnet", st.Tailnet))
		}
		head = append(head, "")
	} else if st.Status == StNotInstalled {
		head = append(head, style.Text("Install the tailscale package first.", style.Muted, nil, false), "")
	} else if st.Status == StNeedsLogin {
		head = append(head, style.Text("Sign in with `tailscale up` in a terminal.", style.Muted, nil, false), "")
	}

	// body: scrollable
	var body []string
	curLine := 0
	mark := func(idx int) {
		if idx == m.cur {
			curLine = len(body)
		}
	}
	mark(0)
	body = append(body, m.switchRow(0, "Tailscale", st.Connected(), iw))
	exitOn := false
	exitName := ""
	if n, ok := st.ExitNode(); ok {
		exitOn, exitName = true, n.Name
	}
	mark(1)
	body = append(body, m.switchRow(1, "Exit node", exitOn, iw, exitName))

	opts := st.ExitOptions()
	body = append(body, "", style.Rule("exit nodes", "", iw))
	if len(opts) == 0 {
		body = append(body, style.Text("No exit nodes in this tailnet.", style.Dim, nil, false))
	}
	for i, o := range opts {
		mark(2 + i)
		body = append(body, m.nodeRow(2+i, o, iw, true))
	}
	body = append(body, "", style.Rule("peers", "", iw))
	if len(st.Peers) == 0 {
		body = append(body, style.Text("No other machines.", style.Dim, nil, false))
	}
	for i, p := range st.Peers {
		mark(2 + len(opts) + i)
		body = append(body, m.nodeRow(2+len(opts)+i, p, iw, false))
	}

	avail := h - len(head)
	if avail < 1 {
		avail = 1
	}
	if curLine < m.scroll {
		m.scroll = curLine
	}
	if curLine >= m.scroll+avail {
		m.scroll = curLine - avail + 1
	}
	m.scroll = max(0, min(m.scroll, max(0, len(body)-avail)))
	// at the top of the list show the whole first screen including rules
	if m.cur == 0 {
		m.scroll = 0
	}
	end := min(len(body), m.scroll+avail)
	view := append([]string{}, body[m.scroll:end]...)
	if m.scroll > 0 && len(view) > 0 {
		view[0] = style.Text("▲ more", style.Dim, nil, false)
	}
	if end < len(body) && len(view) > 0 {
		view[len(view)-1] = style.Text("▼ more", style.Dim, nil, false)
	}

	lines := append(head, view...)
	for len(lines) < h {
		lines = append(lines, "")
	}
	return lines[:h]
}

func (m *Model) bg(i int) colour {
	if i == m.cur {
		return style.Sel
	}
	return nil
}

func (m *Model) switchRow(i int, label string, on bool, w int, extra ...string) string {
	bg := m.bg(i)
	t := func(s string, c colour, bold bool) string { return style.Text(s, c, bg, bold) }
	mk := t(" ", style.Fg, false)
	if i == m.cur {
		mk = t("▌", style.Blue, false)
	}
	enabled := m.st.Status != StNotInstalled && (i == 0 || m.st.Connected())
	tog, col := toggleOff, style.Muted
	if on {
		tog, col = toggleOn, style.Green
	}
	if !enabled {
		col = style.Dim
	}
	lc := style.Fg
	if !enabled {
		lc = style.Muted
	}
	left := mk + t(" ", style.Fg, false) + t(tog, col, false) + t("  ", style.Fg, false) + t(label, lc, i == m.cur)
	r := ""
	switch {
	case i == 1 && !m.st.Connected():
		r = t("needs Tailscale", style.Dim, false)
	case len(extra) > 0 && extra[0] != "":
		r = t(extra[0], style.Green, false)
	case on:
		r = t("on", style.Green, false)
	default:
		r = t("off", style.Muted, false)
	}
	pad := max(1, w-lipgloss.Width(left)-lipgloss.Width(r))
	return style.Fit(left+t(strings.Repeat(" ", pad), style.Fg, false)+r, w)
}

func (m *Model) nodeRow(i int, n Node, w int, pick bool) string {
	bg := m.bg(i)
	t := func(s string, c colour, bold bool) string { return style.Text(s, c, bg, bold) }
	mk := t(" ", style.Fg, false)
	if i == m.cur {
		mk = t("▌", style.Blue, false)
	}
	dot, dc := "●", style.Green
	if !n.Online {
		dc = style.Dim
	}
	nameCol := style.Muted
	if pick {
		nameCol = style.Fg
		if !n.Online {
			nameCol = style.Muted
		}
		if n.ExitActive {
			nameCol = style.Green
		}
	} else if !n.Online {
		nameCol = style.Dim
	}
	left := mk + t(" ", style.Fg, false) + t(dot, dc, false) + t("  ", style.Fg, false) + t(n.Name, nameCol, n.ExitActive)
	var rs []string
	if n.Country != "" {
		rs = append(rs, t(n.Country, style.Muted, false))
	}
	if n.ExitActive {
		rs = append(rs, t("active", style.Green, false))
	} else if pick && !n.Online {
		rs = append(rs, t("offline", style.Dim, false))
	}
	ipCol := style.Dim
	if pick {
		ipCol = style.Muted
	}
	rs = append(rs, t(n.IP, ipCol, false))
	r := strings.Join(rs, t("  ", style.Fg, false))
	pad := max(1, w-lipgloss.Width(left)-lipgloss.Width(r))
	return style.Fit(left+t(strings.Repeat(" ", pad), style.Fg, false)+r, w)
}

// StatusLine is the last action result, or empty.
func (m *Model) StatusLine() string {
	if m.status == "" {
		return ""
	}
	if m.isErr {
		return style.Text(m.status, style.Red, nil, false)
	}
	return style.Text(m.status, style.Green, nil, false)
}

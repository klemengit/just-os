package agents

import (
	"errors"
	"fmt"
	"image/color"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/just-os/jos/internal/style"
)

const refreshEvery = 3 * time.Minute

type (
	snapMsg struct {
		st  State
		err error
	}
	refreshMsg time.Time
	spinMsg    time.Time
	doneMsg    struct {
		text string
		err  error
	}
)

// Model is the Bubble Tea model of the agents screen.
type Model struct {
	be      Backend
	st      State
	err     error
	loaded  bool // first load finished
	loading bool // a load is running
	busy    bool // a switch is running
	cur     int
	off     int // first visible body line
	spin    int
	w, h    int
	status  string
	isErr   bool

	t0         time.Time
	FirstFrame time.Duration
}

// New builds the model in the loading state; Init starts the first load.
func New(be Backend, t0 time.Time) *Model {
	return &Model{be: be, t0: t0, w: 85, h: 20, loading: true}
}

// setLoaded stores a finished load. The first time it puts the cursor on the
// active account; afterwards the cursor stays on the same account number.
func (m *Model) setLoaded(st State, err error) {
	m.loading = false
	if err != nil {
		m.err = err
		return
	}
	var num int
	if m.loaded && m.cur < len(m.st.Accounts) {
		num = m.st.Accounts[m.cur].Number
	}
	m.err = nil
	m.st = st
	for i, a := range st.Accounts {
		if (!m.loaded && a.Active) || (m.loaded && a.Number == num) {
			m.cur = i
		}
	}
	m.loaded = true
	m.cur = max(0, min(m.cur, len(st.Accounts)-1))
}

func (m *Model) Init() tea.Cmd {
	return tea.Batch(m.snapCmd(), m.refreshCmd(), m.spinCmd())
}

func (m *Model) refreshCmd() tea.Cmd {
	return tea.Tick(refreshEvery, func(t time.Time) tea.Msg { return refreshMsg(t) })
}

func (m *Model) spinCmd() tea.Cmd {
	return tea.Tick(120*time.Millisecond, func(t time.Time) tea.Msg { return spinMsg(t) })
}

func (m *Model) snapCmd() tea.Cmd {
	m.loading = true
	be := m.be
	return func() tea.Msg {
		st, err := be.Snapshot()
		return snapMsg{st, err}
	}
}

func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
	case refreshMsg:
		if m.loading || m.busy {
			return m, m.refreshCmd()
		}
		return m, tea.Batch(m.snapCmd(), m.refreshCmd(), m.spinCmd())
	case spinMsg:
		if m.loading || m.busy {
			m.spin++
			return m, m.spinCmd()
		}
	case snapMsg:
		m.setLoaded(msg.st, msg.err)
	case doneMsg:
		m.busy = false
		if msg.err != nil {
			m.status, m.isErr = msg.err.Error(), true
		} else {
			m.status, m.isErr = msg.text, false
		}
		return m, tea.Batch(m.snapCmd(), m.spinCmd())
	case tea.KeyPressMsg:
		return m.key(msg.String())
	}
	return m, nil
}

func (m *Model) key(s string) (tea.Model, tea.Cmd) {
	m.status = ""
	switch s {
	case "q", "esc", "ctrl+c":
		return m, tea.Quit
	case "j", "down", "ctrl+n":
		if m.cur < len(m.st.Accounts)-1 {
			m.cur++
		}
	case "k", "up", "ctrl+p":
		if m.cur > 0 {
			m.cur--
		}
	case "r":
		if !m.loading && !m.busy {
			return m, tea.Batch(m.snapCmd(), m.spinCmd())
		}
	case "enter":
		if m.busy || m.cur >= len(m.st.Accounts) {
			return m, nil
		}
		n := m.st.Accounts[m.cur].Number
		m.busy = true
		be := m.be
		return m, tea.Batch(m.spinCmd(), func() tea.Msg {
			t, err := be.Switch(n)
			return doneMsg{t, err}
		})
	case "a":
		if m.busy {
			return m, nil
		}
		m.busy = true
		be := m.be
		return m, tea.Batch(m.spinCmd(), func() tea.Msg {
			t, err := be.Add()
			return doneMsg{t, err}
		})
	case "b":
		if m.busy {
			return m, nil
		}
		m.busy = true
		be := m.be
		return m, tea.Batch(m.spinCmd(), func() tea.Msg {
			t, err := be.Best()
			return doneMsg{t, err}
		})
	}
	return m, nil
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

type col = color.Color

func usageColor(pct float64) col {
	switch {
	case pct < 70:
		return style.Green
	case pct < 90:
		return style.Yellow
	}
	return style.Red
}

func bar(pct float64, w int, c col, bg col) string {
	if w < 1 {
		return ""
	}
	n := max(0, min(w, int(pct*float64(w)/100+0.5)))
	return style.Text(strings.Repeat("━", n), c, bg, false) +
		style.Text(strings.Repeat("━", w-n), style.Dim, bg, false)
}

// limitRow draws "label  bar  pct  resets in ...". dim makes the row quieter.
func limitRow(prefix string, label string, labelW int, l Limit, iw int, dim bool, bg col) string {
	t := func(s string, c col) string { return style.Text(s, c, bg, false) }
	lc := style.Fg
	if dim {
		lc = style.Muted
	}
	head := prefix + t(fmt.Sprintf("%-*s", labelW, label), lc) + t("  ", style.Fg)
	if l.Pct < 0 {
		return head + t("no data", style.Dim)
	}
	reset := ""
	if l.Countdown != "" {
		reset = "resets in " + l.Countdown
	}
	pctS := fmt.Sprintf("%3.0f%%", l.Pct)
	barW := iw - lipgloss.Width(head) - len(pctS) - 2 - len(reset) - 2
	barW = max(6, min(barW, 40))
	bc := usageColor(l.Pct)
	pc := style.Fg
	if dim {
		bc, pc = style.Muted, style.Muted
	}
	return head + bar(l.Pct, barW, bc, bg) + t(" ", style.Fg) + t(pctS, pc) + t("  ", style.Fg) + t(reset, style.Muted)
}

// block renders one account; the header line is the first element.
func (m *Model) block(i int, labelW, iw int) []string {
	a := m.st.Accounts[i]
	sel := i == m.cur
	var bg col
	mark := " "
	if sel {
		bg = style.Sel
		mark = style.Text("▌", style.Blue, nil, false)
	}
	t := func(s string, c col, bold bool) string { return style.Text(s, c, bg, bold) }
	pre := mark + t("  ", style.Fg, false)

	numCol := style.Muted
	nameCol := style.Fg
	if a.Active {
		numCol, nameCol = style.Green, style.Green
	}
	left := mark + t(" ", style.Fg, false) + t(fmt.Sprint(a.Number), numCol, true) + t("  ", style.Fg, false) + t(a.Name(), nameCol, a.Active || sel)
	if a.Alias != "" && a.Email != "" {
		left += t("  "+a.Email, style.Muted, false)
	}
	right := ""
	if a.Status != "" && a.Status != "ok" {
		right = t(strings.ReplaceAll(a.Status, "_", " "), style.Yellow, false)
	}
	if a.Active {
		if right != "" {
			right += t("  ", style.Fg, false)
		}
		right += t("● active", style.Green, false)
	}
	pad := max(1, iw-lipgloss.Width(left)-lipgloss.Width(right))
	lines := []string{style.Fit(left+t(strings.Repeat(" ", pad), style.Fg, false)+right, iw)}

	row := func(label string, l Limit, dim bool) {
		lines = append(lines, padBg(limitRow(pre, label, labelW, l, iw, dim, bg), iw, bg))
	}
	row("5h", a.FiveHour, false)
	row("7d", a.SevenDay, false)
	for _, s := range a.Scoped {
		row(s.Name, s, true)
	}
	return lines
}

// padBg pads a line to w cells, filling with the background colour.
func padBg(s string, w int, bg col) string {
	n := w - lipgloss.Width(s)
	if n <= 0 {
		return style.Fit(s, w)
	}
	return s + style.Text(strings.Repeat(" ", n), style.Fg, bg, false)
}

func (m *Model) render(termW, termH int) string {
	bw, bh := termW, termH
	if bh < 8 || bw < 30 {
		return "terminal too small"
	}
	iw := bw - 4
	var lines []string

	title := style.Text("󰚩", style.Blue, nil, true) + "  " + style.Text("Agents", style.Fg, nil, true)
	right := ""
	switch {
	case m.busy:
		right = style.Text(style.Spinner(m.spin)+" switching", style.Muted, nil, false)
	case m.loading && m.loaded:
		right = style.Text(style.Spinner(m.spin)+" refreshing", style.Muted, nil, false)
	}
	gap := max(1, iw-lipgloss.Width(title)-lipgloss.Width(right))
	lines = append(lines, title+strings.Repeat(" ", gap)+right, "")

	bodyH := bh - 2 - 2 - len(lines) - 1 // one blank row above the status line
	var body []string
	switch {
	case !m.loaded && m.err == nil:
		body = []string{style.Text(style.Spinner(m.spin)+" loading usage...", style.Muted, nil, false)}
	case m.err != nil && !m.loaded:
		if errors.Is(m.err, ErrNoCswap) {
			body = []string{style.Text("claude-swap (cswap) is not installed: uv tool install claude-swap", style.Dim, nil, false)}
		} else {
			body = []string{style.Text(m.err.Error(), style.Red, nil, false)}
		}
	case len(m.st.Accounts) == 0:
		body = []string{style.Text("No accounts. Press a to add the one Claude Code is signed in as", style.Dim, nil, false)}
	default:
		labelW := 2
		for _, a := range m.st.Accounts {
			for _, s := range a.Scoped {
				labelW = max(labelW, lipgloss.Width(s.Name))
			}
		}
		starts := make([]int, len(m.st.Accounts))
		ends := make([]int, len(m.st.Accounts))
		for i := range m.st.Accounts {
			if i > 0 {
				body = append(body, "")
			}
			starts[i] = len(body)
			body = append(body, m.block(i, labelW, iw)...)
			ends[i] = len(body)
		}
		// keep the selected block in view
		if ends[m.cur]-m.off > bodyH {
			m.off = ends[m.cur] - bodyH
		}
		if starts[m.cur] < m.off {
			m.off = starts[m.cur]
		}
		m.off = max(0, min(m.off, len(body)-bodyH))
		if len(body) > bodyH {
			more := ""
			if m.off > 0 {
				more += "↑"
			}
			if m.off+bodyH < len(body) {
				more += "↓"
			}
			lines[0] = title + strings.Repeat(" ", max(1, iw-lipgloss.Width(title)-lipgloss.Width(right)-lipgloss.Width(more)-1)) +
				right + style.Text(" "+more, style.Muted, nil, false)
		}
		body = body[m.off:]
	}
	lines = append(lines, body...)
	for len(lines) < bh-2-2 {
		lines = append(lines, "")
	}
	lines = lines[:bh-2-2]
	lines = append(lines, m.statusLine(), style.Help("j/k", "move", "⏎", "switch", "b", "best", "a", "add", "r", "refresh", "q", "quit"))
	box := style.Box(lines, bw, bh)
	return lipgloss.Place(termW, termH, lipgloss.Center, lipgloss.Center, box)
}

func (m *Model) statusLine() string {
	if m.status == "" {
		return ""
	}
	if m.isErr {
		return style.Text(m.status, style.Red, nil, false)
	}
	return style.Text(m.status, style.Green, nil, false)
}

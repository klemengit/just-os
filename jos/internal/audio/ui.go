package audio

import (
	"fmt"
	"image/color"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/just-os/jos/internal/style"
)

const (
	secOut = iota
	secIn
)

var secNames = [...]string{"Output", "Input"}

type (
	snapMsg struct {
		st  State
		err error
	}
	tickMsg time.Time
	actMsg  struct{ err error }
)

// Model is the Bubble Tea model of the audio screen.
type Model struct {
	be     Backend
	st     State
	sec    int       // focused section
	cur    [2]string // selected device (node name) per section
	w, h   int
	status string
	isErr  bool

	t0         time.Time
	FirstFrame time.Duration
}

// New builds the model from an already loaded snapshot so the first frame has data.
func New(be Backend, st State, t0 time.Time) *Model {
	m := &Model{be: be, t0: t0, w: 85, h: 20}
	m.setState(st)
	return m
}

func (m *Model) list(sec int) []Device {
	if sec == secOut {
		return m.st.Sinks
	}
	return m.st.Sources
}

// idx is the cursor row of a section. The cursor follows the device by name,
// so devices that appear or vanish (Bluetooth) do not move it; if the device
// is gone, it falls back to the default one.
func (m *Model) idx(sec int) int {
	l := m.list(sec)
	for i, d := range l {
		if d.Name == m.cur[sec] {
			return i
		}
	}
	for i, d := range l {
		if d.Default {
			return i
		}
	}
	return 0
}

func (m *Model) setState(st State) {
	for sec := range m.cur {
		m.st = st // idx reads m.st; the old name is looked up in the new list
		if l := m.list(sec); len(l) > 0 {
			m.cur[sec] = l[m.idx(sec)].Name
		}
	}
}

func (m *Model) Init() tea.Cmd { return m.tickCmd() }

func (m *Model) tickCmd() tea.Cmd {
	return tea.Tick(time.Second, func(t time.Time) tea.Msg { return tickMsg(t) })
}

func (m *Model) snapCmd() tea.Cmd {
	return func() tea.Msg {
		st, err := m.be.Snapshot()
		return snapMsg{st, err}
	}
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
		} else {
			m.setState(msg.st)
		}
	case actMsg:
		if msg.err != nil {
			m.status, m.isErr = msg.err.Error(), true
		}
		return m, m.snapCmd()
	case tea.KeyPressMsg:
		return m.key(msg.String())
	}
	return m, nil
}

func (m *Model) act(f func() error) tea.Cmd {
	return func() tea.Msg { return actMsg{f()} }
}

func (m *Model) key(s string) (tea.Model, tea.Cmd) {
	m.status, m.isErr = "", false
	l := m.list(m.sec)
	i := m.idx(m.sec)
	mst := master(l)
	switch s {
	case "q", "esc", "ctrl+c":
		return m, tea.Quit
	case "tab", "shift+tab":
		m.sec = 1 - m.sec
	case "1":
		m.sec = secOut
	case "2":
		m.sec = secIn
	case "j", "down", "ctrl+n":
		if i < len(l)-1 {
			m.cur[m.sec] = l[i+1].Name
		}
	case "k", "up", "ctrl+p":
		if i > 0 {
			m.cur[m.sec] = l[i-1].Name
		}
	case "h", "left", "l", "right":
		if mst == nil {
			break
		}
		d, id := 5, mst.ID
		if s == "h" || s == "left" {
			d = -5
		}
		return m, m.act(func() error { return m.be.Step(id, d) })
	case "m":
		if mst == nil {
			break
		}
		id := mst.ID
		return m, m.act(func() error { return m.be.ToggleMute(id) })
	case "enter":
		if i < len(l) {
			id := l[i].ID
			return m, m.act(func() error { return m.be.SetDefault(id) })
		}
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

func (m *Model) tabs() string {
	var parts []string
	for i, n := range secNames {
		label := " " + string(rune('1'+i)) + " " + n + " "
		if i == m.sec {
			parts = append(parts, style.Text(label, style.Fg, style.Sel, true))
		} else {
			parts = append(parts, style.Text(label, style.Muted, nil, false))
		}
	}
	return strings.Join(parts, style.Text("│", style.Dim, nil, false))
}

func (m *Model) render(termW, termH int) string {
	if termH < 8 || termW < 30 {
		return "terminal too small"
	}
	iw := termW - 4
	bodyH := termH - 4 - 2 // box padding, status and help, title and blank

	// Two blocks (rule, volume row, devices each, one blank between) if they
	// fit, else the focused section alone under tabs.
	rows := func(sec int) int { return 2 + max(1, len(m.list(sec))) }
	both := rows(secOut)+rows(secIn)+1 <= bodyH

	title := style.Text("\U000F057E", style.Blue, nil, true) + "  " + style.Text("Audio", style.Fg, nil, true)
	var body []string
	if both {
		body = append(body, m.section(secOut, iw, rows(secOut), true)...)
		body = append(body, "")
		body = append(body, m.section(secIn, iw, rows(secIn), true)...)
	} else {
		title = style.Text("\U000F057E", style.Blue, nil, true) + "  " + m.tabs()
		body = m.section(m.sec, iw, bodyH, false)
	}

	lines := []string{title, ""}
	lines = append(lines, body...)
	for len(lines) < termH-4 {
		lines = append(lines, "")
	}
	lines = lines[:termH-4]
	help := style.Help("j/k", "move", "h/l", "volume", "m", "mute", "⏎", "default", "tab", "switch", "q", "quit")
	lines = append(lines, m.statusLine(), help)
	return lipgloss.Place(termW, termH, lipgloss.Center, lipgloss.Center, style.Box(lines, termW, termH))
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

func bar(pct, w int, c col) string {
	if w < 1 {
		return ""
	}
	n := max(0, min(w, (min(pct, 100)*w+50)/100))
	return style.Text(strings.Repeat("━", n), c, nil, false) +
		style.Text(strings.Repeat("━", w-n), style.Dim, nil, false)
}

// section draws one block: optional rule, the master volume row, the device
// list (scrolled to keep the cursor visible) in at most h lines.
func (m *Model) section(sec, w, h int, rule bool) []string {
	focus := sec == m.sec
	var out []string
	if rule {
		out = append(out, style.Rule(strings.ToLower(secNames[sec]), "", w))
	}
	out = append(out, m.volRow(sec, w, focus))
	l := m.list(sec)
	room := h - len(out)
	if !rule {
		out = append(out, "") // tabs mode: blank between volume and list
		room--
	}
	if len(l) == 0 {
		out = append(out, style.Text("  no devices", style.Dim, nil, false))
		return out
	}
	cur := m.idx(sec)
	start := 0
	if len(l) > room {
		start = max(0, min(cur-room/2, len(l)-room))
	}
	for i := start; i < len(l) && i < start+room; i++ {
		out = append(out, m.row(l[i], focus && i == cur, w))
	}
	return out
}

func (m *Model) volRow(sec, w int, focus bool) string {
	mark := " "
	if focus {
		mark = style.Text("▌", style.Blue, nil, false)
	}
	d := master(m.list(sec))
	if d == nil {
		what := "output"
		if sec == secIn {
			what = "input"
		}
		return mark + " " + style.Text("no default "+what, style.Dim, nil, false)
	}
	icon, c := "\U000F057E", style.Green
	if sec == secIn {
		icon = "\U000F036C"
	}
	tag := ""
	if d.Muted {
		icon, c = "\U000F075F", style.Muted
		if sec == secIn {
			icon = "\U000F036D"
		}
		tag = "  " + style.Text("muted", style.Red, nil, true)
	} else if d.Percent > 100 {
		c = style.Red
	}
	head := mark + " " + style.Text(icon, c, nil, false) + "  " +
		style.Text(fmt.Sprintf("%3d%%", d.Percent), style.Fg, nil, true) + "  "
	barW := max(0, min(w-lipgloss.Width(head)-lipgloss.Width(tag), 50))
	return head + bar(d.Percent, barW, c) + tag
}

func (m *Model) row(d Device, sel bool, w int) string {
	var bg col
	if sel {
		bg = style.Sel
	}
	t := func(s string, c col, bold bool) string { return style.Text(s, c, bg, bold) }
	mark := t(" ", style.Fg, false)
	if sel {
		mark = t("▌", style.Blue, false)
	}
	nameCol := style.Fg
	if d.Default {
		nameCol = style.Green
	}
	left := mark + t("  ", style.Fg, false) + t(d.Label, nameCol, d.Default || sel)
	right := ""
	if d.Default {
		right = t("● active", style.Green, false)
	}
	pad := max(1, w-lipgloss.Width(left)-lipgloss.Width(right))
	return style.Fit(left+t(strings.Repeat(" ", pad), style.Fg, false)+right, w)
}

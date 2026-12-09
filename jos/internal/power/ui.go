package power

import (
	"fmt"
	"slices"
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
	setMsg  struct {
		name string
		err  error
	}
	limitMsg struct {
		pct int
		err error
	}
)

// Model is the Bubble Tea model of the power screen.
type Model struct {
	be     Backend
	st     State
	cur    int
	w, h   int
	status string
	isErr  bool

	t0         time.Time
	FirstFrame time.Duration
}

// New builds the model from an already loaded snapshot so the first frame has data.
func New(be Backend, st State, t0 time.Time) *Model {
	m := &Model{be: be, t0: t0, w: 72, h: 22}
	m.setState(st)
	return m
}

// setState stores a snapshot and puts the cursor on the active profile
// the first time (and keeps it where it is afterwards).
func (m *Model) setState(st State) {
	first := m.st.Profiles == nil
	m.st = st
	if first {
		if i := slices.Index(st.Profiles, st.Active); i >= 0 {
			m.cur = i + m.lead()
		}
	}
	m.cur = max(0, min(m.cur, m.lead()+len(st.Profiles)-1))
}

// limitChoices are the charge limits the screen offers, with a hint each.
var limitChoices = []int{60, 80, 100}

var limitHint = map[int]string{60: "mostly plugged in", 80: "longer battery life", 100: "full"}

// lead is the number of selectable rows above the profiles: 1 when the
// charge limit can be set, else 0. The limit row is row 0.
func (m *Model) lead() int {
	if m.st.Bat.Present && m.st.Bat.Limit >= 0 {
		return 1
	}
	return 0
}

func (m *Model) onLimit() bool { return m.lead() == 1 && m.cur == 0 }

// stepLimit returns the choice after (dir 1) or before (dir -1) the current
// limit (h/l); dir 0 cycles up and wraps.
func stepLimit(cur, dir int) int {
	cs := limitChoices
	if dir == 0 {
		for _, c := range cs {
			if c > cur {
				return c
			}
		}
		return cs[0]
	}
	if dir > 0 {
		for _, c := range cs {
			if c > cur {
				return c
			}
		}
		return cs[len(cs)-1]
	}
	for i := len(cs) - 1; i >= 0; i-- {
		if cs[i] < cur {
			return cs[i]
		}
	}
	return cs[0]
}

func (m *Model) setLimitCmd(dir int) tea.Cmd {
	pct := stepLimit(m.st.Bat.Limit, dir)
	if pct == m.st.Bat.Limit {
		return nil
	}
	return func() tea.Msg { return limitMsg{pct, m.be.SetLimit(pct)} }
}

func (m *Model) Init() tea.Cmd { return m.tickCmd() }

func (m *Model) tickCmd() tea.Cmd {
	return tea.Tick(2*time.Second, func(t time.Time) tea.Msg { return tickMsg(t) })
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
	case setMsg:
		if msg.err != nil {
			m.status, m.isErr = msg.err.Error(), true
		} else {
			m.status, m.isErr = "Profile set to "+msg.name, false
		}
		return m, m.snapCmd()
	case limitMsg:
		if msg.err != nil {
			m.status, m.isErr = msg.err.Error(), true
		} else {
			m.status, m.isErr = fmt.Sprintf("Charge limit set to %d%%", msg.pct), false
			m.st.Bat.Limit = msg.pct // show it now; the next snapshot confirms
		}
		return m, m.snapCmd()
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
		if m.cur < m.lead()+len(m.st.Profiles)-1 {
			m.cur++
		}
	case "k", "up", "ctrl+p":
		if m.cur > 0 {
			m.cur--
		}
	case "h", "left":
		if m.onLimit() {
			return m, m.setLimitCmd(-1)
		}
	case "l", "right":
		if m.onLimit() {
			return m, m.setLimitCmd(1)
		}
	case "enter", " ", "space":
		if i := m.cur - m.lead(); i >= 0 && i < len(m.st.Profiles) {
			name := m.st.Profiles[i]
			return m, func() tea.Msg { return setMsg{name, m.be.SetProfile(name)} }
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

func batIcon(pct int, charging bool) string {
	if charging {
		return ""
	}
	switch {
	case pct >= 88:
		return ""
	case pct >= 63:
		return ""
	case pct >= 38:
		return ""
	case pct >= 13:
		return ""
	}
	return ""
}

func pctColor(pct int) (col interface{ RGBA() (r, g, b, a uint32) }) {
	switch {
	case pct <= 15:
		return style.Red
	case pct <= 30:
		return style.Yellow
	}
	return style.Green
}

func bar(pct, w int, col interface{ RGBA() (r, g, b, a uint32) }) string {
	if w < 1 {
		return ""
	}
	n := max(0, min(w, (pct*w+50)/100))
	return style.Text(strings.Repeat("━", n), col, nil, false) +
		style.Text(strings.Repeat("━", w-n), style.Dim, nil, false)
}

var profIcon = map[string]string{"power-saver": "", "balanced": "", "performance": ""}

func field(label, value string) string {
	return style.Text(fmt.Sprintf("%-14s", label), style.Muted, nil, false) + style.Text(value, style.Fg, nil, false)
}

func (m *Model) render(termW, termH int) string {
	bw, bh := termW, termH
	if bh < 6 || bw < 24 {
		return "terminal too small"
	}
	iw := bw - 4
	b := m.st.Bat
	var lines []string

	// title with mains state on the right
	title := style.Text("", style.Blue, nil, true) + "  " + style.Text("Power", style.Fg, nil, true)
	right := ""
	if b.ACKnown {
		if b.AC {
			right = style.Text(" plugged in", style.Green, nil, false)
		} else {
			right = style.Text("on battery", style.Muted, nil, false)
		}
	}
	gap := max(1, iw-lipgloss.Width(title)-lipgloss.Width(right))
	lines = append(lines, title+strings.Repeat(" ", gap)+right, "")

	if !b.Present {
		lines = append(lines, style.Text("No battery found.", style.Muted, nil, false))
	} else {
		charging := b.Status == "Charging"
		col := pctColor(b.Percent)
		if charging || b.Status == "Full" {
			col = style.Green
		}
		pct := max(b.Percent, 0)
		head := style.Text(batIcon(pct, charging), col, nil, false) + "  " +
			style.Text(fmt.Sprintf("%3d%%", pct), style.Fg, nil, true) + "  "
		barW := max(0, min(iw-lipgloss.Width(head), 60))
		lines = append(lines, head+bar(pct, barW, col), "")

		state := b.Status
		if state == "" {
			state = "Unknown"
		}
		switch {
		case b.Seconds >= 0 && state == "Discharging":
			state += "  " + style.Text(fmtDuration(b.Seconds)+" to empty", style.Muted, nil, false)
		case b.Seconds >= 0 && state == "Charging":
			state += "  " + style.Text(fmtDuration(b.Seconds)+" to full", style.Muted, nil, false)
		}
		stCol := style.Fg
		if charging {
			stCol = style.Green
		}
		lines = append(lines, style.Text(fmt.Sprintf("%-14s", "State"), style.Muted, nil, false)+
			style.Text(strings.SplitN(state, "  ", 2)[0], stCol, nil, false)+extra(state))
		if b.Watts >= 0 {
			label := "Power draw"
			if charging {
				label = "Charge rate"
			}
			lines = append(lines, field(label, fmt.Sprintf("%.1f W", b.Watts)))
		}
		if b.Health >= 0 {
			lines = append(lines, field("Health", fmt.Sprintf("%.0f%%", b.Health)))
		}
		if b.Cycles >= 0 {
			lines = append(lines, field("Cycles", fmt.Sprint(b.Cycles)))
		}
		lines = append(lines, m.limitRow(iw))
	}

	lines = append(lines, "", style.Rule("power profile", "", iw))
	if !m.st.Daemon || len(m.st.Profiles) == 0 {
		lines = append(lines, style.Text("power-profiles-daemon not running", style.Dim, nil, false))
	} else {
		for i, p := range m.st.Profiles {
			lines = append(lines, m.profileRow(i, i+m.lead() == m.cur, p, iw))
		}
	}

	for len(lines) < bh-2-2 {
		lines = append(lines, "")
	}
	lines = lines[:bh-2-2]
	help := style.Help("j/k", "move", "⏎", "set profile", "q", "quit")
	if m.onLimit() {
		help = style.Help("j/k", "move", "h/l", "change limit", "q", "quit")
	}
	lines = append(lines, m.statusLine(), help)
	box := style.Box(lines, bw, bh)
	return lipgloss.Place(termW, termH, lipgloss.Center, lipgloss.Center, box)
}

// extra returns the dim part after the state word, if any.
func extra(state string) string {
	if _, rest, ok := strings.Cut(state, "  "); ok {
		return "  " + rest
	}
	return ""
}

func (m *Model) profileRow(i int, sel bool, name string, w int) string {
	var bg interface{ RGBA() (r, g, b, a uint32) }
	if sel {
		bg = style.Sel
	}
	t := func(s string, c interface{ RGBA() (r, g, b, a uint32) }, bold bool) string {
		return style.Text(s, c, bg, bold)
	}
	mark := t(" ", style.Fg, false)
	if sel {
		mark = t("▌", style.Blue, false)
	}
	active := name == m.st.Active
	nameCol := style.Fg
	if active {
		nameCol = style.Green
	}
	left := mark + t(" ", style.Fg, false) + t(profIcon[name], nameCol, false) + t("  ", style.Fg, false) +
		t(name, nameCol, active || sel)
	right := ""
	if active {
		right = t("● active", style.Green, false)
	}
	pad := max(1, w-lipgloss.Width(left)-lipgloss.Width(right))
	return style.Fit(left+t(strings.Repeat(" ", pad), style.Fg, false)+right, w)
}

// limitRow is the "Charge limit" line: the choices, the current one lit.
func (m *Model) limitRow(w int) string {
	lim := m.st.Bat.Limit
	if lim < 0 {
		return field("Charge limit", "") + style.Text("not supported", style.Dim, nil, false)
	}
	sel := m.onLimit()
	var bg interface{ RGBA() (r, g, b, a uint32) }
	if sel {
		bg = style.Sel
	}
	t := func(s string, c interface{ RGBA() (r, g, b, a uint32) }, bold bool) string {
		return style.Text(s, c, bg, bold)
	}
	// same label column as the other fields; the selected row has a background
	row := t(fmt.Sprintf("%-14s", "Charge limit"), style.Muted, sel)
	choices := limitChoices
	if !slices.Contains(choices, lim) {
		choices = slices.Sorted(slices.Values(append([]int{lim}, choices...)))
	}
	for _, c := range choices {
		if c == lim {
			row += t(fmt.Sprintf("%d%%", c), style.Green, true)
		} else {
			row += t(fmt.Sprintf("%d%%", c), style.Dim, false)
		}
		row += t("  ", style.Fg, false)
	}
	if h := limitHint[lim]; h != "" {
		row += t(h, style.Muted, false)
	}
	pad := max(0, w-lipgloss.Width(row))
	return style.Fit(row+t(strings.Repeat(" ", pad), style.Fg, false), w)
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

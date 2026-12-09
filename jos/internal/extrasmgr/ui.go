package extrasmgr

import (
	"image/color"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/just-os/jos/internal/style"
)

type opMsg struct {
	text string
	err  error
}

type listMsg struct {
	ex  []Extra
	err error
}

// Model is the Bubble Tea model of the extras screen.
type Model struct {
	be      Backend
	ex      []Extra
	cur     int
	marks   map[string]bool // names marked for a change
	plans   []Plan          // set while the confirm screen shows
	confirm bool
	query   string // search text: only extras whose name or description contain it
	search  bool   // typing into the search line
	w, h    int
	status  string
	isErr   bool
	t0      time.Time
}

// New builds the model from an already loaded list so the first frame has data.
func New(be Backend, ex []Extra, t0 time.Time) *Model {
	return &Model{be: be, ex: ex, marks: map[string]bool{}, t0: t0, w: 72, h: 22}
}

func (m *Model) Init() tea.Cmd { return nil }

func (m *Model) loadCmd() tea.Cmd {
	return func() tea.Msg {
		ex, err := m.be.Extras()
		return listMsg{ex, err}
	}
}

// vis returns the indexes into m.ex of the extras that match the search.
func (m *Model) vis() []int {
	q := strings.ToLower(m.query)
	var out []int
	for i, e := range m.ex {
		if q == "" || strings.Contains(strings.ToLower(e.Name+" "+e.Desc), q) {
			out = append(out, i)
		}
	}
	return out
}

// mark flips the mark of the named extra (when it can change).
func (m *Model) mark(name string) {
	for _, e := range m.ex {
		if e.Name != name {
			continue
		}
		if e.Status == Layer {
			m.status, m.isErr = name+" comes from the layer "+e.Layer+"; change it there", true
			return
		}
		m.marks[name] = !m.marks[name]
		m.status = ""
	}
}

// changes splits the marked extras into those to switch on and those to uninstall.
func (m *Model) changes() (add, remove []string) {
	for _, e := range m.ex {
		switch {
		case !m.marks[e.Name]:
		case e.Status == Off:
			add = append(add, e.Name)
		default:
			remove = append(remove, e.Name)
		}
	}
	return
}

// askConfirm builds the plan for the marked uninstalls and shows it.
func (m *Model) askConfirm() {
	_, remove := m.changes()
	if len(remove) == 0 {
		return
	}
	plans, err := m.be.PlanRemove(remove)
	if err != nil {
		m.status, m.isErr = err.Error(), true
		return
	}
	m.plans, m.confirm = plans, true
}

func (m *Model) apply() (tea.Model, tea.Cmd) {
	add, remove := m.changes()
	m.confirm = false
	return m, m.be.ApplyCmd(add, remove)
}

func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
	case listMsg:
		if msg.err != nil {
			m.status, m.isErr = msg.err.Error(), true
		} else {
			m.ex = msg.ex
			m.cur = max(0, min(m.cur, len(m.vis())-1))
		}
	case opMsg:
		m.marks = map[string]bool{}
		if msg.err != nil {
			m.status, m.isErr = msg.err.Error(), true
		} else {
			m.status, m.isErr = msg.text, false
		}
		return m, m.loadCmd()
	case tea.KeyPressMsg:
		return m.key(msg.String())
	}
	return m, nil
}

func (m *Model) key(s string) (tea.Model, tea.Cmd) {
	if m.confirm {
		switch s {
		case "y":
			return m.apply()
		case "n", "esc", "q", "ctrl+c":
			m.confirm = false
		}
		return m, nil
	}
	if m.search {
		switch s {
		case "esc":
			m.search, m.query, m.cur = false, "", 0
		case "enter", "down", "up":
			m.search = false
		case "backspace":
			if r := []rune(m.query); len(r) > 0 {
				m.query, m.cur = string(r[:len(r)-1]), 0
			}
		case "space":
			m.query, m.cur = m.query+" ", 0
		case "ctrl+c":
			return m, tea.Quit
		default:
			if len([]rune(s)) == 1 {
				m.query, m.cur = m.query+s, 0
			}
		}
		return m, nil
	}
	vis := m.vis()
	switch s {
	case "/":
		m.search = true
	case "esc":
		if m.query != "" {
			m.query, m.cur = "", 0
			return m, nil
		}
		return m, tea.Quit
	case "q", "ctrl+c":
		return m, tea.Quit
	case "j", "down", "ctrl+n":
		if m.cur < len(vis)-1 {
			m.cur++
		}
	case "k", "up", "ctrl+p":
		if m.cur > 0 {
			m.cur--
		}
	case "space", " ":
		if m.cur < len(vis) {
			m.mark(m.ex[vis[m.cur]].Name)
		}
	case "r":
		m.status = ""
		return m, m.loadCmd()
	case "enter":
		add, remove := m.changes()
		switch {
		case len(add)+len(remove) == 0:
			m.status, m.isErr = "Nothing marked: press space on an extra first", false
		case len(remove) > 0:
			m.askConfirm()
		default:
			return m.apply()
		}
	}
	return m, nil
}

// ---- view ----

func (m *Model) View() tea.View {
	v := tea.NewView(m.render(m.w, m.h))
	v.AltScreen = true
	return v
}

// Render draws the screen into a w x h string (used by View and --once).
func (m *Model) Render(w, h int) string { return m.render(w, h) }

func (m *Model) render(termW, termH int) string {
	if termH < 8 || termW < 30 {
		return "terminal too small"
	}
	iw := termW - 4
	title := style.Text("󰐱", style.Blue, nil, true) + "  " + style.Text("Extras", style.Fg, nil, true)
	body := termH - 2 - 2
	var lines []string
	var help string
	if m.confirm {
		lines, help = m.confirmLines(iw), style.Help("y", "yes, do it", "n", "no, go back")
	} else {
		room := body - 2
		if m.search || m.query != "" {
			q := style.Text("/ ", style.Blue, nil, true) + style.Text(m.query, style.Fg, nil, false)
			if m.search {
				q += style.Text("▏", style.Blue, nil, false)
			}
			lines = []string{q, ""}
			room -= 2
		}
		lines = append(lines, m.listLines(iw, room)...)
		switch {
		case m.search:
			help = style.Help("type", "search", "⏎", "done", "esc", "clear")
		case m.query != "":
			help = style.Help("j/k", "move", "space", "mark", "⏎", "apply", "/", "search", "esc", "clear")
		default:
			help = style.Help("j/k", "move", "space", "mark", "⏎", "apply", "/", "search", "r", "refresh", "q", "quit")
		}
	}
	all := append([]string{title, ""}, lines...)
	if len(all) > body {
		all = all[:body]
	}
	for len(all) < body {
		all = append(all, "")
	}
	all = append(all, m.statusLine(), help)
	box := style.Box(all, termW, termH)
	return lipgloss.Place(termW, termH, lipgloss.Center, lipgloss.Center, box)
}

// listLines draws two lines per extra (name and status, then the description),
// scrolled so that the selected extra is visible.
func (m *Model) listLines(w, room int) []string {
	vis := m.vis()
	if len(vis) == 0 {
		return []string{style.Text("No extras found", style.Muted, nil, false)}
	}
	var blocks [][]string
	for i, x := range vis {
		blocks = append(blocks, m.block(i, m.ex[x], w))
	}
	per := len(blocks[0]) + 1
	first := 0
	if fit := max(1, (room+1)/per); m.cur >= fit {
		first = m.cur - fit + 1
	}
	var out []string
	for i := first; i < len(blocks); i++ {
		out = append(out, blocks[i]...)
		out = append(out, "")
	}
	return out
}

func (m *Model) block(i int, e Extra, w int) []string {
	sel := i == m.cur
	var bg color.Color
	if sel {
		bg = style.Sel
	}
	t := func(s string, c color.Color, bold bool) string { return style.Text(s, c, bg, bold) }
	bar := t(" ", style.Fg, false)
	if sel {
		bar = t("▌", style.Blue, false)
	}

	box, col := t("[ ]", style.Muted, false), style.Muted
	switch {
	case e.Status == Layer:
		box = t("   ", style.Muted, false)
	case m.marks[e.Name] && e.Status == Off:
		box, col = t("[+]", style.Green, false), style.Green
	case m.marks[e.Name]:
		box, col = t("[-]", style.Red, false), style.Red
	case e.Status != Off:
		col = style.Fg
	}
	state := map[Status]string{Off: "off", On: "on", Pending: "on, run jos sync", Layer: "on, from layer " + e.Layer}[e.Status]
	stateCol := style.Muted
	if e.Status != Off {
		stateCol = style.Green
	}
	right := t(state, stateCol, false)
	switch {
	case m.marks[e.Name] && e.Status == Off:
		right = t("will switch on", style.Green, true)
	case m.marks[e.Name]:
		right = t("will uninstall", style.Red, true)
	}
	left := bar + t(" ", style.Fg, false) + box + t("  ", style.Fg, false) + t(e.Name, col, true)
	pad := max(1, w-lipgloss.Width(left)-lipgloss.Width(right))
	head := style.Fit(left+t(strings.Repeat(" ", pad), style.Fg, false)+right, w)

	desc := ansi.Wordwrap(e.Desc, w-7, "")
	dl := strings.Split(desc, "\n")
	if len(dl) > 2 {
		dl = []string{dl[0], ansi.Truncate(dl[1]+" "+dl[2], w-7, "…")}
	}
	out := []string{head}
	for _, l := range dl {
		out = append(out, style.Text("      "+l, style.Muted, nil, false))
	}
	for len(out) < 3 {
		out = append(out, "")
	}
	return out
}

func (m *Model) confirmLines(w int) []string {
	add, _ := m.changes()
	var out []string
	if len(add) > 0 {
		out = append(out, style.Text("Switch on: "+strings.Join(add, ", "), style.Green, nil, false), "")
	}
	for _, p := range m.plans {
		out = append(out, style.Text("Uninstall "+p.Name, style.Red, nil, true))
		line := func(label, text string, c color.Color) {
			out = append(out, style.Text(label, style.Muted, nil, false)+style.Text(text, c, nil, false))
		}
		for _, s := range p.Scripts {
			line("  runs      ", s, style.Fg)
		}
		if len(p.Remove) == 0 {
			line("  removes   ", "no packages", style.Fg)
		} else {
			line("  removes   ", strings.Join(p.Remove, " "), style.Fg)
		}
		if len(p.Also) > 0 {
			line("  and       ", strings.Join(p.Also, " ")+" (no longer needed)", style.Fg)
		}
		for _, k := range p.Keep {
			line("  keeps     ", k.Pkg+" ("+k.Why+")", style.Fg)
		}
		if p.Fallback {
			line("  note      ", "no install record, using its package list", style.Yellow)
		}
		if p.Err != "" {
			line("  problem   ", p.Err, style.Red)
		}
		out = append(out, "")
	}
	out = append(out, "It is also taken out of the extras file in your personal repo.")
	for i, l := range out {
		if !strings.Contains(l, "\x1b") {
			out[i] = style.Text(l, style.Fg, nil, false)
		}
	}
	return out
}

func (m *Model) statusLine() string {
	switch {
	case m.status == "":
		return ""
	case m.isErr:
		return style.Text(m.status, style.Red, nil, false)
	}
	return style.Text(m.status, style.Green, nil, false)
}

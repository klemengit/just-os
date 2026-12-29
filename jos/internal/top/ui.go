package top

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
	refreshEvery = 2 * time.Second
	firstAgain   = 500 * time.Millisecond // CPU numbers need two samples
	rowsMax      = 8
)

type (
	snapMsg struct {
		st  State
		err error
	}
	tickMsg time.Time
	spinMsg time.Time
	doneMsg struct {
		text string
		err  error
	}
)

// Model is the Bubble Tea model of the monitor.
type Model struct {
	be      Backend
	st      State
	err     error
	loaded  bool
	loading bool
	busy    string // what is running: "closing brave"
	cur     int
	curKey  string // the selected program, followed across refreshes
	off     int    // first visible program row
	confirm *Program
	spin    int
	w, h    int
	status  string
	isErr   bool

	t0         time.Time
	FirstFrame time.Duration
}

// New builds the model in the loading state; Init starts the first load.
func New(be Backend, t0 time.Time) *Model {
	return &Model{be: be, t0: t0, w: 85, h: 30, loading: true}
}

func (m *Model) Init() tea.Cmd {
	return tea.Batch(m.snapCmd(), m.tickCmd(firstAgain), m.spinCmd())
}

func (m *Model) tickCmd(d time.Duration) tea.Cmd {
	return tea.Tick(d, func(t time.Time) tea.Msg { return tickMsg(t) })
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

// setLoaded stores a snapshot and keeps the cursor on the same program.
func (m *Model) setLoaded(st State, err error) {
	m.loading = false
	m.err = err
	if err != nil {
		return
	}
	m.st, m.loaded = st, true
	rows := m.rows()
	for i, p := range rows {
		if p.Key() == m.curKey {
			m.cur = i
		}
	}
	m.move(0)
}

func (m *Model) rows() []Program {
	return m.st.Programs[:min(len(m.st.Programs), rowsMax)]
}

func (m *Model) move(d int) {
	rows := m.rows()
	m.cur = max(0, min(m.cur+d, len(rows)-1))
	// Follow a program only once the user picked one; else stay on the biggest.
	if d != 0 && m.cur < len(rows) {
		m.curKey = rows[m.cur].Key()
	}
}

func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
	case tickMsg:
		if m.loading {
			return m, m.tickCmd(firstAgain)
		}
		return m, tea.Batch(m.snapCmd(), m.tickCmd(refreshEvery))
	case spinMsg:
		if !m.loaded && m.err == nil || m.busy != "" {
			m.spin++
			return m, m.spinCmd()
		}
	case snapMsg:
		m.setLoaded(msg.st, msg.err)
	case doneMsg:
		m.busy = ""
		if msg.err != nil {
			m.status, m.isErr = msg.err.Error(), true
		} else {
			m.status, m.isErr = msg.text, false
		}
	case tea.KeyPressMsg:
		return m.key(msg.String())
	}
	return m, nil
}

// run does f in the background; its result shows in the status line.
func (m *Model) run(busy string, f func() (string, error)) tea.Cmd {
	m.busy = busy
	return tea.Batch(m.spinCmd(), func() tea.Msg {
		t, err := f()
		return doneMsg{t, err}
	})
}

func (m *Model) key(s string) (tea.Model, tea.Cmd) {
	switch s {
	case "q", "esc", "ctrl+c":
		return m, tea.Quit
	}
	if p := m.confirm; p != nil {
		m.confirm = nil
		if s != "y" {
			return m, nil
		}
		be, prog := m.be, *p
		return m, m.run("closing "+prog.Name, func() (string, error) {
			if err := be.Close(prog); err != nil {
				return "", fmt.Errorf("%s did not close: %v", prog.Name, err)
			}
			return "Closed " + prog.Name, nil
		})
	}
	switch s {
	case "j", "down", "ctrl+n":
		m.move(1)
	case "k", "up", "ctrl+p":
		m.move(-1)
	case "c":
		if rows := m.rows(); m.busy == "" && m.cur < len(rows) {
			p := rows[m.cur]
			m.confirm, m.curKey, m.status = &p, p.Key(), ""
		}
	case "a":
		if m.busy == "" && m.loaded {
			m.status = ""
			be, task := m.be, prompt(m.st)
			return m, m.run("starting an agent", func() (string, error) {
				addr, err := be.Ask(task)
				if err != nil {
					return "", err
				}
				return "Agent started in hc terminal " + addr, nil
			})
		}
	}
	return m, nil
}

// ---- view ----

func (m *Model) View() tea.View {
	if m.FirstFrame == 0 {
		m.FirstFrame = time.Since(m.t0)
	}
	v := tea.NewView(m.Render(m.w, m.h))
	v.AltScreen = true
	return v
}

type col = color.Color

func text(s string, c col) string { return style.Text(s, c, nil, false) }

// size is a byte count in the units used everywhere on the screen.
func size(b uint64) string {
	if b < 1000<<20 {
		return fmt.Sprintf("%d MB", b>>20)
	}
	return fmt.Sprintf("%.1f GB", float64(b)/(1<<30))
}

// ramText is the used and total RAM of the memory heading; only the total if
// the used value is unknown.
func ramText(m Mem) string {
	if m.Used == 0 {
		return size(m.Total)
	}
	// "7.1/30.7 GB", but "900 MB/30.7 GB"
	used := size(m.Used)
	if strings.HasSuffix(size(m.Total), " GB") {
		used = strings.TrimSuffix(used, " GB")
	}
	return used + "/" + size(m.Total)
}

type memRow struct {
	label string
	bytes uint64
	c     col
	note  string
}

// memRows are the parts of the RAM, in the order of the bar.
func memRows(m Mem) []memRow {
	tmp := ""
	if m.Tmp > 0 {
		tmp = "/tmp holds " + size(m.Tmp)
		if m.Tmp > m.RAMFiles {
			tmp += ", partly in swap"
		}
	}
	return []memRow{
		{"programs", m.Programs, style.Blue, ""},
		{"files in RAM folders", m.RAMFiles, style.Magenta, tmp},
		{"compressed swap", m.Zswap, style.Yellow, "swapped data, kept in RAM"},
		{"kernel", m.Kernel, style.Cyan, "the system itself"},
		{"drivers and other", m.Other, style.Muted, ""},
		{"disk cache", m.Cache, style.Dim, "given back when needed"},
		{"free", m.Free, style.Dim, ""},
	}
}

func nvidiaText(n Nvidia) string {
	switch {
	case n.Asleep:
		return "asleep"
	case !n.Known:
		return "awake, no reading"
	}
	s := fmt.Sprintf("%d%% busy, memory %d of %d MiB", n.Util, n.MemUsed, n.MemTotal)
	if n.Temp > 0 { // 0 while the card wakes up
		s += fmt.Sprintf(", %d°C", n.Temp)
	}
	return s
}

func usageColor(pct float64) col {
	switch {
	case pct < 70:
		return style.Green
	case pct < 90:
		return style.Yellow
	}
	return style.Red
}

func bar(pct float64, w int, c col) string {
	n := max(0, min(w, int(pct*float64(w)/100+0.5)))
	return text(strings.Repeat("━", n), c) + text(strings.Repeat("━", w-n), style.Dim)
}

// stack draws the RAM rows as one bar; free is the unfilled end.
func stack(m Mem, w int) string {
	if m.Total == 0 {
		return ""
	}
	var b strings.Builder
	var sum uint64
	used := 0
	rows := memRows(m)
	for _, r := range rows[:len(rows)-1] {
		sum += r.bytes
		to := min(w, int(float64(sum)/float64(m.Total)*float64(w)+0.5))
		b.WriteString(text(strings.Repeat("━", max(0, to-used)), r.c))
		used = max(used, to)
	}
	return b.String() + text(strings.Repeat("·", w-used), style.Dim)
}

func (r memRow) legend(labelW int) string {
	mark, lc := "■ ", style.Fg
	if r.label == "disk cache" {
		lc = style.Muted
	}
	mc := r.c
	if r.label == "free" {
		mark, mc = "· ", style.Muted
	}
	return text(mark, mc) + text(fmt.Sprintf("%-*s", labelW, r.label), lc) + text(fmt.Sprintf("%8s", size(r.bytes)), lc)
}

// memLines is the legend: one row per part with its note, or two columns when
// the window is short.
func memLines(m Mem, iw int, compact bool) []string {
	rows := memRows(m)
	var out []string
	if !compact {
		for _, r := range rows {
			l := r.legend(21)
			if r.note != "" {
				l += text("   "+r.note, style.Muted)
			}
			out = append(out, l)
		}
		return out
	}
	half := (len(rows) + 1) / 2
	for i := range half {
		l := rows[i].legend(21)
		if j := i + half; j < len(rows) {
			l += "    " + rows[j].legend(19)
			if rows[j].label == "disk cache" && lipgloss.Width(l)+3+lipgloss.Width(rows[j].note) <= iw {
				l += text("   "+rows[j].note, style.Muted)
			}
		}
		out = append(out, l)
	}
	return out
}

func (m *Model) cpuLines(iw int) []string {
	c := m.st.CPU
	bw := max(10, min(iw-50, 40))
	pct, frac := "  –", 0.0
	if c.Pct >= 0 {
		pct, frac = fmt.Sprintf("%3.0f%%", c.Pct), c.Pct
	}
	l := text("CPU  ", style.Fg) + bar(frac, bw, usageColor(frac)) + text(" "+pct, style.Fg)
	l += text("   load ", style.Muted) + text(fmt.Sprintf("%.1f %.1f %.1f", c.Load1, c.Load5, c.Load15), style.Fg)
	out := []string{l}
	label := "GPU  "
	if g := m.st.Intel; g != nil {
		p := 100 * float64(g.Act) / float64(g.Max)
		out = append(out, text(label, style.Fg)+bar(p, bw, style.Blue)+
			text(fmt.Sprintf(" Intel %d of %d MHz", g.Act, g.Max), style.Muted))
		label = "     "
	}
	if g := m.st.Nvidia; g != nil {
		c := style.Fg
		if g.Asleep {
			c = style.Muted
		}
		out = append(out, text(label, style.Fg)+text("NVIDIA ", style.Muted)+text(nvidiaText(*g), c))
	}
	if l := tempLine(m.st.Temps); l != "" {
		out = append(out, l)
	}
	return out
}

// tempColor warns from 80/90 °C; an SSD already from 65/75.
func tempColor(t Temp) col {
	warn, hot := 80.0, 90.0
	if t.Name == "SSD" {
		warn, hot = 65, 75
	}
	switch {
	case t.C >= hot:
		return style.Red
	case t.C >= warn:
		return style.Yellow
	}
	return style.Fg
}

func tempLine(temps []Temp) string {
	if len(temps) == 0 {
		return ""
	}
	l := text("Temps", style.Fg)
	for _, t := range temps {
		l += text("  "+t.Name+" ", style.Muted) + text(fmt.Sprintf("%.0f°C", t.C), tempColor(t))
	}
	return l
}

// programLines draws the header and n program rows around the selected one.
func (m *Model) programLines(iw, n int) []string {
	rows := m.rows()
	nameW := max(10, iw-2-8-6-4)
	out := []string{text("  "+fmt.Sprintf("%-*s  %8s  %6s", nameW, "program", "memory", "CPU"), style.Muted)}
	if len(rows) == 0 {
		return append(out, text("  nothing over 100 MB", style.Dim))
	}
	m.off = max(0, min(m.off, len(rows)-n))
	m.off = max(min(m.off, m.cur), m.cur-n+1)
	for i := m.off; i < min(len(rows), m.off+n); i++ {
		p := rows[i]
		var bg col
		mark := " "
		if i == m.cur {
			bg, mark = style.Sel, style.Text("▌", style.Blue, nil, false)
		}
		t := func(s string, c col) string { return style.Text(s, c, bg, false) }
		extra := ""
		switch {
		case p.Windows == 1:
			extra = ": " + p.Title
		case p.Windows > 1:
			extra = fmt.Sprintf(", %d windows", p.Windows)
		case p.Kind == "service":
			extra = ", background"
		case p.Kind == "app":
			extra = ", no window"
		}
		name := style.Fit(p.Name, min(nameW, lipgloss.Width(p.Name)))
		rest := style.Fit(extra, nameW-lipgloss.Width(name))
		cpu := "–"
		if m.st.CPU.Pct >= 0 {
			cpu = fmt.Sprintf("%.0f%%", p.CPU)
		}
		out = append(out, mark+t(" ", style.Fg)+t(name, style.Fg)+t(rest, style.Muted)+
			t(fmt.Sprintf("  %8s  %6s", size(p.Bytes), cpu), style.Fg))
	}
	return out
}

// Render draws the screen into a w x h string (used by View and --once).
func (m *Model) Render(w, h int) string {
	if h < 16 || w < 60 {
		return "terminal too small"
	}
	iw := w - 4
	title := style.Text("󰍛", style.Blue, nil, true) + "  " + style.Text("System", style.Fg, nil, true)
	right := ""
	if m.busy != "" {
		right = text(style.Spinner(m.spin)+" "+m.busy, style.Muted)
	}
	lines := []string{title + strings.Repeat(" ", max(1, iw-lipgloss.Width(title)-lipgloss.Width(right))) + right, ""}

	switch {
	case !m.loaded && m.err != nil:
		lines = append(lines, text(m.err.Error(), style.Red))
	case !m.loaded:
		lines = append(lines, text(style.Spinner(m.spin)+" reading...", style.Muted))
	default:
		me := m.st.Mem
		compact := h < 32
		lines = append(lines, m.cpuLines(iw)...)
		lines = append(lines, "", style.Rule("memory", ramText(me), iw), stack(me, iw))
		lines = append(lines, memLines(me, iw, compact)...)
		swap := text("swap used ", style.Muted) + text(size(me.SwapUsed), style.Fg) +
			text(" of "+size(me.SwapTotal), style.Muted)
		if tmp := memRows(me)[1].note; compact && tmp != "" {
			swap += text("    "+tmp, style.Muted)
		}
		lines = append(lines, swap)
		if !compact {
			lines = append(lines, "")
		}
		lines = append(lines, style.Rule("programs", "", iw))
		// box padding 2, status and help 2, table header 1
		lines = append(lines, m.programLines(iw, max(1, h-2-2-1-len(lines)))...)
	}
	for len(lines) < h-2-2 {
		lines = append(lines, "")
	}
	lines = lines[:h-2-2]
	status := ""
	switch {
	case m.confirm != nil:
		status = text("close "+m.confirm.Name+"? y/n", style.Yellow)
	case m.status != "" && m.isErr:
		status = text(m.status, style.Red)
	case m.status != "":
		status = text(m.status, style.Green)
	}
	help := style.Help("j/k", "move", "c", "close", "a", "ask agent", "q", "quit")
	return style.Box(append(lines, status, help), w, h)
}

package display

import (
	"fmt"
	"image/color"
	"math"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/just-os/jos/internal/style"
)

func (m *Model) View() tea.View {
	if m.FirstFrame == 0 {
		m.FirstFrame = time.Since(m.t0)
	}
	// Before the terminal has told its size, draw nothing: a frame laid out
	// for the default size would jump when the real one arrives.
	out := ""
	if m.sized {
		out = m.render(m.w, m.h)
	}
	v := tea.NewView(out)
	v.AltScreen = true
	v.MouseMode = tea.MouseModeCellMotion // click, drag, wheel
	return v
}

// Render draws the screen into a w x h string (used by View and --once).
func (m *Model) Render(w, h int) string { return m.render(w, h) }

func txt(s string, c color.Color, bold bool) string { return style.Text(s, c, nil, bold) }

// labels gives each monitor its short name, with the connector added when two
// would read the same.
func (m *Model) labels() []string {
	out := make([]string, len(m.draft))
	n := map[string]int{}
	for _, x := range m.draft {
		n[x.Label()]++
	}
	for i, x := range m.draft {
		out[i] = x.Label()
		if n[out[i]] > 1 {
			out[i] += " " + x.Name
		}
	}
	return out
}

func (m *Model) render(termW, termH int) string {
	if termW < 50 || termH < 16 {
		return "terminal too small"
	}
	iw := termW - 4
	ih := termH - 2
	labels := m.labels()

	// Header
	title := txt("󰍹", style.Blue, true) + "  " + txt("Displays", style.Fg, true)
	right := m.saveState()
	gap := max(1, iw-lipgloss.Width(title)-lipgloss.Width(right))
	top := []string{title + strings.Repeat(" ", gap) + right}
	if termH >= 26 { // short windows give the row to the drawing
		top = append(top, "")
	}

	// Every row has its place for a given terminal size, whatever the state:
	// header, canvas, one row for the monitors without a place on it, a blank
	// row, the settings (bodyRows), status, help. The keys overlay takes the
	// rows below the canvas and leaves the canvas as it is.
	bottom := []string{m.statusLine(iw), m.helpLine()}
	ch := min(max(0, ih-len(top)-1-1-bodyRows-len(bottom)), 16)
	lines := append([]string{}, top...)
	m.hits = hits{rowTop: -1, btnY: -1}
	if ch >= 3 {
		m.hits.canvasY = 1 + len(lines) // screen row: the box adds one blank row and two blank columns
		lines = append(lines, m.canvas(labels, iw, ch)...)
	} else {
		lines = append(lines, make([]string, ch)...)
	}
	if m.keys {
		lines = append(lines, m.keyLines()...)
		return lipgloss.Place(termW, termH, lipgloss.Center, lipgloss.Center, style.Box(lines, termW, termH))
	}
	lines = append(lines, m.offScreenLine(labels, iw), "")
	m.hits.rowTop = 1 + len(lines) + 1 // after the monitor's name
	if !m.adv && m.buttons() != "" {
		m.hits.btnY = m.hits.rowTop + basicRows + 1
	}
	lines = append(lines, m.settingLines(labels, iw)...)
	for len(lines) < ih-len(bottom) {
		lines = append(lines, "")
	}
	lines = append(lines[:ih-len(bottom)], bottom...)
	return lipgloss.Place(termW, termH, lipgloss.Center, lipgloss.Center, style.Box(lines, termW, termH))
}

func (m *Model) saveState() string {
	switch {
	case m.confirm != nil:
		return txt("Waiting for you to keep it", style.Yellow, false)
	case m.dirty():
		return txt("Changed · Enter applies", style.Yellow, false)
	}
	s := m.store.Find(deskKey(m.live))
	switch {
	case s != nil && s.matches(m.live):
		return txt("Saved for this desk ✓", style.Green, false)
	case s != nil:
		return txt("Differs from what is saved", style.Muted, false)
	}
	return txt("Not saved for this desk yet", style.Muted, false)
}

// ---- canvas ----

type cell struct {
	r    rune
	c    color.Color
	bold bool
}

type grid [][]cell

func newGrid(w, h int) grid {
	g := make(grid, h)
	for i := range g {
		g[i] = make([]cell, w)
		for j := range g[i] {
			g[i][j] = cell{r: ' '}
		}
	}
	return g
}

func (g grid) set(x, y int, r rune, c color.Color, bold bool) {
	if y >= 0 && y < len(g) && x >= 0 && x < len(g[y]) {
		g[y][x] = cell{r, c, bold}
	}
}

// borders collects box edges as line segments per cell, so where boxes meet
// the right junction (┬ ┤ ┼ …) is drawn.
type borders struct {
	dirs [][]uint8
	col  [][]color.Color
	bold [][]bool
}

const (
	up = 1 << iota
	down
	left
	right
)

func newBorders(w, h int) borders {
	b := borders{make([][]uint8, h), make([][]color.Color, h), make([][]bool, h)}
	for i := range b.dirs {
		b.dirs[i], b.col[i], b.bold[i] = make([]uint8, w), make([]color.Color, w), make([]bool, w)
	}
	return b
}

func (b borders) mark(x, y int, d uint8, c color.Color, bold bool) {
	if y >= 0 && y < len(b.dirs) && x >= 0 && x < len(b.dirs[y]) {
		b.dirs[y][x] |= d
		b.col[y][x], b.bold[y][x] = c, bold
	}
}

// join draws a line between two neighbouring cells.
func (b borders) join(x0, y0, x1, y1 int, c color.Color, bold bool) {
	if x1 > x0 {
		b.mark(x0, y0, right, c, bold)
		b.mark(x1, y1, left, c, bold)
	} else {
		b.mark(x0, y0, down, c, bold)
		b.mark(x1, y1, up, c, bold)
	}
}

var junctions = map[uint8]rune{
	down | right: '╭', down | left: '╮', up | right: '╰', up | left: '╯',
	left | right: '─', up | down: '│', left: '─', right: '─', up: '│', down: '│',
	up | down | right: '├', up | down | left: '┤', left | right | down: '┬', left | right | up: '┴',
	up | down | left | right: '┼',
}

func (b borders) draw(g grid) {
	for y, row := range b.dirs {
		for x, d := range row {
			if d != 0 {
				g.set(x, y, junctions[d], b.col[y][x], b.bold[y][x])
			}
		}
	}
}

func (g grid) text(x, y, w int, s string, c color.Color, bold bool) {
	rs := []rune(s)
	if len(rs) > w {
		if w <= 1 {
			rs = rs[:max(0, w)]
		} else {
			rs = append(rs[:w-1], '…')
		}
	}
	x += (w - len(rs)) / 2
	for i, r := range rs {
		g.set(x+i, y, r, c, bold)
	}
}

func (g grid) lines() []string {
	out := make([]string, len(g))
	for i, row := range g {
		var b strings.Builder
		for j := 0; j < len(row); {
			k := j
			for k < len(row) && row[k].c == row[j].c && row[k].bold == row[j].bold {
				k++
			}
			var rs []rune
			for _, c := range row[j:k] {
				rs = append(rs, c.r)
			}
			if row[j].c == nil {
				b.WriteString(string(rs))
			} else {
				b.WriteString(txt(string(rs), row[j].c, row[j].bold))
			}
			j = k
		}
		out[i] = b.String()
	}
	return out
}

// canvas draws the positioned monitors to scale, w x h cells. A cell is about
// m.aspect() times as tall as wide.
func (m *Model) canvas(labels []string, w, h int) []string {
	g := newGrid(w, h)
	idx := positioned(m.draft)
	if len(idx) == 0 {
		g.text(0, h/2, w, "no screen shows the desktop", style.Muted, false)
		return g.lines()
	}
	var rs []rect
	for _, i := range idx {
		rs = append(rs, m.draft[i].rect())
	}
	cm := m.stableMap(idx, rs, w, h)
	m.hits.cm, m.hits.boxes = cm, map[int][4]int{}
	col, row := cm.col, cm.row
	bad := map[int]bool{}
	for a := range idx {
		for b := a + 1; b < len(idx); b++ {
			if m.draft[idx[a]].rect().overlaps(m.draft[idx[b]].rect()) {
				bad[idx[a]], bad[idx[b]] = true, true
			}
		}
	}
	lines := newBorders(w, h)
	// Selected last, so its border colour wins where boxes meet.
	order := []int{}
	for _, i := range idx {
		if i != m.cur {
			order = append(order, i)
		}
	}
	for _, i := range idx {
		if i == m.cur {
			order = append(order, i)
		}
	}
	for _, i := range order {
		x := m.draft[i]
		r := x.rect()
		// Both edges rounded the same way, so a shared edge is one line.
		c0, c1 := col(r.x), col(r.x+r.w)
		r0, r1 := row(r.y), row(r.y+r.h)
		c1, r1 = max(c1, c0+2), max(r1, r0+2)
		m.hits.boxes[i] = [4]int{c0, r0, c1 + 1, r1 + 1}
		sel := i == m.cur
		bc := color.Color(style.Muted)
		switch {
		case bad[i]:
			bc = style.Red
		case sel:
			bc = style.Blue
		}
		for cx := c0; cx < c1; cx++ {
			lines.join(cx, r0, cx+1, r0, bc, sel)
			lines.join(cx, r1, cx+1, r1, bc, sel)
		}
		for ry := r0; ry < r1; ry++ {
			lines.join(c0, ry, c0, ry+1, bc, sel)
			lines.join(c1, ry, c1, ry+1, bc, sel)
		}
		// Text inside: name, resolution, size; as much as fits.
		iw, ih := c1-c0-1, r1-r0-1
		info := []string{labels[i], fmt.Sprintf("%d×%d", x.Mode.W, x.Mode.H), Percent(x.Scale)}
		if x.Transform != 0 {
			info[2] += " · " + transformName(x.Transform)
		}
		for _, mm := range m.draft {
			if mm.Enabled && mm.MirrorOf == x.Desc {
				info = append(info, "+ mirrored")
				break
			}
		}
		n := min(len(info), ih)
		y0 := r0 + 1 + (ih-n)/2
		for j := 0; j < n; j++ {
			c, b := color.Color(style.Muted), false
			if j == 0 {
				c, b = style.Fg, sel
			}
			g.text(c0+1, y0+j, iw, info[j], c, b)
		}
	}
	lines.draw(g)
	return g.lines()
}

// offScreenLine lists monitors with no place on the canvas: off or mirroring.
func (m *Model) offScreenLine(labels []string, w int) string {
	var parts []string
	for i, x := range m.draft {
		var s string
		switch {
		case !x.Enabled:
			s = labels[i] + " is off"
		case x.MirrorOf != "":
			s = labels[i] + " mirrors " + m.labelOf(x.MirrorOf, labels)
		default:
			continue
		}
		if i == m.cur {
			parts = append(parts, txt("▸ "+s, style.Blue, true))
		} else {
			parts = append(parts, txt(s, style.Muted, false))
		}
	}
	if len(parts) == 0 {
		return ""
	}
	line := strings.Join(parts, txt("  ·  ", style.Dim, false))
	pad := max(0, (w-lipgloss.Width(line))/2)
	return style.Fit(strings.Repeat(" ", pad)+line, w)
}

func (m *Model) labelOf(desc string, labels []string) string {
	for i, x := range m.draft {
		if x.Desc == desc {
			return labels[i]
		}
	}
	return desc
}

// ---- settings ----

func (m *Model) settingLines(labels []string, iw int) []string {
	s := m.draft[m.cur]
	head := txt(labels[m.cur], style.Fg, true) + "  " + txt(s.Name+" · "+s.Desc, style.Muted, false)
	if m.adv {
		head = txt("Advanced", style.Magenta, true) + txt(" · ", style.Dim, false) + head
	}
	lines := []string{style.Fit(head, iw)}
	if m.adv {
		for r := 0; r < advRows; r++ {
			lines = append(lines, m.rowLine(m.advRow(r, labels), r == m.row, iw))
		}
		return lines
	}
	for r := 0; r < basicRows; r++ {
		lines = append(lines, m.rowLine(m.basicRow(r), r == m.row, iw))
	}
	lines = append(lines, "", m.buttons())
	return lines
}

type rowView struct {
	name, value, hint string
	off               bool // dimmed: not changeable now
}

func (m *Model) basicRow(r int) rowView {
	s := m.draft[m.cur]
	if !s.Enabled && r != rowScreen {
		return rowView{name: []string{"Resolution", "Size", "Brightness"}[r], value: "—", off: true}
	}
	switch r {
	case rowRes:
		hint := ""
		if s.Mode.Text == s.Preferred.Text {
			hint = "recommended"
		}
		return rowView{"Resolution", fmt.Sprintf("%d×%d · %s", s.Mode.W, s.Mode.H, s.Mode.HzText()), hint, false}
	case rowSize:
		w, h := s.LogicalSize()
		return rowView{"Size", Percent(s.Scale), fmt.Sprintf("looks like %d×%d", w, h), false}
	case rowBright:
		b, ok := m.bright[s.Name]
		switch {
		case !ok || b == brightLoading:
			return rowView{"Brightness", "reading…", "", true}
		case b < 0:
			return rowView{"Brightness", "not supported", m.note[s.Name], true}
		}
		const bw = 12
		fill := b * bw / 100
		bar := txt(strings.Repeat("█", fill), style.Blue, false) + txt(strings.Repeat("░", bw-fill), style.Dim, false)
		return rowView{"Brightness", bar + fmt.Sprintf("  %d %%", b), "", false}
	default:
		v := "on"
		if !s.Enabled {
			v = "off"
		}
		return rowView{"Screen", v, "", false}
	}
}

func (m *Model) advRow(r int, labels []string) rowView {
	s := m.draft[m.cur]
	if !s.Enabled {
		return rowView{name: advNames[r], value: "—", off: true}
	}
	switch r {
	case rowRot:
		return rowView{"Rotation", transformName(s.Transform), "", false}
	case rowMirror:
		if s.MirrorOf == "" {
			return rowView{"Mirror", "off", "shows its own desktop", false}
		}
		return rowView{"Mirror", m.labelOf(s.MirrorOf, labels), "shows the same picture", false}
	case rowOffset:
		if !s.Positioned() {
			return rowView{name: "Edge offset", value: "—", off: true}
		}
		return rowView{"Edge offset", offsetText(m.draft, m.cur), "H/L fine", false}
	case rowX, rowY:
		if !s.Positioned() {
			return rowView{name: advNames[r], value: "—", off: true}
		}
		v := s.X
		if r == rowY {
			v = s.Y
		}
		val := fmt.Sprintf("%d", v)
		if m.typing && m.row == r {
			val = m.typed + "▏"
			return rowView{advNames[r], val, "Enter sets it, Esc cancels", false}
		}
		return rowView{advNames[r], val, "type a number", false}
	default:
		if !s.Positioned() {
			return rowView{name: "Workspace", value: "—", off: true}
		}
		if s.Workspace == 0 {
			return rowView{"Workspace", "none", "opens on this screen at this desk", false}
		}
		return rowView{"Workspace", fmt.Sprintf("%d", s.Workspace), "opens on this screen at this desk", false}
	}
}

var advNames = []string{"Rotation", "Mirror", "Edge offset", "Position x", "Position y", "Workspace"}

func (m *Model) rowLine(r rowView, sel bool, iw int) string {
	const nameW = 13
	mark := "  "
	nc, vc := color.Color(style.Muted), color.Color(style.Fg)
	if r.off {
		vc = style.Muted
	}
	if sel {
		mark = txt("▸ ", style.Blue, true)
		nc = style.Fg
	}
	val := r.value
	if !strings.Contains(val, "\x1b") {
		val = txt(val, vc, sel)
	}
	left := mark + txt(fmt.Sprintf("%-*s", nameW, r.name), nc, sel) + val
	if r.hint != "" {
		left += "  " + txt(r.hint, style.Muted, false)
	}
	arrows := ""
	if sel && !r.off {
		arrows = txt("‹ h  l ›", style.Blue, false)
	}
	gap := iw - lipgloss.Width(left) - lipgloss.Width(arrows)
	if gap < 1 {
		return style.Fit(left, iw-lipgloss.Width(arrows)-1) + " " + arrows
	}
	return left + strings.Repeat(" ", gap) + arrows
}

func (m *Model) buttons() string {
	l := m.laptop()
	if l < 0 || len(m.live) < 2 {
		return ""
	}
	mir, lap := m.buttonLabels()
	btn := func(k, s string) string {
		return txt("[ ", style.Dim, false) + txt(k, style.Blue, true) + "  " + txt(s, style.Fg, false) + txt(" ]", style.Dim, false)
	}
	return btn("m", mir) + "   " + btn("o", lap) + "  " + txt("for now, not saved", style.Muted, false)
}

func (m *Model) buttonLabels() (string, string) {
	mir, lap := "Mirror laptop", "Laptop screen off"
	if m.mirroring() {
		mir = "Stop mirroring"
	}
	if l := m.laptop(); l >= 0 && !m.live[l].Enabled {
		lap = "Laptop screen on"
	}
	return mir, lap
}

func (m *Model) keyLines() []string {
	k := func(a, b string) string {
		return "  " + txt(fmt.Sprintf("%-12s", a), style.Fg, false) + txt(b, style.Muted, false)
	}
	return []string{
		txt("Keys", style.Fg, true),
		k("tab ⇧tab", "select monitor"),
		k("← → ↑ ↓", "put it left of / right of / above / below the others"),
		k("mouse", "click selects, drag places (it snaps), wheel = size"),
		k("j k", "setting row"),
		k("h l  H L", "change value (H L: small steps)"),
		k("Enter", "apply and save for this desk; keep it within 10 s"),
		k("m  o", "mirror laptop / laptop screen off, for now only"),
		k("a", "advanced: rotation, mirror, offset, x/y, workspace"),
		k("r  Esc  q", "reread from Hyprland / discard changes / quit"),
		txt("  any key closes this", style.Dim, false),
	}
}

func (m *Model) statusLine(w int) string {
	if m.confirm != nil {
		left := max(0, int(math.Ceil(time.Until(m.confirm.deadline).Seconds())))
		return style.Fit(txt("Keep this?", style.Yellow, true)+"  "+txt("y", style.Fg, true)+txt(" keep  ", style.Muted, false)+
			txt("n", style.Fg, true)+txt(" undo  ", style.Muted, false)+txt(fmt.Sprintf("· undoing in %d s", left), style.Yellow, false), w)
	}
	if m.busy != "" {
		return txt(m.busy, style.Muted, false)
	}
	if m.status == "" {
		return ""
	}
	st := strings.Join(strings.Fields(m.status), " ") // a newline would add a row
	if m.isErr {
		return style.Fit(txt("✗ "+st, style.Red, false), w)
	}
	return style.Fit(txt(st, style.Muted, false), w)
}

func (m *Model) helpLine() string {
	switch {
	case m.confirm != nil:
		return ""
	case m.typing:
		return style.Help("0-9", "type", "⏎", "set", "esc", "cancel")
	case m.adv:
		return style.Help("tab", "monitor", "←→↑↓", "place", "jk/hl", "settings", "⏎", "apply", "esc", "back")
	}
	return style.Help("tab", "monitor", "←→↑↓", "place", "jk/hl", "settings", "⏎", "apply", "a", "advanced", "?", "keys")
}

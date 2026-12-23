package bar

import (
	"bytes"
	"context"
	"fmt"
	"image/color"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/just-os/jos/internal/style"
)

// The columns, left to right.
const (
	colMiddle = iota
	colSide
	colHidden
	columns
)

const commitMsg = "Bar: change layout"

// The open y/n question.
const (
	askNone = iota
	askQuit
	askCommit
)

// Saving into jos-home: the pull can be cancelled until the writing starts.
const (
	pulling = iota
	writing
	cancelled
)

type (
	savedMsg struct {
		err    error
		note   string // why jos-home was not pulled
		stale  bool   // the config changed under us: nothing was written
		commit bool   // offer to commit it
		moved  bool   // now a file of jos-home, not of a layer
		quit   bool   // cancelled during the pull: nothing was written
	}
	committedMsg struct{ err error }
	spinMsg      time.Time
)

// Model is the Bubble Tea model of the bar editor.
type Model struct {
	be    Backend
	files Files
	doc   Doc
	err   error // the files cannot be read: only q works

	lay   Layout
	isNew map[string]bool // came with an update

	col    int
	cur    [columns]int
	off    [columns]int
	ask    int
	busy   bool
	spin   int
	status string
	isErr  bool
	phase  *atomic.Int32 // of a save into jos-home, else nil
	stop   context.CancelFunc
	w, h   int

	t0         time.Time
	FirstFrame time.Duration
}

// New builds the model; load fills it.
func New(be Backend, t0 time.Time) *Model {
	return &Model{be: be, t0: t0, w: 72, h: 22}
}

func (m *Model) Init() tea.Cmd { return nil }

// load reads the files and drops any changes on screen.
func (m *Model) load() {
	m.ask = askNone
	files, err := m.be.Load()
	if err != nil {
		m.err = err
		return
	}
	doc, err := parseDoc(files.Config, files.Default)
	m.files, m.doc, m.err = files, doc, nil
	if err != nil {
		path := files.ConfigPath
		if _, bad := parseDoc(nil, files.Default); bad != nil {
			path = files.DefaultPath
		}
		m.err = fmt.Errorf("%s\n%w", path, err)
		return
	}
	m.lay = doc.Layout.clone()
	if m.isNew == nil {
		m.isNew = map[string]bool{}
		for _, id := range doc.All {
			if files.HaveSeen && doc.Defined[id] && !slices.Contains(files.Seen, id) {
				m.isNew[id] = true
			}
		}
	}
	m.clamp()
}

// remember records the icons on screen, so only later ones are new.
func (m *Model) remember() {
	if m.err != nil {
		return
	}
	if err := m.be.Remember(m.doc.All); err != nil {
		m.status, m.isErr = err.Error(), true
	}
}

func (m *Model) dirty() bool { return m.err == nil && !m.lay.equal(m.doc.Layout) }

// column returns the icons of a column, top to bottom.
func (m *Model) column(c int) []string {
	switch c {
	case colMiddle:
		return slices.Concat(m.lay.Before, m.lay.After)
	case colSide:
		return m.lay.Side
	}
	return slices.DeleteFunc(slices.Clone(m.doc.All), func(id string) bool {
		return slices.Contains(m.lay.Before, id) || slices.Contains(m.lay.After, id) || slices.Contains(m.lay.Side, id)
	})
}

func (m *Model) selected() (string, bool) {
	l := m.column(m.col)
	if m.cur[m.col] >= len(l) {
		return "", false
	}
	return l[m.cur[m.col]], true
}

func (m *Model) clamp() {
	for c := range columns {
		m.cur[c] = max(0, min(m.cur[c], len(m.column(c))-1))
	}
}

func (m *Model) goTo(c int, id string) {
	m.col = c
	m.cur[c] = max(0, slices.Index(m.column(c), id))
}

// reorder moves the selected icon up (-1) or down, in Middle also across the clock.
func (m *Model) reorder(d int) {
	i := m.cur[m.col]
	switch m.col {
	case colMiddle:
		n, nb := len(m.lay.Before)+len(m.lay.After), len(m.lay.Before)
		if n == 0 {
			return
		}
		all := m.column(colMiddle)
		switch {
		case d > 0 && i == nb-1:
			nb--
		case d < 0 && i == nb:
			nb++
		case i+d >= 0 && i+d < n:
			all[i], all[i+d] = all[i+d], all[i]
			m.cur[m.col] = i + d
		}
		m.lay.Before, m.lay.After = all[:nb:nb], all[nb:]
	case colSide:
		if j := i + d; j >= 0 && j < len(m.lay.Side) && i < len(m.lay.Side) {
			m.lay.Side[i], m.lay.Side[j] = m.lay.Side[j], m.lay.Side[i]
			m.cur[m.col] = j
		}
	}
}

func (m *Model) remove(id string) {
	is := func(s string) bool { return s == id }
	m.lay.Before = slices.DeleteFunc(m.lay.Before, is)
	m.lay.After = slices.DeleteFunc(m.lay.After, is)
	m.lay.Side = slices.DeleteFunc(m.lay.Side, is)
}

// put appends an icon that is in no column to column c.
func (m *Model) put(c int, id string) {
	switch c {
	case colMiddle:
		m.lay.After = append(m.lay.After, id)
	case colSide:
		m.lay.Side = append(m.lay.Side, id)
	}
}

// shift moves the selected icon to the column on the left (-1) or right.
func (m *Model) shift(d int) {
	id, ok := m.selected()
	to := m.col + d
	if !ok || to < 0 || to >= columns {
		return
	}
	m.remove(id)
	m.put(to, id)
	m.goTo(to, id)
	m.clamp()
}

func (m *Model) reset() {
	m.lay = m.doc.Default.clone()
	m.clamp()
	m.status, m.isErr = "default lists; s saves", false
}

func (m *Model) save() tea.Cmd {
	// read again: the file may have changed while the window was open
	files, err := m.be.Load()
	var config []byte
	if err == nil {
		if config, err = build(files.Config, files.Default, m.lay); err != nil {
			err = fmt.Errorf("%s: %w", files.ConfigPath, err)
		}
	}
	if err != nil {
		m.status, m.isErr = err.Error(), true
		return nil
	}
	if config == nil {
		m.status, m.isErr = "nothing to save", false
		return nil
	}
	m.busy, m.status = true, ""
	be := m.be
	work := func() tea.Msg { return savedMsg{err: be.Save(config)} }
	if files.InRepo {
		loaded := m.files.Config
		lay := m.lay.clone()
		ctx, stop := context.WithCancel(context.Background())
		phase := new(atomic.Int32)
		m.phase, m.stop = phase, stop
		work = func() tea.Msg {
			defer stop()
			return saveInRepo(ctx, phase, be, loaded, lay)
		}
	}
	return tea.Batch(m.spinCmd(), work)
}

// saveInRepo pulls jos-home and saves, unless the config is no longer the one
// that was loaded.
func saveInRepo(ctx context.Context, phase *atomic.Int32, be Backend, loaded []byte, lay Layout) savedMsg {
	msg := savedMsg{note: be.Pull(ctx)}
	if !phase.CompareAndSwap(pulling, writing) {
		return savedMsg{quit: true}
	}
	files, err := be.Load()
	if err == nil && !bytes.Equal(files.Config, loaded) {
		msg.stale = true
		return msg
	}
	var config []byte
	if err == nil {
		config, err = build(files.Config, files.Default, lay)
	}
	if err == nil {
		err = be.Save(config)
	}
	if err == nil {
		msg.moved = files.Layer
		changed, gitErr := be.Changed()
		msg.commit = changed
		if gitErr != nil {
			msg.note = strings.TrimPrefix(msg.note+"; "+gitErr.Error(), "; ")
		}
	}
	msg.err = err
	return msg
}

// saved shows how saving ended.
func (m *Model) saved(msg savedMsg) {
	m.busy, m.phase = false, nil
	id, ok := m.selected()
	switch {
	case msg.stale:
		m.load()
		m.status, m.isErr = "config.jsonc changed since it was loaded: not saved, reloaded. Arrange and save again.", true
	case msg.err != nil: // the changes stay on screen
		m.status, m.isErr = msg.err.Error(), true
	default:
		m.load()
		m.status, m.isErr = "saved, bar restarted", false
		m.remember()
		if msg.commit {
			m.ask = askCommit
		}
	}
	if ok {
		m.goTo(m.col, id)
	}
	if msg.moved {
		m.status = "Layout is now in jos-home, not taken from the layer.\n" + m.status
	}
	if msg.note != "" {
		m.status = msg.note + "\n" + m.status
	}
}

func (m *Model) spinCmd() tea.Cmd {
	return tea.Tick(120*time.Millisecond, func(t time.Time) tea.Msg { return spinMsg(t) })
}

func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
	case spinMsg:
		if m.busy {
			m.spin++
			return m, m.spinCmd()
		}
	case savedMsg:
		if msg.quit {
			return m, tea.Quit
		}
		m.saved(msg)
	case committedMsg:
		m.busy = false
		m.status, m.isErr = "committed (not pushed)", false
		if msg.err != nil {
			m.status, m.isErr = msg.err.Error()+"\nThe layout is saved.", true
		}
	case tea.KeyPressMsg:
		return m, m.key(msg.String())
	}
	return m, nil
}

func (m *Model) key(s string) tea.Cmd {
	if m.busy {
		// Only the pull can be cancelled: quitting while the file is written
		// could leave a bar that does not start. Quit once git has stopped.
		if (s == "q" || s == "esc" || s == "ctrl+c") && m.phase != nil && m.phase.CompareAndSwap(pulling, cancelled) {
			m.stop()
		}
		return nil
	}
	if s == "ctrl+c" {
		return tea.Quit
	}
	switch ask := m.ask; ask {
	case askQuit:
		m.ask = askNone
		if s == "y" {
			return tea.Quit
		}
		return nil
	case askCommit:
		m.ask = askNone
		if s != "y" {
			m.status, m.isErr = "not committed; jos-home has the change", false
			return nil
		}
		m.busy, m.status = true, ""
		be := m.be
		return tea.Batch(m.spinCmd(), func() tea.Msg { return committedMsg{be.Commit(commitMsg)} })
	}
	if m.err != nil {
		if s == "q" || s == "esc" {
			return tea.Quit
		}
		return nil
	}
	m.status = ""
	switch s {
	case "q", "esc":
		if !m.dirty() {
			return tea.Quit
		}
		m.ask = askQuit
	case "h", "left":
		m.col = max(0, m.col-1)
	case "l", "right":
		m.col = min(columns-1, m.col+1)
	case "j", "down":
		m.cur[m.col]++
		m.clamp()
	case "k", "up":
		m.cur[m.col]--
		m.clamp()
	case "J", "shift+down":
		m.reorder(1)
	case "K", "shift+up":
		m.reorder(-1)
	case "H", "shift+left":
		m.shift(-1)
	case "L", "shift+right":
		m.shift(1)
	case "w":
		m.lay.WSRight = !m.lay.WSRight
	case "s":
		return m.save()
	case "r":
		m.reset()
	}
	return nil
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

func text(s string, c color.Color) string { return style.Text(s, c, nil, false) }

// sometimes marks an icon that the bar does not always show.
var sometimes = style.G("◦", "o")

// reason is the line about when the selected icon shows.
func (m *Model) reason() string {
	id, ok := m.selected()
	switch {
	case !ok:
	case visibility[id] != "":
		return text(sometimes+" "+visibility[id], style.Muted)
	case m.doc.Script[id]:
		return text("May hide when its script prints nothing", style.Muted)
	}
	return ""
}

// Render draws the screen into a w x h string (used by View and --once).
func (m *Model) Render(w, h int) string {
	if h < 18 || w < 70 {
		return "terminal too small"
	}
	iw, ih := w-4, h-2
	title := style.Text("󰕮", style.Blue, nil, true) + "  " + style.Text("Bar layout", style.Fg, nil, true)
	right := ""
	phase := int32(writing)
	if m.busy && m.phase != nil {
		phase = m.phase.Load()
	}
	switch {
	case phase == pulling:
		right = text(style.Spinner(m.spin)+" Pulling jos-home", style.Muted)
	case phase == cancelled:
		right = text(style.Spinner(m.spin)+" stopping", style.Muted)
	case m.busy && m.files.InRepo:
		right = text(style.Spinner(m.spin)+" Saving", style.Muted)
	case m.busy:
		right = text(style.Spinner(m.spin)+" restarting the bar", style.Muted)
	case m.dirty():
		right = text("not saved", style.Yellow)
	}
	lines := []string{title + strings.Repeat(" ", max(1, iw-lipgloss.Width(title)-lipgloss.Width(right))) + right, ""}

	var status []string
	if m.status != "" {
		c := style.Green
		if m.isErr {
			c = style.Red
		}
		for _, l := range strings.Split(ansi.Wrap(m.status, iw, ""), "\n") {
			status = append(status, text(l, c))
		}
	}
	switch m.ask {
	case askQuit:
		status = append(status, text("quit without saving? y/n", style.Yellow))
	case askCommit:
		status = append(status, text("Commit \""+commitMsg+"\" in your personal repo? [y/N]", style.Yellow))
	}
	status = status[max(0, len(status)-6):] // git can say a lot; its end matters

	var help []string
	switch {
	case m.err != nil:
		lines = append(lines, text("The bar config cannot be read. Nothing is changed.", style.Red), "")
		for _, l := range strings.Split(ansi.Wrap(m.err.Error(), iw, ""), "\n") {
			lines = append(lines, text(l, style.Muted))
		}
		help = []string{style.Help("q", "quit")}
	default:
		ws := func(label string, on bool) string {
			if on {
				return style.Text("‹ "+label+" ›", style.Fg, style.Sel, true)
			}
			return text("  "+label+"  ", style.Muted)
		}
		row := "Workspaces  " + ws("left", !m.lay.WSRight) + " " + ws("right", m.lay.WSRight)
		legend := text(sometimes+" not always shown", style.Muted)
		lines = append(lines, row+strings.Repeat(" ", max(1, iw-lipgloss.Width(row)-lipgloss.Width(legend)))+legend, "")
		help = []string{
			style.Help("h/l", "column", "j/k", "move", "J/K", "order", "H/L", "to column", "w", "side"),
			style.Help("r", "reset", "s", "save", "q", "quit"),
		}
		if phase == pulling {
			help = []string{"", style.Help("q", "cancel")}
		}
		// reason, status (at least one line) and help below, column titles above
		rows := ih - len(lines) - 2 - max(1, len(status)) - len(help)
		lines = append(lines, m.columnLines(iw, rows)...)
		lines = append(lines, m.reason())
	}

	foot := max(1, len(status)) + len(help)
	for len(lines) < ih-foot {
		lines = append(lines, "")
	}
	lines = lines[:ih-foot]
	if len(status) == 0 {
		status = []string{""}
	}
	return style.Box(slices.Concat(lines, status, help), w, h)
}

// label says where an icon comes from; none means it is in the default bar.
func (m *Model) label(id string) (string, color.Color) {
	switch {
	case m.isNew[id]:
		return "new", style.Green
	case m.doc.InBar[id]:
		return "", style.Muted
	case m.doc.Defined[id]:
		return "optional", style.Muted
	}
	return "custom", style.Magenta
}

func (m *Model) symbol(id string) string {
	s := known[id][1]
	if s == "" {
		s = m.doc.Format[id]
	}
	if s = strings.TrimSpace(s); s == "" || strings.Contains(s, "{") {
		return style.Bullet
	}
	return s
}

func (m *Model) columnLines(iw, rows int) []string {
	const gap = 1
	cw := min(30, (iw-2*gap)/columns)
	side := "Right side"
	if m.lay.WSRight {
		side = "Left side"
	}
	var cols [columns][]string
	for c, title := range [columns]string{"Middle", side, "Hidden"} {
		ids := m.column(c)
		var body []string
		at := 0 // the body line of the cursor
		for i := 0; i <= len(ids); i++ {
			if c == colMiddle && i == len(m.lay.Before) {
				body = append(body, text(" ── clock "+strings.Repeat("─", cw-11), style.Dim))
			}
			if i == len(ids) {
				break
			}
			sel := c == m.col && i == m.cur[c]
			if i == m.cur[c] {
				at = len(body)
			}
			body = append(body, m.row(ids[i], cw, sel))
		}
		off := max(0, min(m.off[c], len(body)-rows))
		off = max(min(off, at), at-rows+1)
		m.off[c] = off

		tc := style.Muted
		if c == m.col {
			tc = style.Blue
		}
		head := " " + text(title, tc)
		if off > 0 {
			head += text(" ↑", style.Muted)
		}
		if off+rows < len(body) {
			head += text(" ↓", style.Muted)
		}
		col := []string{head}
		for i := off; i < off+rows; i++ {
			l := ""
			if i < len(body) {
				l = body[i]
			}
			col = append(col, l)
		}
		for i := range col {
			col[i] = style.Fit(col[i], cw)
		}
		cols[c] = col
	}
	out := make([]string, rows+1)
	for i := range out {
		out[i] = cols[0][i] + " " + cols[1][i] + " " + cols[2][i]
	}
	return out
}

func (m *Model) row(id string, w int, sel bool) string {
	var bg color.Color
	mark := " "
	if sel {
		bg, mark = style.Sel, text("▌", style.Blue)
	}
	t := func(s string, c color.Color) string { return style.Text(s, c, bg, false) }
	label, lc := m.label(id)
	nw := w - 5
	if label != "" {
		nw -= len(label) + 1
		label = " " + label
	}
	sym := style.Fit(m.symbol(id), 2)
	flag := " "
	if visibility[id] != "" {
		flag = sometimes
	}
	return mark + t(sym, style.Fg) + t(flag+" ", style.Muted) + t(style.Fit(name(id), nw), style.Fg) + t(label, lc)
}

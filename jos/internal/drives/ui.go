package drives

import (
	"errors"
	"fmt"
	"image/color"
	"os/exec"
	"strings"
	"time"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/just-os/jos/internal/style"
)

type (
	drivesMsg struct {
		ds  []Drive
		err error
	}
	tickMsg time.Time
	opMsg   struct {
		text string
		err  error
		quit bool
	}
)

const (
	modeList = iota
	modePass // typing the passphrase of an encrypted partition
)

// row is one line of the list: a drive (part < 0) or one of its filesystems.
type row struct{ drive, part int }

// Model is the Bubble Tea model of the drives screen.
type Model struct {
	be     Backend
	ds     []Drive
	rows   []row
	cur    int
	w, h   int
	busy   string // what runs now ("Ejecting /dev/sdb")
	status string
	isErr  bool
	fm     string // terminal file manager, "" if none is installed
	t0     time.Time

	mode    int
	passDev string // the encrypted partition the passphrase is for
	pass    []rune
	show    bool
	passErr string
}

// fileManagers are tried in this order for the o key.
var fileManagers = []string{"yazi", "lf", "nnn", "ranger", "mc"}

// New builds the model from an already loaded list so the first frame has data.
func New(be Backend, ds []Drive, t0 time.Time) *Model {
	m := &Model{be: be, t0: t0, w: 72, h: 22}
	for _, f := range fileManagers {
		if _, err := exec.LookPath(f); err == nil {
			m.fm = f
			break
		}
	}
	m.setDrives(ds)
	return m
}

// setDrives stores a new list and keeps the cursor on the same device if it is still there.
func (m *Model) setDrives(ds []Drive) {
	prev := m.devAt(m.cur)
	m.ds = ds
	m.rows = m.rows[:0]
	for i, d := range ds {
		m.rows = append(m.rows, row{i, -1})
		for j := range d.Parts {
			m.rows = append(m.rows, row{i, j})
		}
	}
	for i := range m.rows {
		if m.devAt(i) == prev {
			m.cur = i
		}
	}
	m.cur = max(0, min(m.cur, len(m.rows)-1))
}

func (m *Model) devAt(i int) string {
	if i < 0 || i >= len(m.rows) {
		return ""
	}
	r := m.rows[i]
	if r.part < 0 {
		return m.ds[r.drive].Path
	}
	return m.ds[r.drive].Parts[r.part].Path
}

func (m *Model) Init() tea.Cmd { return m.tickCmd() }

func (m *Model) tickCmd() tea.Cmd {
	return tea.Tick(2*time.Second, func(t time.Time) tea.Msg { return tickMsg(t) })
}

func (m *Model) loadCmd() tea.Cmd {
	return func() tea.Msg {
		ds, err := m.be.Drives()
		return drivesMsg{ds, err}
	}
}

func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
	case tickMsg:
		return m, tea.Batch(m.loadCmd(), m.tickCmd())
	case drivesMsg:
		if msg.err != nil {
			m.status, m.isErr = msg.err.Error(), true
		} else {
			m.setDrives(msg.ds)
			if m.mode == modePass && !m.hasDev(m.passDev) {
				m.endPass()
				m.status, m.isErr = m.passDev+" is gone", true
			}
		}
	case opMsg:
		m.busy = ""
		if errors.Is(msg.err, ErrPassphrase) {
			m.mode, m.passErr, m.status = modePass, "Wrong passphrase, try again", ""
			return m, m.loadCmd()
		}
		if msg.err != nil {
			m.status, m.isErr = msg.err.Error(), true
		} else {
			m.status, m.isErr = msg.text, false
		}
		if msg.quit && msg.err == nil {
			return m, tea.Quit
		}
		return m, m.loadCmd()
	case tea.PasteMsg:
		if m.mode == modePass {
			// only the line ends go: a passphrase may start or end with a space
			m.pass = append(m.pass, []rune(strings.TrimRight(msg.Content, "\r\n"))...)
			m.passErr = ""
		}
	case tea.KeyPressMsg:
		if m.mode == modePass {
			return m.keyPass(msg)
		}
		return m.key(msg.String())
	}
	return m, nil
}

func (m *Model) hasDev(dev string) bool {
	for i := range m.rows {
		if m.devAt(i) == dev {
			return true
		}
	}
	return false
}

// endPass leaves the passphrase prompt and wipes what was typed.
func (m *Model) endPass() {
	clear(m.pass)
	m.pass, m.mode, m.passErr, m.show = nil, modeList, "", false
}

// keyPass handles keys while the passphrase is typed. The passphrase is only
// ever in m.pass and in the bytes handed to the backend; both are wiped.
func (m *Model) keyPass(k tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch s := k.String(); s {
	case "ctrl+c":
		return m, tea.Quit
	case "esc":
		m.endPass()
	case "tab":
		m.show = !m.show
	case "backspace":
		if len(m.pass) > 0 {
			m.pass = m.pass[:len(m.pass)-1]
		}
	case "ctrl+u":
		clear(m.pass)
		m.pass = nil
	case "enter":
		if len(m.pass) == 0 {
			m.passErr = "Type the passphrase"
			break
		}
		var pw []byte
		for _, r := range m.pass {
			pw = utf8.AppendRune(pw, r)
		}
		dev, be := m.passDev, m.be
		m.endPass()
		m.status = ""
		m.busy = "Unlocking " + dev
		return m, func() tea.Msg {
			defer clear(pw)
			opened, err := be.Unlock(dev, pw)
			if err != nil {
				return opMsg{err: err}
			}
			mp, err := be.Mount(opened)
			if err != nil {
				return opMsg{err: fmt.Errorf("unlocked %s, but mounting failed: %w", dev, err)}
			}
			return opMsg{text: "Unlocked and mounted at " + mp}
		}
	default:
		if t := k.Key().Text; t != "" {
			m.pass = append(m.pass, []rune(t)...)
			m.passErr = ""
		}
	}
	return m, nil
}

// target returns the selected drive and the filesystems the key acts on:
// the selected one, or all of the drive's when the drive row is selected.
func (m *Model) target() (Drive, []Part, bool) {
	if m.cur >= len(m.rows) {
		return Drive{}, nil, false
	}
	r := m.rows[m.cur]
	d := m.ds[r.drive]
	if r.part < 0 {
		return d, d.Parts, true
	}
	p := d.Parts[r.part]
	ps := []Part{p}
	if p.Encrypted() {
		ps = append(ps, openedSides(d.Parts, p.Path)...)
	}
	return d, ps, true
}

// openedSides are the unlocked sides of the encrypted partition dev.
func openedSides(ps []Part, dev string) []Part {
	var out []Part
	for _, p := range ps {
		if p.Parent == dev {
			out = append(out, p)
		}
	}
	return out
}

// lockedParts are the encrypted partitions among parts that are not unlocked.
func lockedParts(all, parts []Part) []Part {
	var out []Part
	for _, p := range parts {
		if p.Encrypted() && len(openedSides(all, p.Path)) == 0 {
			out = append(out, p)
		}
	}
	return out
}

// lockTargets are the encrypted partitions of a drive that are unlocked now.
func lockTargets(all []Part) []Part {
	var out []Part
	for _, p := range all {
		if p.Encrypted() && len(openedSides(all, p.Path)) > 0 {
			out = append(out, p)
		}
	}
	return out
}

func (m *Model) key(s string) (tea.Model, tea.Cmd) {
	switch s {
	case "q", "esc", "ctrl+c":
		return m, tea.Quit
	case "j", "down", "ctrl+n":
		if m.cur < len(m.rows)-1 {
			m.cur++
		}
		return m, nil
	case "k", "up", "ctrl+p":
		if m.cur > 0 {
			m.cur--
		}
		return m, nil
	case "r":
		m.status = ""
		return m, m.loadCmd()
	}
	if m.busy != "" {
		return m, nil // one action at a time
	}
	d, parts, ok := m.target()
	if !ok {
		return m, nil
	}
	be := m.be
	switch s {
	case "enter", "m":
		var todo []Part
		for _, p := range parts {
			if p.Mount == "" && p.Mountable() {
				todo = append(todo, p)
			}
		}
		if len(todo) == 0 {
			if l := lockedParts(d.Parts, parts); len(l) > 0 {
				m.mode, m.passDev, m.pass, m.passErr, m.show = modePass, l[0].Path, nil, "", false
				m.status = ""
				return m, nil
			}
			m.status, m.isErr = "Nothing to mount here", false
			return m, nil
		}
		m.busy = "Mounting " + todo[0].Path
		return m, func() tea.Msg {
			var at []string
			for _, p := range todo {
				mp, err := be.Mount(p.Path)
				if err != nil {
					return opMsg{err: err}
				}
				at = append(at, mp)
			}
			return opMsg{text: "Mounted at " + strings.Join(at, ", ")}
		}
	case "u":
		todo := mounted(parts)
		if len(todo) == 0 {
			m.status, m.isErr = "Not mounted", false
			return m, nil
		}
		m.busy = "Unmounting " + todo[0].Path
		return m, func() tea.Msg {
			for _, p := range todo {
				if err := be.Unmount(p.Path); err != nil {
					return opMsg{err: err}
				}
			}
			return opMsg{text: "Unmounted " + driveName(d) + ", safe to remove"}
		}
	case "e":
		todo, locks := mounted(d.Parts), lockTargets(d.Parts)
		m.busy = "Ejecting " + driveName(d)
		return m, func() tea.Msg {
			// in this order: unmount, lock the encrypted partitions, power off
			for _, p := range todo {
				if err := be.Unmount(p.Path); err != nil {
					return opMsg{err: err}
				}
			}
			for _, p := range locks {
				if err := be.Lock(p.Path); err != nil {
					return opMsg{err: err}
				}
			}
			if err := be.PowerOff(d.Path); err != nil {
				return opMsg{err: err}
			}
			return opMsg{text: "Ejected " + driveName(d) + ", you can unplug it"}
		}
	case "o":
		if m.fm == "" {
			return m, nil
		}
		todo := mounted(parts)
		if len(todo) == 0 {
			m.status, m.isErr = "Mount it first (m)", false
			return m, nil
		}
		dir, fm := todo[0].Mount, m.fm
		return m, func() tea.Msg {
			err := exec.Command("setsid", "-f", "foot", "-D", dir, "-e", fm).Run()
			return opMsg{text: "Opened " + dir, err: err, quit: true}
		}
	}
	return m, nil
}

func mounted(ps []Part) []Part {
	var out []Part
	for _, p := range ps {
		if p.Mount != "" {
			out = append(out, p)
		}
	}
	return out
}

func driveName(d Drive) string {
	if d.Model != "" {
		return d.Model
	}
	return d.Path
}

// human formats a size in decimal units, as printed on drives.
func human(b int64) string {
	units := []string{"B", "kB", "MB", "GB", "TB"}
	f := float64(b)
	i := 0
	for f >= 1000 && i < len(units)-1 {
		f /= 1000
		i++
	}
	if i == 0 || f >= 100 {
		return fmt.Sprintf("%.0f %s", f, units[i])
	}
	return fmt.Sprintf("%.1f %s", f, units[i])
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
	if termH < 6 || termW < 24 {
		return "terminal too small"
	}
	iw := termW - 4
	lines := []string{style.Text("󰕓", style.Blue, nil, true) + "  " + style.Text("USB drives", style.Fg, nil, true), ""}

	if len(m.rows) == 0 {
		lines = append(lines, style.Text("No USB drives", style.Muted, nil, false))
	}
	for i, r := range m.rows {
		if r.part < 0 && r.drive > 0 {
			lines = append(lines, "")
		}
		lines = append(lines, m.rowLine(i, iw))
		if m.mode == modePass && m.devAt(i) == m.passDev {
			lines = append(lines, m.passLine())
		}
	}

	// The status may be long (an error): wrap it, never cut it. The list gives
	// up rows for it, down to 4.
	status := m.statusLines(iw)
	if most := max(1, termH-2-1-4); len(status) > most {
		status = status[:most]
		status[most-1] = ansi.Truncate(status[most-1], iw-1, "") + "…"
	}
	body := termH - 2 - 1 - len(status)
	if len(lines) > body {
		lines = lines[:body]
	}
	for len(lines) < body {
		lines = append(lines, "")
	}
	help := []string{"j/k", "move", "⏎/m", "mount", "u", "unmount", "e", "eject"}
	if m.fm != "" {
		help = append(help, "o", "open")
	}
	help = append(help, "r", "refresh", "q", "quit")
	hl := style.Help(help...)
	if m.mode == modePass {
		hl = style.Help("⏎", "unlock", "tab", "show", "^u", "clear", "esc", "cancel")
	}
	lines = append(append(lines, status...), hl)
	box := style.Box(lines, termW, termH)
	return lipgloss.Place(termW, termH, lipgloss.Center, lipgloss.Center, box)
}

func (m *Model) rowLine(i, w int) string {
	r := m.rows[i]
	d := m.ds[r.drive]
	sel := i == m.cur
	var bg color.Color
	if sel {
		bg = style.Sel
	}
	t := func(s string, c color.Color, bold bool) string { return style.Text(s, c, bg, bold) }
	mark := t(" ", style.Fg, false)
	if sel {
		mark = t("▌", style.Blue, false)
	}

	var left, right string
	if r.part < 0 {
		info := human(d.Size)
		if d.Tran != "" {
			info = d.Tran + ", " + info
		}
		left = mark + t(" 󰕓  ", style.Blue, false) + t(driveName(d), style.Fg, true) +
			t("  "+info, style.Muted, false)
		if len(d.Parts) == 0 {
			right = t("no filesystem", style.Muted, false)
		}
	} else {
		p := d.Parts[r.part]
		label := p.Label
		if label == "" {
			label = strings.TrimPrefix(p.Path, "/dev/")
		}
		icon, col := "󰉋", style.Fg
		if p.Mount != "" {
			col = style.Green
		}
		indent := "     "
		if p.Parent != "" { // the opened side of an encrypted partition
			indent = "       "
			if p.Label == "" {
				label = "unlocked"
			}
		}
		left = mark + t(indent+icon+"  ", col, false) + t(fmt.Sprintf("%-14s", label), col, sel) +
			t(fmt.Sprintf(" %-6s %9s", p.FSType, human(p.Size)), style.Muted, false)
		switch {
		case p.Mount != "":
			right = t(p.Mount, style.Green, false)
		case p.Encrypted() && len(openedSides(d.Parts, p.Path)) > 0:
			right = t("unlocked", style.Muted, false)
		case p.Encrypted():
			right = t("encrypted", style.Muted, false)
		case !p.Mountable():
			right = t("no filesystem", style.Muted, false)
		default:
			right = t("not mounted", style.Muted, false)
		}
	}
	pad := max(1, w-lipgloss.Width(left)-lipgloss.Width(right))
	return style.Fit(left+t(strings.Repeat(" ", pad), style.Fg, false)+right, w)
}

func (m *Model) passLine() string {
	shown := strings.Repeat("•", len(m.pass))
	if m.show {
		shown = string(m.pass)
	}
	l := "     " + style.Text("Passphrase ", style.Muted, nil, false) +
		style.Text(shown, style.Fg, nil, false) + style.Text("▏", style.Blue, nil, false)
	if m.passErr != "" {
		l += "  " + style.Text(m.passErr, style.Red, nil, false)
	}
	return l
}

// statusLines is the status as lines of at most w cells (at least one line,
// maybe empty). Long messages wrap at spaces, and words longer than a line
// break where they must.
func (m *Model) statusLines(w int) []string {
	col, text := style.Green, m.status
	switch {
	case m.busy != "":
		col = style.Yellow
		text = style.Spinner(int(time.Since(m.t0)/(100*time.Millisecond))) + " " + m.busy + "…"
	case text == "":
		return []string{""}
	case m.isErr:
		col = style.Red
	}
	var out []string
	for _, l := range strings.Split(ansi.Wrap(text, max(w, 1), ""), "\n") {
		out = append(out, style.Text(l, col, nil, false))
	}
	return out
}

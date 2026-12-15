package calendar

import (
	"fmt"
	"image/color"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/just-os/jos/internal/style"
)

type tickMsg time.Time

// Model is the Bubble Tea model of the calendar.
type Model struct {
	now    func() time.Time
	local  Zone
	clocks []Zone
	at     time.Time // the instant shown by the world clock
	today  time.Time
	sel    time.Time
	w, h   int

	t0         time.Time
	FirstFrame time.Duration
}

// New starts on today. now is the clock; tests and --demo pass a fixed one.
func New(now func() time.Time, t0 time.Time, local Zone, clocks []Zone) *Model {
	at := now()
	td := civil(at.In(local.Loc))
	return &Model{now: now, local: local, clocks: clocks, at: at, today: td, sel: td, t0: t0, w: 72, h: 22}
}

// refresh reads the clock: the world clock instant and today's date.
func (m *Model) refresh() {
	m.at = m.now()
	m.today = civil(m.at.In(m.local.Loc))
}

func (m *Model) Init() tea.Cmd { return m.tick() }

// tick fires just after the next full minute, when the clocks change.
func (m *Model) tick() tea.Cmd {
	n := m.now()
	d := n.Truncate(time.Minute).Add(time.Minute).Sub(n) + 50*time.Millisecond
	return tea.Tick(d, func(t time.Time) tea.Msg { return tickMsg(t) })
}

func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
	case tickMsg:
		// Keeps "today" right when the popup stays open past midnight.
		// The selected day stays where the user put it.
		m.refresh()
		return m, m.tick()
	case tea.KeyPressMsg:
		return m.key(msg.String())
	}
	return m, nil
}

func (m *Model) key(s string) (tea.Model, tea.Cmd) {
	switch s {
	case "q", "esc", "ctrl+c":
		return m, tea.Quit
	case "h", "left":
		m.sel = addDays(m.sel, -1)
	case "l", "right":
		m.sel = addDays(m.sel, 1)
	case "k", "up":
		m.sel = addDays(m.sel, -7)
	case "j", "down":
		m.sel = addDays(m.sel, 7)
	case "n", "pgdown":
		m.sel = addMonths(m.sel, 1)
	case "p", "pgup":
		m.sel = addMonths(m.sel, -1)
	case "N", "shift+n", "shift+pgdown", "shift+right", "shift+l":
		m.sel = addYears(m.sel, 1)
	case "P", "shift+p", "shift+pgup", "shift+left", "shift+h":
		m.sel = addYears(m.sel, -1)
	case "t":
		m.refresh()
		m.sel = m.today
	}
	return m, nil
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

type col = color.Color

// onAccent is the text colour on the blue "today" cell.
func onAccent() col {
	if style.Theme() == "light" {
		return lipgloss.Color("#ffffff")
	}
	return lipgloss.Color("#1a1b26")
}

// day draws one day cell, 4 wide (" 15 ").
func (m *Model) day(d time.Time, month time.Month) string {
	s := fmt.Sprintf(" %2d ", d.Day())
	fg, bg, bold := col(style.Fg), col(nil), false
	weekend := d.Weekday() == time.Saturday || d.Weekday() == time.Sunday
	switch {
	case d.Month() != month:
		fg = style.Dim
	case weekend:
		fg = style.Muted
	}
	if d.Equal(m.sel) && d.Month() == month {
		bg, bold = style.Sel, true
		if weekend {
			fg = style.Fg
		}
	}
	if d.Equal(m.today) && d.Month() == month {
		fg, bg, bold = onAccent(), style.Blue, true
	}
	return style.Text(s, fg, bg, bold)
}

var dayNames = [7]string{"Mo", "Tu", "We", "Th", "Fr", "Sa", "Su"}

const colW = 34 // width of the month column

// monthBlock draws the month of first: title, day names and six week rows (8 lines).
func (m *Model) monthBlock(first time.Time) []string {
	y, mo := first.Year(), first.Month()
	lines := []string{style.Text(fmt.Sprintf("%s %d", mo, y), style.Fg, nil, true)}
	hdr := style.Text("Wk  ", style.Dim, nil, false)
	for i, n := range dayNames {
		c := col(style.Muted)
		if i < 5 {
			c = style.Fg
		}
		hdr += style.Text(" "+n+" ", c, nil, false)
	}
	lines = append(lines, hdr)
	weeks := monthGrid(y, mo)
	for r := 0; r < 6; r++ {
		if r >= len(weeks) {
			lines = append(lines, "")
			continue
		}
		row := style.Text(fmt.Sprintf("%-4d", weeks[r].Num), style.Dim, nil, false)
		for _, d := range weeks[r].Days {
			row += m.day(d, mo)
		}
		lines = append(lines, row)
	}
	return lines
}

// clockPanel draws the world clock in at most w cells, one row per zone.
func (m *Model) clockPanel(w, maxRows int) []string {
	rows := clockRows(m.local, m.clocks, m.at)
	if len(rows) > maxRows {
		rows = rows[:maxRows]
	}
	nameW, diffW, dayW := 0, 0, 0
	for _, r := range rows {
		nameW = max(nameW, lipgloss.Width(r.Name))
		diffW = max(diffW, len(r.Diff))
		dayW = max(dayW, len(r.Day))
	}
	rest := 1 + 5
	if diffW > 0 {
		rest += 1 + diffW
	}
	if dayW > 0 {
		rest += 1 + dayW
	}
	nameW = max(1, min(nameW, w-rest))
	lines := []string{style.Rule("world clock", "", w)}
	for _, r := range rows {
		bg, bold := col(nil), false
		nc := col(style.Fg)
		if r.Local {
			bg, bold, nc = style.Sel, true, style.Blue
		}
		t := func(s string, c col, b bool) string { return style.Text(s, c, bg, b) }
		name := style.Fit(t(r.Name, nc, bold), nameW)
		var line string
		if r.Unknown {
			line = name + t(" unknown zone", style.Dim, false)
		} else {
			line = name + t(" "+r.Time, style.Fg, bold)
			if diffW > 0 {
				line += t(fmt.Sprintf(" %*s", diffW, r.Diff), style.Muted, false)
			}
			if dayW > 0 {
				line += t(" "+r.Day, style.Yellow, false)
			}
		}
		if r.Local {
			line += t(strings.Repeat(" ", max(0, w-lipgloss.Width(line))), style.Fg, false)
		}
		lines = append(lines, style.Fit(line, w))
	}
	return lines
}

func (m *Model) render(termW, termH int) string {
	bw, bh := termW, termH
	if bh < 6 || bw < 24 {
		return "terminal too small"
	}
	iw := bw - 4
	avail := bh - 4 // lines above the blank row and the help row
	first := ymd(m.sel.Year(), m.sel.Month(), 1)

	// Left column: the month and the selected day below it.
	var main []string
	for _, l := range m.monthBlock(first) {
		main = append(main, style.Fit(l, colW))
	}
	main = append(main, style.Fit("", colW))
	for _, l := range m.selected(colW) {
		main = append(main, style.Fit(l, colW))
	}
	block := main
	const gap = 3
	nclk := len(m.clocks) + 1
	switch {
	case iw >= colW+gap+30:
		panel := m.clockPanel(min(iw-colW-gap, 40), max(1, avail-1))
		block = nil
		for i := 0; i < max(len(main), len(panel)); i++ {
			l, r := strings.Repeat(" ", colW), ""
			if i < len(main) {
				l = main[i]
			}
			if i < len(panel) {
				r = panel[i]
			}
			block = append(block, l+strings.Repeat(" ", gap)+r)
		}
	case avail >= len(main)+1+1+nclk && iw >= 30:
		block = append(append(main, ""), m.clockPanel(min(iw, colW), nclk)...)
	}
	bwid := 0
	for _, l := range block {
		bwid = max(bwid, lipgloss.Width(l))
	}
	left := strings.Repeat(" ", max(0, (iw-bwid)/2))
	var lines []string
	for i := 0; i < max(0, (avail-len(block))/2); i++ {
		lines = append(lines, "")
	}
	for _, l := range block {
		lines = append(lines, left+l)
	}
	for len(lines) < avail {
		lines = append(lines, "")
	}
	lines = lines[:avail]
	help := style.Help("n/p", "month", "N/P", "year", "t", "today", "q", "quit")
	if iw >= 52 {
		help = style.Help("h/j/k/l", "day", "n/p", "month", "N/P", "year", "t", "today", "q", "quit")
	}
	lines = append(lines, "", help)
	box := style.Box(lines, bw, bh)
	return lipgloss.Place(termW, termH, lipgloss.Center, lipgloss.Center, box)
}

// selected is the two-line description of the selected day.
func (m *Model) selected(w int) []string {
	d := m.sel
	_, wk := d.ISOWeek()
	sep := style.Text(" "+style.Dot+" ", style.Dim, nil, false)
	l1 := style.Text(d.Format("Monday 2 January 2006"), style.Fg, nil, true)
	l2 := style.Text(fmt.Sprintf("week %d", wk), style.Muted, nil, false) + sep +
		style.Text(fmt.Sprintf("day %d", d.YearDay()), style.Muted, nil, false) + sep +
		style.Text(distance(m.today, d), style.Muted, nil, false)
	return []string{style.Fit(l1, w), style.Fit(l2, w)}
}

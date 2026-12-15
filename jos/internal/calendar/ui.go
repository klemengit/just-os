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
	now   func() time.Time
	today time.Time
	sel   time.Time
	w, h  int

	t0         time.Time
	FirstFrame time.Duration
}

// New starts on today. now is the clock; tests and --demo pass a fixed one.
func New(now func() time.Time, t0 time.Time) *Model {
	td := civil(now())
	return &Model{now: now, today: td, sel: td, t0: t0, w: 72, h: 22}
}

func (m *Model) Init() tea.Cmd { return tick() }

func tick() tea.Cmd {
	return tea.Tick(30*time.Second, func(t time.Time) tea.Msg { return tickMsg(t) })
}

func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
	case tickMsg:
		// Keeps "today" right when the popup stays open past midnight.
		// The selected day stays where the user put it.
		m.today = civil(m.now())
		return m, tick()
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
		m.today = civil(m.now())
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

// day draws one day cell. big cells are 4 wide (" 15 "), small ones 2 (+1 gap by the caller).
func (m *Model) day(d time.Time, month time.Month, big bool) string {
	s := fmt.Sprintf("%2d", d.Day())
	if big {
		s = " " + s + " "
	}
	wk := d.Weekday() == time.Saturday || d.Weekday() == time.Sunday
	fg, bg, bold := col(style.Fg), col(nil), false
	switch {
	case d.Month() != month:
		fg = style.Dim
	case wk:
		fg = style.Muted
	}
	if d.Equal(m.sel) && d.Month() == month {
		bg, bold = style.Sel, true
		if fg == col(style.Muted) {
			fg = style.Fg
		}
	}
	if d.Equal(m.today) && d.Month() == month {
		fg, bg, bold = onAccent(), style.Blue, true
	}
	return style.Text(s, fg, bg, bold)
}

var dayNames = [7]string{"Mo", "Tu", "We", "Th", "Fr", "Sa", "Su"}

// monthBlock draws one month: title, day names and the weeks, every line
// the same width (32 cells when big, 23 when small). It has 8 lines.
func (m *Model) monthBlock(first time.Time, big bool) []string {
	y, mo := first.Year(), first.Month()
	cw, wkw := 3, 3
	if big {
		cw, wkw = 4, 4
	}
	width := wkw + 7*cw - 1
	if big {
		width = wkw + 7*cw
	}
	title := fmt.Sprintf("%s %d", mo, y)
	tc, bold := col(style.Muted), false
	if big {
		tc, bold = style.Fg, true
	}
	lines := []string{style.Fit(style.Text(title, tc, nil, bold), width)}

	hdr := style.Text(fmt.Sprintf("%-*s", wkw, "Wk"), style.Dim, nil, false)
	for i, n := range dayNames {
		c := col(style.Muted)
		if i < 5 {
			c = style.Fg
		}
		if big {
			hdr += style.Text(" "+n+" ", c, nil, false)
		} else {
			hdr += style.Text(n, c, nil, false)
			if i < 6 {
				hdr += " "
			}
		}
	}
	lines = append(lines, style.Fit(hdr, width))

	weeks := monthGrid(y, mo)
	for r := 0; r < 6; r++ {
		if r >= len(weeks) {
			lines = append(lines, strings.Repeat(" ", width))
			continue
		}
		wk := weeks[r]
		row := style.Text(fmt.Sprintf("%-*d", wkw, wk.Num), style.Dim, nil, false)
		for i, d := range wk.Days {
			row += m.day(d, mo, big)
			if !big && i < 6 {
				row += " "
			}
		}
		lines = append(lines, style.Fit(row, width))
	}
	return lines
}

func (m *Model) render(termW, termH int) string {
	bw, bh := termW, termH
	if bh < 6 || bw < 24 {
		return "terminal too small"
	}
	iw := bw - 4
	avail := bh - 4 // lines above the status and help rows
	first := ymd(m.sel.Year(), m.sel.Month(), 1)

	// Left column: the main month and the selected day below it.
	const colW, smallW, gap = 34, 23, 3
	pad := func(l string) string { return style.Fit(l, colW) }
	var main []string
	for _, l := range m.monthBlock(first, true) {
		main = append(main, pad(l))
	}
	main = append(main, pad(""))
	for _, l := range m.selected(colW) {
		main = append(main, pad(l))
	}
	block := main
	// Previous and next month beside it, when width and height allow.
	if iw >= colW+gap+smallW && avail >= 17 {
		prev := m.monthBlock(addMonths(first, -1), false)
		next := m.monthBlock(addMonths(first, 1), false)
		side := append(append(prev, strings.Repeat(" ", smallW)), next...)
		block = nil
		for i := range side {
			l := strings.Repeat(" ", colW)
			if i < len(main) {
				l = main[i]
			}
			block = append(block, l+strings.Repeat(" ", gap)+side[i])
		}
	}
	bwid := 0
	for _, l := range block {
		bwid = max(bwid, lipgloss.Width(l))
	}
	left := strings.Repeat(" ", max(0, (iw-bwid)/2))
	var lines []string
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

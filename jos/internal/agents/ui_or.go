package agents

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/just-os/jos/internal/style"
)

const keyPath = "~/.config/just-os/openrouter_key"

// typed adds pasted or typed text to the key field. Line breaks are dropped.
func (m *Model) typed(s string) {
	s = strings.NewReplacer("\n", "", "\r", "").Replace(s)
	m.field = append(m.field, []rune(s)...)
}

func (m *Model) clearField() {
	for i := range m.field {
		m.field[i] = 0
	}
	m.field = nil
}

// orKey handles keys while the OpenRouter key prompt is open.
func (m *Model) orKey(s string) (tea.Model, tea.Cmd) {
	if s == "ctrl+c" {
		m.clearField()
		return m, tea.Quit
	}
	switch m.mode {
	case modeCheck:
		// waiting for the answer; it takes at most 10 s
	case modeChoice:
		switch s {
		case "r":
			m.mode, m.field = modeEntry, nil
		case "d", "x":
			m.mode = modeConfirm
		default:
			m.mode = modeNone
		}
	case modeConfirm:
		if s == "y" {
			or := m.or
			m.mode = modeCheck
			return m, tea.Batch(m.spinCmd(), func() tea.Msg {
				return orDoneMsg{"OpenRouter key removed", or.Remove()}
			})
		}
		m.mode = modeNone
	case modeEntry:
		switch s {
		case "esc":
			m.clearField()
			m.mode = modeNone
		case "enter":
			k := strings.TrimSpace(string(m.field))
			m.clearField()
			if k == "" {
				m.mode = modeNone
				return m, nil
			}
			m.mode = modeCheck
			or := m.or
			return m, tea.Batch(m.spinCmd(), func() tea.Msg {
				return orDoneMsg{"OpenRouter key saved", or.Save(k)}
			})
		case "backspace":
			if n := len(m.field); n > 0 {
				m.field[n-1] = 0
				m.field = m.field[:n-1]
			}
		case "ctrl+u":
			m.clearField()
		default:
			// a key press carries printable text only in its own message
		}
	}
	return m, nil
}

// keyPress feeds printable key text to the field (see Update).
func (m *Model) keyText(k tea.KeyPressMsg) {
	if m.mode == modeEntry && k.Text != "" && (k.Mod == 0 || k.Mod == tea.ModShift) {
		m.typed(k.Text)
	}
}

// promptLines are the status and help rows while a prompt is open.
func (m *Model) promptLines(iw int) (string, string) {
	muted := func(s string) string { return style.Text(s, style.Muted, nil, false) }
	switch m.mode {
	case modeEntry:
		label := "OpenRouter management key: "
		if m.orSrc == SrcAPIEnv {
			label = "New OpenRouter key (replaces the one in api.env): "
		}
		n := max(0, min(len(m.field), iw-lipgloss.Width(label)-2))
		return style.Text(label, style.Fg, nil, false) + style.Text(strings.Repeat(style.Bullet, n), style.Fg, nil, false) +
				style.Text(style.Cursor, style.Blue, nil, false),
			style.Help(style.Enter, "save", "esc", "cancel")
	case modeCheck:
		return muted(style.Spinner(m.spin) + " working..."), ""
	case modeChoice:
		return style.Text("OpenRouter key saved in "+keyPath, style.Fg, nil, false),
			style.Help("r", "replace", "d", "remove", "esc", "back")
	case modeConfirm:
		return style.Text("Remove the saved OpenRouter key?", style.Yellow, nil, false),
			style.Help("y", "remove", "any other key", "cancel")
	}
	return "", ""
}

// orBlock draws the OpenRouter lines; none without a key.
func (m *Model) orBlock(iw int) []string {
	if m.or == nil || m.orSrc == SrcNone {
		return nil
	}
	t := func(s string, c col, bold bool) string { return style.Text(s, c, nil, bold) }
	c := m.orCredit
	note := ""
	if m.orGot && m.orErr == nil && (c.HasToday || c.HasDays) {
		note = "UTC days"
		if c.HasDays {
			note += "; 7d and 30d end yesterday"
		}
	}
	head := t("    OpenRouter", style.Fg, true)
	if note != "" && lipgloss.Width(head)+2+len(note) <= iw {
		head += strings.Repeat(" ", iw-lipgloss.Width(head)-len(note)) + t(note, style.Muted, false)
	}
	lines := []string{style.Fit(head, iw)}
	row := func(label, rest string) {
		lines = append(lines, style.Fit("   "+t(fmt.Sprintf("%-6s", label), style.Muted, false)+"  "+rest, iw))
	}
	switch {
	case !m.orGot:
		row("", t(style.Spinner(m.spin)+" loading...", style.Muted, false))
		return lines
	case m.orErr != nil:
		row("", t(cleanText(describeOR(m.orErr), iw-10), style.Red, false))
		return lines
	}
	lc := style.Fg
	switch {
	case c.Left <= 0:
		lc = style.Red
	case c.Left < 1:
		lc = style.Yellow
	}
	s := t(money(c.Left), lc, true) + t(" left", style.Muted, false)
	if c.Bought > 0 {
		s += t("  ("+money(c.Bought)+" bought, "+money(c.Used)+" used)", style.Muted, false)
	}
	row("credit", s)
	var sp []string
	if c.HasToday {
		sp = append(sp, "today "+money(c.Today))
	}
	if c.HasDays {
		sp = append(sp, "7d "+money(c.Week), "30d "+money(c.Month))
	}
	if len(sp) > 0 {
		row("spent", t(strings.Join(sp, "  "+style.Dot+"  "), style.Fg, false))
	}
	if len(c.Top) > 0 {
		var tp []string
		used := 0
		for _, mc := range c.Top {
			e := cleanText(mc.Name, 32) + " " + money(mc.Cost)
			sep := 0
			if len(tp) > 0 {
				sep = 5
			}
			if used+sep+lipgloss.Width(e) > iw-12 {
				break // show whole entries only
			}
			used += sep + lipgloss.Width(e)
			tp = append(tp, e)
		}
		if len(tp) == 0 {
			return lines
		}
		row("top 7d", t(strings.Join(tp, "  "+style.Dot+"  "), style.Muted, false))
	}
	return lines
}

package wifi

import (
	"context"
	"errors"
	"fmt"

	tea "charm.land/bubbletea/v2"
	"github.com/just-os/jos/internal/style"
)

// "Find your institution": a picker in the 802.1X form (ctrl+f).

type findStep int

const (
	findLoad     findStep = iota // downloading the directory
	findPick                     // search and choose an institution
	findProfiles                 // choose one of several profiles
	findFetch                    // downloading the profile
)

type findState struct {
	step     findStep
	query    string
	matches  []int
	cur, off int
	inst     Institution
	pcur     int
	err      string
	gen      int
}

type (
	dirMsg struct {
		gen  int
		list []Institution
		err  error
	}
	profMsg struct {
		gen  int
		fill filled
		err  error
	}
)

// filled is what a profile puts into the form.
type filled struct {
	EapConfig
	CAFile string // saved file, empty when the profile has no CA
	Name   string
}

func (m *Model) finder() Finder {
	if m.fin != nil {
		return m.fin
	}
	return NewEduroam()
}

func (m *Model) caDir() (string, error) {
	if d, ok := m.be.(caDirer); ok {
		return d.CADir(), nil
	}
	return defaultCADir()
}

func (m *Model) stopFind() {
	if m.findCancel != nil {
		m.findCancel()
		m.findCancel = nil
	}
	m.find = nil
}

func (m *Model) openFind() tea.Cmd {
	m.stopFind()
	m.findGen++
	m.find = &findState{gen: m.findGen, step: findPick}
	m.mode = modeFind
	if m.dir != nil {
		m.refilter()
		return nil
	}
	m.find.step = findLoad
	ctx, cancel := context.WithCancel(context.Background())
	m.findCancel = cancel
	fin, gen := m.finder(), m.findGen
	return tea.Batch(m.tickCmd(), func() tea.Msg {
		l, err := fin.Directory(ctx)
		return dirMsg{gen, l, err}
	})
}

func (m *Model) refilter() {
	f := m.find
	f.matches = Search(m.dir, f.query)
	f.cur, f.off = 0, 0
}

func (m *Model) findMsg(msg tea.Msg) tea.Cmd {
	f := m.find
	switch msg := msg.(type) {
	case dirMsg:
		if f == nil || msg.gen != f.gen {
			return nil
		}
		if msg.err != nil {
			m.backToForm(stErr, "%v", msg.err)
			return nil
		}
		m.dir = msg.list
		f.step = findPick
		m.refilter()
	case profMsg:
		if f == nil || msg.gen != f.gen {
			return nil
		}
		if msg.err != nil {
			f.err = msg.err.Error()
			f.step = findPick
			if len(f.inst.Profiles) > 1 {
				f.step = findProfiles
			}
			return nil
		}
		m.ent.fill(msg.fill)
		m.backToForm(stOK, "%s", fillNote(msg.fill))
	}
	return nil
}

func fillNote(r filled) string {
	s := "Filled in from " + r.Name + ". Add your username and password."
	if r.CAFile == "" {
		s = "Filled in from " + r.Name + ", but it has no certificate. Add your username and password."
	}
	return s
}

// backToForm closes the picker; the message stays visible under the form.
func (m *Model) backToForm(k statusKind, f string, a ...any) {
	m.stopFind()
	m.mode = modeEnterprise
	m.setStatus(k, f, a...)
}

func (m *Model) keyFind(k tea.KeyPressMsg, s string) (tea.Model, tea.Cmd) {
	f := m.find
	if f == nil {
		m.mode = modeEnterprise
		return m, nil
	}
	n := len(f.matches)
	if f.step == findProfiles {
		n = len(f.inst.Profiles)
	}
	cur := &f.cur
	if f.step == findProfiles {
		cur = &f.pcur
	}
	switch s {
	case "esc":
		m.backToForm(stInfo, "")
		return m, nil
	case "down", "ctrl+n":
		if *cur < n-1 {
			*cur++
		}
	case "up", "ctrl+p":
		if *cur > 0 {
			*cur--
		}
	case "pgdown":
		*cur = min(max(0, n-1), *cur+7)
	case "pgup":
		*cur = max(0, *cur-7)
	case "enter":
		switch f.step {
		case findPick:
			if len(f.matches) == 0 {
				break
			}
			f.inst = m.dir[f.matches[f.cur]]
			f.err = ""
			switch len(f.inst.Profiles) {
			case 0:
				f.err = "This institution has no profile."
			case 1:
				return m, m.fetchProfile(f.inst.Profiles[0])
			default:
				f.step, f.pcur = findProfiles, 0
			}
		case findProfiles:
			return m, m.fetchProfile(f.inst.Profiles[f.pcur])
		}
	case "backspace", "ctrl+u", "ctrl+f":
		if f.step != findPick {
			break
		}
		switch s {
		case "backspace":
			if r := []rune(f.query); len(r) > 0 {
				f.query = string(r[:len(r)-1])
			}
		case "ctrl+u":
			f.query = ""
		}
		f.err = ""
		m.refilter()
	default:
		if t := k.Key().Text; t != "" && f.step == findPick {
			f.query += t
			f.err = ""
			m.refilter()
		}
	}
	return m, nil
}

func (m *Model) fetchProfile(p IdProfile) tea.Cmd {
	f := m.find
	if err := p.usable(); err != nil {
		f.err = err.Error()
		return nil
	}
	f.err, f.step = "", findFetch
	ctx, cancel := context.WithCancel(context.Background())
	m.findCancel = cancel
	fin, gen, inst := m.finder(), f.gen, f.inst
	name := inst.Name
	if len(inst.Profiles) > 1 && p.Name != "" {
		name += " " + p.Name
	}
	dir, derr := m.caDir()
	return tea.Batch(m.tickCmd(), func() tea.Msg {
		cfg, err := fin.Profile(ctx, p)
		if err != nil {
			return profMsg{gen: gen, err: err}
		}
		r := filled{EapConfig: cfg, Name: inst.Name}
		if len(cfg.CAs) > 0 {
			if derr != nil {
				return profMsg{gen: gen, err: errors.New("Cannot save the certificate: " + derr.Error())}
			}
			path, err := saveCAs(dir, name, cfg.CAs)
			if err != nil {
				return profMsg{gen: gen, err: err}
			}
			r.CAFile = tilde(path)
		}
		return profMsg{gen: gen, fill: r}
	})
}

func (m *Model) busy() bool {
	return m.find != nil && (m.find.step == findLoad || m.find.step == findFetch)
}

// lines draws the picker in at most space lines.
func (m *Model) findLines(w, space int) []string {
	f := m.find
	const ind = "     "
	var out []string
	label := "Institution "
	var tail string
	switch f.step {
	case findProfiles, findFetch:
		out = append(out, style.Fit(ind+style.Text(label, style.Muted, nil, false)+style.Text(f.inst.Name, style.Fg, nil, true), w))
	default:
		l := ind + style.Text(label, style.Muted, nil, false) + style.Text(f.query, style.Fg, nil, false) +
			style.Text(style.Cursor, style.Blue, nil, false)
		if f.step == findPick {
			tail = fmt.Sprintf("%d/%d", len(f.matches), len(m.dir))
			if f.query == "" {
				l += style.Text("type part of the name, any language", style.Dim, nil, false)
			}
		}
		out = append(out, style.Fit(l, w-len(tail)-1)+" "+style.Text(tail, style.Dim, nil, false))
	}
	if f.err != "" {
		out = append(out, style.Fit(ind+style.Text(f.err, style.Red, nil, false), w))
	}
	rows := min(8, max(1, space-len(out)))
	spin := func(s string) string { return ind + style.Text(style.Spinner(m.spin)+" "+s, style.Yellow, nil, false) }
	row := func(on bool, name, extra string) string {
		mark, col := "  ", style.Fg
		if on {
			mark, col = style.Text("▌ ", style.Blue, nil, false), style.Fg
		}
		return style.Fit(ind+mark+style.Text(name, col, nil, on)+"  "+style.Text(extra, style.Dim, nil, false), w)
	}
	window := func(cur, n int) (int, int) {
		if cur < f.off {
			f.off = cur
		}
		if cur >= f.off+rows {
			f.off = cur - rows + 1
		}
		f.off = max(0, min(f.off, max(0, n-rows)))
		return f.off, min(n, f.off+rows)
	}
	switch f.step {
	case findLoad:
		out = append(out, spin("downloading the list of institutions…"))
	case findFetch:
		out = append(out, spin("downloading the settings…"))
	case findPick:
		if len(f.matches) == 0 {
			out = append(out, ind+style.Text("no institution matches", style.Muted, nil, false))
		}
		a, b := window(f.cur, len(f.matches))
		for i := a; i < b; i++ {
			in := m.dir[f.matches[i]]
			out = append(out, row(i == f.cur, in.Name, in.Country))
		}
	case findProfiles:
		a, b := window(f.pcur, len(f.inst.Profiles))
		for i := a; i < b; i++ {
			p := f.inst.Profiles[i]
			name, extra := p.Name, ""
			if name == "" {
				name = fmt.Sprintf("Profile %d", i+1)
			}
			if p.usable() != nil {
				extra = "not supported"
			}
			out = append(out, row(i == f.pcur, name, extra))
		}
	}
	if len(out) > space {
		out = out[:max(1, space)]
	}
	return out
}

func findHelp() string {
	return style.Help("↑/↓", "move", style.Enter, "pick", "^u", "clear", "esc", "cancel")
}

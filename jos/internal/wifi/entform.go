package wifi

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/just-os/jos/internal/style"
)

// The fields of the 802.1X form, in order.
const (
	entUser = iota
	entPassword
	entMethod
	entCA
	entServer
	entAnon
	entFields
)

var entLabels = [entFields]string{"Username", "Password", "Method", "CA file", "Server", "Outer name"}

var entHints = [entFields]string{
	entUser:   "often with @domain",
	entCA:     "optional, ~/path/ca.pem",
	entServer: "optional, name in its certificate",
	entAnon:   "optional, sent unencrypted instead of the username",
}

// entForm is the login form of an 802.1X network. It is kept after a failed
// login, so one wrong field does not mean typing everything again.
type entForm struct {
	ssid     string
	text     [entFields]string
	method   int
	cur      int
	show     bool
	err      string
	warned   bool   // the next Enter connects without checking the server
	userHint string // how user names look at the institution found, user@suffix
}

func (f *entForm) login() Creds {
	t := func(i int) string { return strings.TrimSpace(f.text[i]) }
	return Creds{Password: f.text[entPassword], Ent: &Enterprise{
		Identity: t(entUser), Anonymous: t(entAnon), Method: f.method, CAFile: t(entCA), Domain: t(entServer)}}
}

// check returns what is wrong with the form and moves to that field.
func (f *entForm) check() string {
	c := f.login()
	switch {
	case c.Ent.Identity == "":
		f.cur = entUser
		return "username needed"
	case f.ssid == "eduroam" && !strings.Contains(c.Ent.Identity, "@"):
		f.cur = entUser
		return "eduroam needs name@domain"
	case c.Password == "":
		f.cur = entPassword
		return "password needed"
	}
	if c.Ent.CAFile != "" {
		if _, err := caPath(c.Ent.CAFile); err != nil {
			f.cur = entCA
			return strings.TrimPrefix(err.Error(), "CA file: ")
		}
	}
	return ""
}

func (f *entForm) edited() { f.err, f.warned = "", false }

func (f *entForm) paste(s string) {
	if f.cur != entMethod {
		f.text[f.cur] += strings.TrimSpace(s)
		f.edited()
	}
}

func (m *Model) keyEnterprise(k tea.KeyPressMsg, s string) (tea.Model, tea.Cmd) {
	f := m.ent
	switch s {
	case "esc":
		m.mode = modeList
	case "tab", "down":
		f.cur, f.err = (f.cur+1)%entFields, ""
	case "shift+tab", "up":
		f.cur, f.err = (f.cur+entFields-1)%entFields, ""
	case "ctrl+s":
		f.show = !f.show
	case "ctrl+f":
		return m, m.openFind()
	case "enter":
		n, ok := m.selected()
		if !ok {
			m.mode = modeList
			break
		}
		if f.err = f.check(); f.err != "" {
			f.warned = false
			break
		}
		c := f.login()
		if !c.Ent.Verified() && !f.warned {
			f.warned = true
			break
		}
		m.mode = modeList
		return m, m.connect(n, c)
	default:
		if f.cur == entMethod {
			switch s {
			case "left":
				f.method = (f.method + len(entMethods) - 1) % len(entMethods)
				f.edited()
			case "right", "space":
				f.method = (f.method + 1) % len(entMethods)
				f.edited()
			}
			break
		}
		switch s {
		case "backspace":
			if r := []rune(f.text[f.cur]); len(r) > 0 {
				f.text[f.cur] = string(r[:len(r)-1])
				f.edited()
			}
		case "ctrl+u":
			f.text[f.cur] = ""
			f.edited()
		default:
			if t := k.Key().Text; t != "" {
				f.text[f.cur] += t
				f.edited()
			}
		}
	}
	return m, nil
}

func (f *entForm) lines(w int) []string {
	const pad = 5 + 11 // indent and label
	var out []string
	for i := range entFields {
		on := i == f.cur
		col := style.Muted
		if on {
			col = style.Fg
		}
		l := "     " + style.Text(entLabels[i]+strings.Repeat(" ", 11-len(entLabels[i])), col, nil, false)

		val := f.text[i]
		switch {
		case i == entMethod:
			val = entMethods[f.method].label
			if on {
				val = "‹ " + val + " ›"
			}
		case i == entPassword && !f.show:
			val = strings.Repeat("•", len([]rune(val)))
		}
		errW := 0
		if on && f.err != "" {
			errW = lipgloss.Width(f.err) + 2
		}
		// keep the end in view, that is where the typing happens
		if over := lipgloss.Width(val) - max(1, w-pad-1-errW); over > 0 {
			val = ansi.TruncateLeft(val, over+1, "…")
		}
		l += style.Text(val, style.Fg, nil, false)
		if on && i != entMethod {
			l += style.Text("▏", style.Blue, nil, false)
		}
		if val == "" && entHints[i] != "" && errW == 0 {
			hint := entHints[i]
			if i == entUser && f.userHint != "" {
				hint = f.userHint
			}
			l += style.Text(hint, style.Dim, nil, false)
		}
		if errW > 0 {
			l += "  " + style.Text(f.err, style.Red, nil, false)
		}
		out = append(out, style.Fit(l, w))
	}
	return out
}

// fill puts the settings of an institution into the form. The username and
// the password stay for the user.
func (f *entForm) fill(r filled) {
	f.method = r.Method
	f.text[entServer] = r.Domain
	if r.Anonymous != "" {
		f.text[entAnon] = r.Anonymous
	}
	if r.CAFile != "" {
		f.text[entCA] = r.CAFile
	}
	f.userHint = r.UserHint
	f.edited()
}

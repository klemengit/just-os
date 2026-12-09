// Package style holds the look shared by all jos subcommands:
// the Tokyo Night colours (Tokyo Night Day in the light theme), the box and the key-help line.
package style

import (
	"image/color"
	"os"
	"path/filepath"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

var (
	Fg      = lipgloss.Color("#c0caf5")
	Muted   = lipgloss.Color("#565f89")
	Dim     = lipgloss.Color("#3b4261")
	Sel     = lipgloss.Color("#292e42")
	Blue    = lipgloss.Color("#7aa2f7")
	Cyan    = lipgloss.Color("#7dcfff")
	Green   = lipgloss.Color("#9ece6a")
	Yellow  = lipgloss.Color("#e0af68")
	Red     = lipgloss.Color("#f7768e")
	Magenta = lipgloss.Color("#bb9af7")
)

// The theme is read once at start: popups are short-lived, so they do not follow a switch.
func init() {
	if Theme() == "light" {
		Fg = lipgloss.Color("#3760bf")
		Muted = lipgloss.Color("#68709a") // darker than Day's comment colour, for projectors
		Dim = lipgloss.Color("#8990b3")
		Sel = lipgloss.Color("#c4c8da")
		Blue = lipgloss.Color("#2e7de9")
		Cyan = lipgloss.Color("#007197")
		Green = lipgloss.Color("#587539")
		Yellow = lipgloss.Color("#8c6c3e")
		Red = lipgloss.Color("#c64343")
		Magenta = lipgloss.Color("#9854f1")
	}
}

// Theme returns "light" or "dark", from the link that jos-theme sets.
func Theme() string {
	dir := os.Getenv("XDG_STATE_HOME")
	if dir == "" {
		home, _ := os.UserHomeDir()
		dir = filepath.Join(home, ".local", "state")
	}
	if t, err := os.Readlink(filepath.Join(dir, "just-os", "theme")); err == nil && filepath.Base(t) == "light" {
		return "light"
	}
	return "dark"
}

// Text renders s in colour c on an optional background.
func Text(s string, c color.Color, bg color.Color, bold bool) string {
	st := lipgloss.NewStyle().Foreground(c).Bold(bold)
	if bg != nil {
		st = st.Background(bg)
	}
	return st.Render(s)
}

// Fit pads or truncates a styled line to exactly w cells.
func Fit(s string, w int) string {
	if w < 0 {
		w = 0
	}
	if lipgloss.Width(s) > w {
		return ansi.Truncate(s, w, Ellipsis)
	}
	return s + strings.Repeat(" ", w-lipgloss.Width(s))
}

// Box lays out lines in a w x h block with one blank row and two blank columns of padding.
// Missing lines are blank, extra lines are cut.
func Box(lines []string, w, h int) string {
	// No border of its own: the window manager already frames the popup.
	// The frame cells stay as blank padding so layouts keep their geometry.
	if w < 4 {
		w = 4
	}
	in := w - 4
	blank := strings.Repeat(" ", w)
	var out []string
	out = append(out, blank)
	for i := 0; i < h-2; i++ {
		l := ""
		if i < len(lines) {
			l = lines[i]
		}
		out = append(out, "  "+Fit(l, in)+"  ")
	}
	out = append(out, blank)
	return strings.Join(out, "\n")
}

// Help renders a one-line key help from key/description pairs.
func Help(pairs ...string) string {
	var parts []string
	for i := 0; i+1 < len(pairs); i += 2 {
		parts = append(parts, Text(pairs[i], Fg, nil, false)+" "+Text(pairs[i+1], Muted, nil, false))
	}
	return strings.Join(parts, "  ")
}

// Rule draws a labelled horizontal rule of w cells.
func Rule(label, right string, w int) string {
	l := Text("─ ", Dim, nil, false) + Text(label, Muted, nil, false) + Text(" ", Dim, nil, false)
	r := ""
	if right != "" {
		r = Text(" ", Dim, nil, false) + Text(right, Muted, nil, false) + Text(" ─", Dim, nil, false)
	}
	fill := w - lipgloss.Width(l) - lipgloss.Width(r)
	if fill < 0 {
		fill = 0
	}
	return l + Text(strings.Repeat("─", fill), Dim, nil, false) + r
}

// Console is true on the Linux console (TERM=linux, e.g. the install USB),
// whose font cannot draw many symbols; G then picks the plain stand-in.
var Console = os.Getenv("TERM") == "linux"

// G returns uni in a normal terminal and ascii on the Linux console.
func G(uni, ascii string) string {
	if Console {
		return ascii
	}
	return uni
}

// Symbols with a stand-in for the Linux console.
var (
	Check    = G("✓", "+")
	Cross    = G("✗", "x")
	Enter    = G("⏎", "enter")
	Cursor   = G("▏", "_")
	Bullet   = G("•", "*")
	Dot      = G("·", ".")
	UpDown   = G("↑/↓", "up/down")
	Ellipsis = G("…", "~")
)

var spin = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

// Spinner returns frame i of a braille spinner (| / - \ on the Linux console).
func Spinner(i int) string {
	if Console {
		return [...]string{"|", "/", "-", "\\"}[i%4]
	}
	return spin[i%len(spin)]
}

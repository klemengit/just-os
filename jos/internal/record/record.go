// Package record is `jos record`: the options popup shown before a screen
// recording starts. It saves the choices and hands over to bin/jos-record.
package record

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/just-os/jos/internal/style"
)

// Options are the remembered choices. The state file is plain KEY=value lines,
// so bin/jos-record can read it with the shell's "." command.
type Options struct {
	What      string // "region", "screen" or "audio"
	Desktop   bool
	Mic       bool
	Webcam    string // "off", "small", "medium" or "large"
	Countdown bool
	Cursor    bool
}

// Defaults is what the first run starts with.
func Defaults() Options {
	return Options{What: "region", Desktop: true, Webcam: "off", Cursor: true}
}

// StatePath is the file the choices are saved in.
func StatePath() string {
	dir := os.Getenv("XDG_STATE_HOME")
	if dir == "" {
		home, _ := os.UserHomeDir()
		dir = filepath.Join(home, ".local", "state")
	}
	return filepath.Join(dir, "just-os", "record")
}

func onoff(b bool) string {
	if b {
		return "1"
	}
	return "0"
}

// Load reads the state file; unknown or missing values keep their default.
func Load(path string) Options {
	o := Defaults()
	b, err := os.ReadFile(path)
	if err != nil {
		return o
	}
	for _, l := range strings.Split(string(b), "\n") {
		k, v, ok := strings.Cut(strings.TrimSpace(l), "=")
		if !ok {
			continue
		}
		switch k {
		case "what":
			if slices.Contains(whats, v) {
				o.What = v
			}
		case "desktop":
			o.Desktop = v == "1"
		case "mic":
			o.Mic = v == "1"
		case "webcam":
			if slices.Contains(sizes, v) {
				o.Webcam = v
			}
		case "countdown":
			o.Countdown = v == "1"
		case "cursor":
			o.Cursor = v == "1"
		}
	}
	return o
}

// Save writes the state file.
func Save(path string, o Options) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	s := fmt.Sprintf("what=%s\ndesktop=%s\nmic=%s\nwebcam=%s\ncountdown=%s\ncursor=%s\n",
		o.What, onoff(o.Desktop), onoff(o.Mic), o.Webcam, onoff(o.Countdown), onoff(o.Cursor))
	return os.WriteFile(path, []byte(s), 0o644)
}

// Camera returns the name of the first camera, or "" if there is none.
// A camera shows up as several /dev/video nodes; index 0 is the picture one.
func Camera() string {
	nodes, _ := filepath.Glob("/sys/class/video4linux/video*")
	for _, n := range nodes {
		idx, err := os.ReadFile(filepath.Join(n, "index"))
		if err != nil || strings.TrimSpace(string(idx)) != "0" {
			continue
		}
		name, _ := os.ReadFile(filepath.Join(n, "name"))
		return strings.TrimSpace(string(name))
	}
	return ""
}

var (
	whats = []string{"region", "screen", "audio"}
	sizes = []string{"off", "small", "medium", "large"}
)

type row int

const (
	rWhat row = iota
	rDesktop
	rMic
	rWebcam
	rCountdown
	rCursor
	nRows
)

// Model is the Bubble Tea model of the options screen.
type Model struct {
	o      Options
	cur    row
	camera string
	demo   bool
	w, h   int
	t0     time.Time
}

// New builds the model.
func New(o Options, camera string, demo bool, t0 time.Time) *Model {
	if camera == "" {
		o.Webcam = "off"
	}
	return &Model{o: o, camera: camera, demo: demo, w: 72, h: 22, t0: t0}
}

func (m *Model) Init() tea.Cmd { return nil }

func cycle(list []string, cur string, d int) string {
	i := slices.Index(list, cur)
	return list[(i+d+len(list))%len(list)]
}

// change moves the value of the current row one step (d is +1 or -1).
func (m *Model) change(d int) {
	switch m.cur {
	case rWhat:
		m.o.What = cycle(whats, m.o.What, d)
	case rDesktop:
		m.o.Desktop = !m.o.Desktop
	case rMic:
		m.o.Mic = !m.o.Mic
	case rWebcam:
		if m.camera != "" {
			m.o.Webcam = cycle(sizes, m.o.Webcam, d)
		}
	case rCountdown:
		m.o.Countdown = !m.o.Countdown
	case rCursor:
		m.o.Cursor = !m.o.Cursor
	}
}

// start saves the choices and runs jos-record in its own session, so it goes
// on after this popup (and its terminal) is gone.
func (m *Model) start() tea.Cmd {
	if m.demo {
		return tea.Quit
	}
	if err := Save(StatePath(), m.o); err != nil {
		fmt.Fprintln(os.Stderr, "jos record:", err)
		return tea.Quit
	}
	c := exec.Command("jos-record", "go")
	c.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	_ = c.Start()
	return tea.Quit
}

func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
	case tea.KeyPressMsg:
		switch msg.String() {
		case "q", "esc", "ctrl+c":
			return m, tea.Quit
		case "enter":
			return m, m.start()
		case "j", "down", "ctrl+n", "tab":
			m.cur = (m.cur + 1) % nRows
		case "k", "up", "ctrl+p", "shift+tab":
			m.cur = (m.cur + nRows - 1) % nRows
		case "l", "right", "space":
			m.change(1)
		case "h", "left":
			m.change(-1)
		}
	}
	return m, nil
}

func (m *Model) View() tea.View {
	v := tea.NewView(m.render(m.w, m.h))
	v.AltScreen = true
	return v
}

// Render draws the screen into a w x h string (used by View and --once).
func (m *Model) Render(w, h int) string { return m.render(w, h) }

func (m *Model) value(r row) string {
	switch r {
	case rWhat:
		switch m.o.What {
		case "screen":
			return "full screen"
		case "audio":
			return "audio only (mic + system, two tracks)"
		}
		return "area (drag it after Enter)"
	case rDesktop:
		return yes(m.o.Desktop)
	case rMic:
		return yes(m.o.Mic)
	case rWebcam:
		if m.camera == "" {
			return "no camera"
		}
		return m.o.Webcam
	case rCountdown:
		if m.o.Countdown {
			return "3 s"
		}
		return "off"
	}
	return yes(m.o.Cursor)
}

func yes(b bool) string {
	if b {
		return "on"
	}
	return "off"
}

var labels = [nRows]string{"What", "Desktop sound", "Microphone", "Webcam", "Countdown", "Cursor"}

func (m *Model) render(termW, termH int) string {
	if termH < 12 || termW < 36 {
		return "terminal too small"
	}
	lines := []string{style.Text("󰻃", style.Red, nil, true) + "  " + style.Text("Record screen", style.Fg, nil, true), ""}
	for r := row(0); r < nRows; r++ {
		sel := r == m.cur
		mark, lc, vc := "  ", style.Muted, style.Fg
		if sel {
			mark, lc = style.Text("▌ ", style.Blue, nil, false), style.Fg
		}
		val := m.value(r)
		if (r == rWebcam && m.camera == "") || val == "off" {
			vc = style.Muted
		}
		line := mark + style.Text(fmt.Sprintf("%-15s", labels[r]), lc, nil, sel) + style.Text(val, vc, nil, sel)
		lines = append(lines, line)
	}
	lines = append(lines, "", style.Text("Last choices are remembered, Enter repeats them.", style.Muted, nil, false))
	body := termH - 2 - 2
	for len(lines) < body {
		lines = append(lines, "")
	}
	lines = append(lines[:body], style.Help("j/k", "move", "space/h/l", "change", "⏎", "start", "q", "quit"))
	box := style.Box(lines, termW, termH)
	return lipgloss.Place(termW, termH, lipgloss.Center, lipgloss.Center, box)
}

// Run starts `jos record`. It returns the process exit code.
func Run(args []string, t0 time.Time) int {
	demo := os.Getenv("JOS_DEMO") != "" || slices.Contains(args, "--demo")
	once := slices.Contains(args, "--once")
	var m *Model
	if demo {
		o := Defaults()
		o.Mic, o.Webcam = true, "small"
		m = New(o, "Integrated Camera", true, t0)
	} else {
		m = New(Load(StatePath()), Camera(), false, t0)
	}
	if once {
		fmt.Println(m.Render(72, 22))
		return 0
	}
	if _, err := tea.NewProgram(m).Run(); err != nil {
		fmt.Fprintln(os.Stderr, "jos record:", err)
		return 1
	}
	return 0
}

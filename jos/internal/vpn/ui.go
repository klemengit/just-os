package vpn

import (
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/just-os/jos/internal/style"
)

type (
	snapMsg struct {
		st  State
		err error
	}
	tickMsg time.Time
	actMsg  struct {
		text string
		err  error
	}
)

type mode int

const (
	modeView mode = iota
	modeEditPortal
)

// Model is the Bubble Tea model of the VPN screen.
type Model struct {
	be      Backend
	st      State
	loading bool
	mode    mode
	draft   []rune // portal being edited
	pw      []rune // root password being typed; never logged or stored
	pick    int    // index into st.Recent while cycling with tab
	ticks   int
	now     time.Time
	w, h    int
	status  string
	isErr   bool

	// Embedded drops the title row; the parent window shows its own.
	Embedded bool

	t0         time.Time
	FirstFrame time.Duration
}

// New builds the model from an already loaded snapshot so the first frame has data.
func New(be Backend, st State, t0 time.Time) *Model {
	return &Model{be: be, st: st, t0: t0, w: 72, h: 22, now: time.Now()}
}

func (m *Model) Init() tea.Cmd { return m.tickCmd() }

func (m *Model) tickCmd() tea.Cmd {
	return tea.Tick(200*time.Millisecond, func(t time.Time) tea.Msg { return tickMsg(t) })
}

func (m *Model) snapCmd() tea.Cmd {
	if m.loading {
		return nil
	}
	m.loading = true
	be := m.be
	return func() tea.Msg {
		st, err := be.Snapshot()
		return snapMsg{st, err}
	}
}

func (m *Model) act(f func() error, ok string) tea.Cmd {
	return func() tea.Msg { return actMsg{ok, f()} }
}

func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
	case tickMsg:
		m.now = time.Time(msg)
		m.ticks++
		every := 15 // 3 s
		if m.st.Pending() {
			every = 5 // 1 s
		}
		if m.ticks%every == 0 {
			return m, tea.Batch(m.snapCmd(), m.tickCmd())
		}
		return m, m.tickCmd()
	case snapMsg:
		m.loading = false
		if msg.err != nil {
			m.status, m.isErr = msg.err.Error(), true
		} else {
			m.st = msg.st
			if m.st.Phase != PhasePassword {
				m.clearPW()
			}
		}
	case actMsg:
		if msg.err != nil {
			m.status, m.isErr = msg.err.Error(), true
		} else if msg.text != "" {
			m.status, m.isErr = msg.text, false
		}
		return m, m.snapCmd()
	case tea.PasteMsg:
		m.typed(msg.Content)
	case tea.KeyPressMsg:
		return m.key(msg)
	}
	return m, nil
}

func (m *Model) clearPW() {
	for i := range m.pw {
		m.pw[i] = 0
	}
	m.pw = nil
}

// typed appends printable text to the password or the portal being edited.
func (m *Model) typed(s string) {
	s = strings.NewReplacer("\n", "", "\r", "").Replace(s)
	switch {
	case m.st.Phase == PhasePassword:
		m.pw = append(m.pw, []rune(s)...)
	case m.mode == modeEditPortal:
		m.draft = append(m.draft, []rune(s)...)
	}
}

func (m *Model) key(k tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	s := k.String()
	m.status = ""
	switch {
	case m.st.Phase == PhasePassword:
		return m.passwordKey(k, s)
	case m.mode == modeEditPortal:
		return m.editKey(k, s)
	}
	switch s {
	case "q", "esc", "ctrl+c":
		return m, tea.Quit
	case "r":
		return m, m.snapCmd()
	case "e":
		if !m.st.Idle() {
			m.status, m.isErr = "Disconnect first to change the portal", true
			return m, nil
		}
		m.mode, m.draft, m.pick = modeEditPortal, []rune(m.st.Portal), -1
	case "enter", "c":
		if m.st.Idle() {
			p := m.st.Portal
			return m, m.act(func() error { return m.be.Connect(p) }, "Connecting")
		}
		if s == "enter" {
			return m, m.act(m.be.Disconnect, "Disconnecting")
		}
	case "d":
		if !m.st.Idle() {
			return m, m.act(m.be.Disconnect, "Disconnecting")
		}
	}
	return m, nil
}

func (m *Model) passwordKey(k tea.KeyPressMsg, s string) (tea.Model, tea.Cmd) {
	switch s {
	case "esc", "ctrl+c":
		m.clearPW()
		return m, m.act(m.be.Disconnect, "Cancelled")
	case "enter":
		pw := []byte(string(m.pw))
		m.clearPW()
		if len(pw) == 0 {
			return m, nil
		}
		return m, m.act(func() error {
			err := m.be.SendPassword(pw)
			clear(pw)
			return err
		}, "")
	case "backspace":
		if n := len(m.pw); n > 0 {
			m.pw[n-1] = 0
			m.pw = m.pw[:n-1]
		}
	case "ctrl+u":
		m.clearPW()
	default:
		if k.Text != "" && k.Mod == 0 || k.Text != "" && k.Mod == tea.ModShift {
			m.typed(k.Text)
		}
	}
	return m, nil
}

func (m *Model) editKey(k tea.KeyPressMsg, s string) (tea.Model, tea.Cmd) {
	switch s {
	case "esc", "ctrl+c":
		m.mode = modeView
	case "enter":
		p := CleanPortal(string(m.draft))
		m.mode = modeView
		if p == "" || p == m.st.Portal {
			return m, nil
		}
		m.st.Portal = p
		return m, m.act(func() error { return m.be.SetPortal(p) }, "Portal saved")
	case "backspace":
		if n := len(m.draft); n > 0 {
			m.draft = m.draft[:n-1]
		}
	case "ctrl+u":
		m.draft = nil
	case "tab", "down":
		if n := len(m.st.Recent); n > 0 {
			m.pick = (m.pick + 1) % n
			m.draft = []rune(m.st.Recent[m.pick])
		}
	case "shift+tab", "up":
		if n := len(m.st.Recent); n > 0 {
			m.pick = (m.pick - 1 + n) % n
			m.draft = []rune(m.st.Recent[m.pick])
		}
	default:
		if k.Text != "" {
			m.typed(k.Text)
		}
	}
	return m, nil
}

// ---- text helpers ----

// Clock formats a duration as m:ss.
func Clock(d time.Duration) string {
	s := max(0, int(d.Round(time.Second)/time.Second))
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}

// span formats minutes as "3 h 5 min" or "45 min".
func span(min int) string {
	min = max(0, min)
	if h := min / 60; h > 0 {
		if min%60 > 0 {
			return fmt.Sprintf("%d h %d min", h, min%60)
		}
		return fmt.Sprintf("%d h", h)
	}
	return fmt.Sprintf("%d min", min)
}

// until formats a time as "02:38 tomorrow, in 11 h 58 min".
func until(t, now time.Time) string {
	day := ""
	switch {
	case t.YearDay() == now.YearDay() && t.Year() == now.Year():
	case t.YearDay() == now.Add(24*time.Hour).YearDay():
		day = " tomorrow"
	default:
		day = t.Format(" Mon 2 Jan")
	}
	return t.Format("15:04") + day + ", in " + span(int(t.Sub(now).Minutes()))
}

// PendingSince is where the timer starts: the click for a first connect, the
// drop for a reconnect.
func PendingSince(st State) time.Time {
	if st.Phase == PhaseReconnecting || st.Phase == PhaseDisconnecting || st.Started.IsZero() {
		return st.Since
	}
	return st.Started
}

var phaseText = map[string]string{
	PhaseOff:           "Off",
	PhaseFailed:        "Failed",
	PhaseLogin:         "Logging in",
	PhasePassword:      "Waiting for the root password",
	PhaseConnecting:    "Starting the tunnel",
	PhaseWaiting:       "Connected, waiting for the data tunnel (ESP)",
	PhaseReady:         "Connected",
	PhaseReconnecting:  "Link lost, reconnecting",
	PhaseDisconnecting: "Disconnecting",
}

// StatusText is the one-line status: phase, transport, and the timer.
func StatusText(st State, now time.Time) string {
	t := phaseText[st.Phase]
	if t == "" {
		t = st.Phase
	}
	if st.Reader != "" && st.Phase != PhasePassword {
		t = "Waiting for the fingerprint"
	}
	if st.Phase == PhaseReady && st.Transport != "" {
		t += " over " + st.Transport
		if st.Note == "fallback" {
			t += " (fallback)"
		}
	}
	if st.Pending() {
		t += "  " + Clock(now.Sub(PendingSince(st)))
	}
	return t
}

func transportText(st State) string {
	if st.Transport != "HTTPS" {
		if st.Transport == "" {
			return "?"
		}
		return st.Transport
	}
	why := map[string]string{
		"disabled": "ESP disabled",
		"blocked":  "ESP over UDP is blocked",
		"udp":      "UDP could not be set up",
		"fallback": "ESP stopped carrying traffic",
	}[st.Note]
	if why == "" {
		why = "ESP is blocked"
	}
	return "HTTPS (" + why + ")"
}

// ---- view ----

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

func field(label, value string) string {
	return style.Text(fmt.Sprintf("%-14s", label), style.Muted, nil, false) + style.Text(value, style.Fg, nil, false)
}

func (m *Model) render(termW, termH int) string {
	bw, bh := termW, termH
	if bh < 8 || bw < 30 {
		return "terminal too small"
	}
	lines := m.Body(bw-4, bh-4)
	lines = append(lines, m.StatusLine(), m.Help())
	return lipgloss.Place(termW, termH, lipgloss.Center, lipgloss.Center, style.Box(lines, bw, bh))
}

// Capturing reports whether a text field has the focus: the root password or
// the portal being edited. Every key then belongs to this model.
func (m *Model) Capturing() bool {
	return m.st.Phase == PhasePassword || m.mode == modeEditPortal
}

// Body draws the content into exactly h lines of iw cells (no frame, no help).
func (m *Model) Body(iw, h int) []string {
	st := m.st
	now := m.now
	if now.IsZero() {
		now = time.Now()
	}
	var lines []string

	// title
	if !m.Embedded {
		title := style.Text("\U000F099D", style.Blue, nil, true) + "  " + style.Text("VPN", style.Fg, nil, true) +
			style.Text("  GlobalProtect", style.Muted, nil, false)
		right := ""
		if st.External {
			right = style.Text("started by the Omarchy plugin", style.Muted, nil, false)
		}
		gap := max(1, iw-lipgloss.Width(title)-lipgloss.Width(right))
		lines = append(lines, title+strings.Repeat(" ", gap)+right, "")
	} else if st.External {
		lines = append(lines, style.Text("started by the Omarchy plugin", style.Muted, nil, false), "")
	}

	// status
	var icon string
	col := style.Muted
	switch {
	case st.Phase == PhaseReady:
		icon, col = "●", style.Green
	case st.Phase == PhaseFailed:
		icon, col = "✗", style.Red
	case st.Phase == PhasePassword || st.Reader != "":
		icon, col = "!", style.Yellow
	case st.Pending():
		icon, col = style.Spinner(int(now.UnixMilli()/120)), style.Yellow
	default:
		icon = "○"
	}
	lines = append(lines, style.Text(icon, col, nil, true)+"  "+style.Text(StatusText(st, now), colFor(st, col), nil, true)+
		untilSuffix(st), "")

	// portal
	lines = append(lines, m.portalLine(iw))
	if m.mode == modeEditPortal {
		hint := "Enter saves, Esc cancels"
		if len(st.Recent) > 0 {
			hint = "Tab: earlier portals, " + hint
		}
		lines = append(lines, style.Text(fmt.Sprintf("%-14s", ""), style.Muted, nil, false)+style.Text(hint, style.Dim, nil, false))
	}

	// tunnel details, only while something runs
	if !st.Idle() {
		lines = append(lines, "", style.Rule("tunnel", "", iw))
		if st.Address != "" {
			lines = append(lines, field("Address", st.Address))
		}
		if st.Phase == PhaseReady {
			lines = append(lines, field("Transport", transportText(st)))
			if !st.Started.IsZero() && !st.Since.IsZero() {
				lines = append(lines, field("Came up in", Clock(st.Since.Sub(st.Started))))
			}
			if !st.Since.IsZero() {
				lines = append(lines, field("Ready since", st.Since.Format("15:04")))
			}
		}
		if !st.Expires.IsZero() {
			lines = append(lines, field("Session until", until(st.Expires, now)))
		}
		if st.IdleMinutes > 0 {
			lines = append(lines, field("Idle timeout", span(st.IdleMinutes)))
		}
	}

	// password, fingerprint, warning
	lines = append(lines, "")
	switch {
	case st.Phase == PhasePassword:
		prompt := "Root password for the tunnel:"
		if st.Attempt > 1 {
			prompt = "Wrong password, try again:"
		}
		pc := style.Fg
		if st.Attempt > 1 {
			pc = style.Red
		}
		lines = append(lines, style.Text(prompt, pc, nil, false),
			style.Text(strings.Repeat("•", len(m.pw)), style.Fg, nil, false)+style.Text("▏", style.Blue, nil, false))
	case st.Reader != "" && st.Phase != PhasePassword:
		lines = append(lines, style.Text("Touch the fingerprint reader", style.Yellow, nil, true),
			style.Text(st.Reader, style.Muted, nil, false))
	default:
		for _, w := range m.warnings(now) {
			lines = append(lines, wrap(w.text, iw, w.col)...)
		}
	}

	for len(lines) < h {
		lines = append(lines, "")
	}
	return lines[:h]
}

func colFor(st State, def interface{ RGBA() (r, g, b, a uint32) }) interface{ RGBA() (r, g, b, a uint32) } {
	if st.Phase == PhaseOff {
		return style.Muted
	}
	if st.Phase == PhaseFailed {
		return style.Red
	}
	return style.Fg
}

func untilSuffix(st State) string {
	if st.Phase == PhaseReady && !st.Expires.IsZero() {
		return style.Text("  until "+st.Expires.Format("15:04"), style.Muted, nil, false)
	}
	return ""
}

func (m *Model) portalLine(iw int) string {
	label := style.Text(fmt.Sprintf("%-14s", "Portal"), style.Muted, nil, false)
	if m.mode == modeEditPortal {
		return label + style.Text(string(m.draft), style.Fg, nil, false) + style.Text("▏", style.Blue, nil, false)
	}
	if m.st.Portal == "" {
		return label + style.Text("not set, press e", style.Yellow, nil, false)
	}
	edit := ""
	if m.st.Idle() {
		edit = style.Text("  e edit", style.Dim, nil, false)
	}
	return label + style.Text(m.st.Portal, style.Fg, nil, false) + edit
}

type warning struct {
	text string
	col  interface{ RGBA() (r, g, b, a uint32) }
}

// warnings follow the Omarchy plugin: the failure reason, a session that ends
// soon, a HIP report, and the HTTPS hints.
func (m *Model) warnings(now time.Time) []warning {
	st := m.st
	var out []warning
	switch {
	case st.Phase == PhaseFailed:
		d := st.Detail
		if d == "" {
			d = "gpconnect failed"
		}
		out = append(out, warning{d, style.Red})
	}
	if !st.Idle() && !st.Expires.IsZero() && st.Expires.Sub(now) < 30*time.Minute {
		out = append(out, warning{"The session ends soon; the gateway will then drop the tunnel and you need to log in again.", style.Yellow})
	}
	if !st.Idle() && st.HIP {
		out = append(out, warning{"The gateway wants a HIP report; access may be limited.", style.Yellow})
	}
	if st.Phase == PhaseReady {
		switch {
		case st.Note == "fallback":
			out = append(out, warning{"ESP went quiet, so the tunnel restarted over HTTPS. The next connect tries ESP again.", style.Yellow})
		case st.Transport == "HTTPS" && (st.Note == "blocked" || st.Note == "udp" || st.Note == ""):
			out = append(out, warning{"Set JOS_VPN_ARGS to \"--webview --remember -- --no-dtls\" to skip the ESP wait next time.", style.Muted})
		}
	}
	return out
}

func wrap(s string, w int, col interface{ RGBA() (r, g, b, a uint32) }) []string {
	var out []string
	cur := ""
	for _, word := range strings.Fields(s) {
		if cur != "" && len(cur)+1+len(word) > w {
			out = append(out, style.Text(cur, col, nil, false))
			cur = word
		} else if cur == "" {
			cur = word
		} else {
			cur += " " + word
		}
	}
	if cur != "" {
		out = append(out, style.Text(cur, col, nil, false))
	}
	return out
}

// StatusLine is the last action result, or empty.
func (m *Model) StatusLine() string {
	if m.status == "" {
		return ""
	}
	if m.isErr {
		return style.Text(m.status, style.Red, nil, false)
	}
	return style.Text(m.status, style.Green, nil, false)
}

// Help is the key help for the current state.
func (m *Model) Help() string {
	switch {
	case m.st.Phase == PhasePassword:
		return style.Help("⏎", "unlock", "esc", "cancel connection")
	case m.mode == modeEditPortal:
		return style.Help("⏎", "save", "tab", "recent", "esc", "cancel")
	case m.st.Idle():
		return style.Help("⏎", "connect", "e", "portal", "r", "refresh", "q", "quit")
	}
	return style.Help("⏎", "disconnect", "r", "refresh", "q", "quit")
}

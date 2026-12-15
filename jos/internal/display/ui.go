package display

import (
	"errors"
	"fmt"
	"strconv"
	"time"

	tea "charm.land/bubbletea/v2"
)

// Brightness values that are not a percentage.
const (
	brightLoading = -2 // being read (DDC is slow)
	brightNA      = -1 // cannot be controlled
)

const (
	confirmTimeout = 10 * time.Second
	settleTimeout  = 3 * time.Second
	debounce       = 150 * time.Millisecond
)

// Setting rows. The basic ones are always shown; the rest are in advanced.
const (
	rowRes = iota
	rowSize
	rowBright
	rowScreen
	basicRows
)

// bodyRows is the height of the settings block: the monitor's name and
// the rows, basic (with a blank row and the buttons) or advanced.
const bodyRows = 1 + basicRows + 2

const (
	rowRot = iota
	rowMirror
	rowOffset
	rowX
	rowY
	rowWS
	advRows
)

var _ = [1]struct{}{}[bodyRows-1-advRows] // the advanced block is as high

type (
	loadMsg struct {
		ms    []Monitor
		store Store
		ws    []pins
		err   error
	}
	brightMsg struct {
		name string
		pct  int
		err  error
	}
	brightSet struct {
		name string
		seq  int
		pct  int
	}
	appliedMsg struct {
		err     error
		note    string // a workspace that wouldn't move
		confirm *pending
	}
	revertedMsg struct {
		err error
		msg string
	}
	tickMsg  struct{}
	errMsg   struct{ err error }
	quickMsg struct {
		msg     string
		err     error
		confirm *pending
	}
)

// pending is an applied change waiting for the user to keep or undo it.
type pending struct {
	deadline time.Time
	prev     []Monitor // what Hyprland showed before
	files    map[string][]byte
	quick    bool // a quick action: nothing was saved
}

// Model is the Bubble Tea model of the display screen.
type Model struct {
	be    Backend
	live  []Monitor // as Hyprland shows them
	draft []Monitor // being edited
	store Store
	ws    []pins

	cur     int // selected monitor (index into draft)
	row     int
	adv     bool
	keys    bool // key overlay
	typing  bool
	typed   string
	busy    string
	confirm *pending

	hits   hits
	view   shown   // where the canvas was last drawn, kept between frames
	cellAR float64 // cell height / width; 0 = not known
	drag   *dragState

	bright map[string]int
	note   map[string]string
	seq    map[string]int

	status string
	isErr  bool
	w, h   int
	sized  bool // the terminal has told its size

	t0         time.Time
	FirstFrame time.Duration
}

// New builds the model from monitors already read, so the first frame has data.
func New(be Backend, ms []Monitor, t0 time.Time) *Model {
	m := &Model{be: be, t0: t0, w: 72, h: 22,
		bright: map[string]int{}, note: map[string]string{}, seq: map[string]int{}}
	m.setLive(load(be, ms))
	m.cellAR = cellAspect()
	return m
}

func load(be Backend, ms []Monitor) loadMsg {
	msg := loadMsg{ms: ms}
	if b, _, err := be.ReadFile(layoutFile); err == nil {
		msg.store = parseStore(b)
	}
	if b, _, err := be.ReadFile(workspacesFile); err == nil {
		msg.ws = parseWorkspaces(b)
	}
	return msg
}

func (m *Model) refresh() tea.Cmd {
	be := m.be
	return func() tea.Msg {
		ms, err := be.Monitors()
		if err != nil {
			return loadMsg{err: err}
		}
		return load(be, ms)
	}
}

func (m *Model) setLive(msg loadMsg) {
	keep := ""
	if m.cur < len(m.draft) {
		keep = m.draft[m.cur].Name
	}
	m.live, m.store, m.ws = msg.ms, msg.store, msg.ws
	p := pinsFor(m.ws, pinKey(m.live))
	for i := range m.live {
		m.live[i].Workspace = p[m.live[i].Desc]
	}
	for i := range m.live {
		if m.live[i].Enabled && m.live[i].MirrorOf != "" {
			m.homeMirror(i)
		}
	}
	m.draft = clone(m.live)
	m.cur = 0
	for i, x := range m.draft {
		if x.Name == keep || (keep == "" && x.Focused) {
			m.cur = i
		}
	}
}

// homeMirror gives mirroring monitor i of live the place, mode and scale
// it had when it last showed its own desktop, so that it goes back there
// when it stops mirroring. Hyprland's own numbers for a mirror are not that:
// it moves a mirror out of the way.
func (m *Model) homeMirror(i int) {
	x := &m.live[i]
	if p, ok := m.store.home(deskKey(m.live), x.Desc); ok {
		p.Mirror = x.MirrorOf
		applySet(m.live[i:i+1], Set{x.Desc: p})
		return
	}
	x.X, x.Y = rightOfAll(m.live, i)
}

func (m *Model) Init() tea.Cmd { return m.readBrightness() }

// readBrightness reads every on monitor whose brightness is not known yet.
func (m *Model) readBrightness() tea.Cmd {
	var cmds []tea.Cmd
	for _, mon := range m.live {
		if _, ok := m.bright[mon.Name]; ok {
			continue
		}
		if !mon.Enabled {
			continue
		}
		m.bright[mon.Name] = brightLoading
		mon, be := mon, m.be
		cmds = append(cmds, func() tea.Msg {
			p, err := be.Brightness(mon)
			return brightMsg{mon.Name, p, err}
		})
	}
	return tea.Batch(cmds...)
}

func (m *Model) fail(err error) { m.status, m.isErr = err.Error(), true }
func (m *Model) say(s string)   { m.status, m.isErr = s, false }

func (m *Model) dirty() bool {
	if len(m.draft) != len(m.live) {
		return true
	}
	if !setFrom(m.draft).matches(m.live) {
		return true
	}
	for i := range m.draft {
		if m.draft[i].Workspace != m.live[i].Workspace {
			return true
		}
	}
	return false
}

func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h, m.sized = msg.Width, msg.Height, true
		m.cellAR = cellAspect()
	case loadMsg:
		if msg.err != nil {
			m.fail(msg.err)
			break
		}
		m.setLive(msg)
		return m, m.readBrightness()
	case brightMsg:
		if msg.err != nil {
			m.bright[msg.name], m.note[msg.name] = brightNA, msg.err.Error()
		} else if m.bright[msg.name] == brightLoading {
			m.bright[msg.name] = msg.pct
		}
	case brightSet:
		if m.seq[msg.name] == msg.seq {
			for _, mon := range m.live {
				if mon.Name == msg.name {
					mon, be, pct := mon, m.be, msg.pct
					return m, func() tea.Msg { return errMsg{be.SetBrightness(mon, pct)} }
				}
			}
		}
	case errMsg:
		if msg.err != nil {
			m.fail(msg.err)
		}
	case appliedMsg:
		m.busy = ""
		if msg.err != nil {
			m.fail(msg.err)
			return m, tea.Batch(m.refresh(), m.raise())
		}
		m.confirm = msg.confirm
		if msg.note != "" {
			m.fail(errors.New(msg.note))
		}
		return m, tea.Batch(m.refresh(), tick(), m.raise())
	case quickMsg:
		m.busy = ""
		if msg.err != nil {
			m.fail(msg.err)
		} else {
			m.say(msg.msg)
		}
		m.confirm = msg.confirm
		cmds := []tea.Cmd{m.refresh(), m.raise()}
		if m.confirm != nil {
			cmds = append(cmds, tick())
		}
		return m, tea.Batch(cmds...)
	case revertedMsg:
		m.busy = ""
		if msg.err != nil {
			m.fail(msg.err)
		} else {
			m.say(msg.msg)
		}
		return m, tea.Batch(m.refresh(), m.raise())
	case tickMsg:
		if m.confirm == nil {
			break
		}
		if time.Now().After(m.confirm.deadline) {
			return m, m.revert("No answer, so the previous layout is back")
		}
		return m, tick()
	case tea.KeyPressMsg:
		m.drag = nil
		return m.key(msg.String())
	case tea.MouseMsg:
		return m.mouse(msg)
	}
	return m, nil
}

// raise focuses our window again once the monitors have settled, and once
// more a little later in case the reload moved things after the first try.
func (m *Model) raise() tea.Cmd {
	be := m.be
	return func() tea.Msg {
		for _, d := range []time.Duration{400 * time.Millisecond, 900 * time.Millisecond} {
			time.Sleep(d)
			be.Raise()
		}
		return nil
	}
}

func tick() tea.Cmd { return tea.Tick(time.Second, func(time.Time) tea.Msg { return tickMsg{} }) }

func (m *Model) key(k string) (tea.Model, tea.Cmd) {
	if m.busy != "" {
		if k == "ctrl+c" {
			return m, tea.Quit
		}
		return m, nil
	}
	if m.confirm != nil {
		switch k {
		case "y", "enter":
			quick := m.confirm.quick
			m.confirm = nil
			if quick {
				m.say("Kept until the next reload or replug; not saved")
			} else {
				m.say("Saved for this desk")
			}
		case "n", "esc", "backspace":
			return m, m.revert("Undone")
		case "ctrl+c", "q":
			m.revertNow()
			return m, tea.Quit
		}
		return m, nil
	}
	if m.keys {
		m.keys = false
		return m, nil
	}
	m.status, m.isErr = "", false
	if m.typing {
		return m.typeKey(k)
	}
	rows := basicRows
	if m.adv {
		rows = advRows
	}
	switch k {
	case "ctrl+c", "q":
		return m, tea.Quit
	case "esc":
		switch {
		case m.adv:
			m.adv, m.row = false, 0
		case m.dirty():
			m.draft = clone(m.live)
			m.say("Changes discarded")
		default:
			return m, tea.Quit
		}
	case "?":
		m.keys = true
	case "a":
		m.adv, m.row = !m.adv, 0
	case "tab":
		m.cur = (m.cur + 1) % len(m.draft)
	case "shift+tab":
		m.cur = (m.cur + len(m.draft) - 1) % len(m.draft)
	case "left":
		m.move(dirLeft)
	case "right":
		m.move(dirRight)
	case "up":
		m.move(dirUp)
	case "down":
		m.move(dirDown)
	case "j", "ctrl+n":
		m.row = min(m.row+1, rows-1)
	case "k", "ctrl+p":
		m.row = max(m.row-1, 0)
	case "h":
		return m, m.change(-1, false)
	case "l":
		return m, m.change(1, false)
	case "H":
		return m, m.change(-1, true)
	case "L":
		return m, m.change(1, true)
	case "enter":
		return m, m.apply()
	case "r":
		m.bright = map[string]int{}
		return m, m.refresh()
	case "m":
		return m, m.quickMirror()
	case "o":
		return m, m.quickLaptop()
	default:
		if m.adv && (m.row == rowX || m.row == rowY) && (len(k) == 1 && (k[0] >= '0' && k[0] <= '9' || k == "-")) {
			m.typing, m.typed = true, k
		}
	}
	return m, nil
}

// typeKey edits a typed x or y position.
func (m *Model) typeKey(k string) (tea.Model, tea.Cmd) {
	switch {
	case k == "esc":
		m.typing = false
	case k == "backspace":
		if len(m.typed) > 0 {
			m.typed = m.typed[:len(m.typed)-1]
		}
	case k == "enter":
		m.typing = false
		v, err := strconv.Atoi(m.typed)
		if err != nil {
			m.fail(errors.New("not a number"))
			break
		}
		t := clone(m.draft)
		if m.row == rowX {
			t[m.cur].X = v
		} else {
			t[m.cur].Y = v
		}
		if err := checkLayout(t); err != nil {
			m.fail(fmt.Errorf("not moved: %v", err))
			break
		}
		m.draft = t
	case len(k) == 1 && k[0] >= '0' && k[0] <= '9':
		m.typed += k
	}
	return m, nil
}

func (m *Model) sel() *Monitor { return &m.draft[m.cur] }

// commit takes a new draft and moves it to 0,0.
func (m *Model) commit(t []Monitor) {
	normalize(t)
	m.draft = t
}

func (m *Model) move(dir int) {
	s := m.sel()
	switch {
	case !s.Enabled:
		m.say(s.Label() + " is off; switch it on first (Screen)")
		return
	case s.MirrorOf != "":
		m.say(s.Label() + " is mirroring; it has no place of its own")
		return
	case len(positioned(m.draft)) < 2:
		m.say("Only one screen shows the desktop, nothing to place it against")
		return
	}
	t, ok := place(m.draft, m.cur, dir)
	if !ok {
		m.say("It can't go further that way")
		return
	}
	m.commit(t)
}

// resize applies a size change made by edit and repairs the layout around it.
func (m *Model) resize(edit func(*Monitor)) {
	t := clone(m.draft)
	old := t[m.cur].rect()
	edit(&t[m.cur])
	t, ok := resized(t, m.cur, old)
	if !ok {
		m.fail(errors.New("no room for that size next to the others"))
		return
	}
	m.commit(t)
}

// change steps the selected row's value; fine is the small step (H/L).
func (m *Model) change(step int, fine bool) tea.Cmd {
	s := m.sel()
	if m.adv {
		m.changeAdv(step, fine)
		return nil
	}
	if !s.Enabled && m.row != rowScreen {
		m.say(s.Label() + " is off")
		return nil
	}
	switch m.row {
	case rowRes:
		// The list is biggest first; l goes down it.
		j := indexMode(s.Modes, s.Mode) + step
		if j < 0 || j >= len(s.Modes) {
			return nil
		}
		md := s.Modes[j]
		m.resize(func(x *Monitor) {
			x.Mode = md
			x.Scale = nearestScale(md.W, md.H, x.Scale)
		})
	case rowSize:
		m.stepScale(step)
	case rowBright:
		if fine {
			return m.stepBright(step)
		}
		return m.stepBright(step * 5)
	case rowScreen:
		m.setEnabled(m.cur, !s.Enabled)
	}
	return nil
}

// stepScale moves the selected monitor's size one step along the valid scales.
func (m *Model) stepScale(step int) {
	s := m.sel()
	steps := s.ScaleSteps()
	i := 0
	for k, v := range steps {
		if v <= s.Scale+0.001 {
			i = k
		}
	}
	j := i + step
	if j < 0 || j >= len(steps) {
		return
	}
	v := steps[j]
	m.resize(func(x *Monitor) { x.Scale = v })
}

func indexMode(ms []Mode, cur Mode) int {
	for i, x := range ms {
		if x.Text == cur.Text {
			return i
		}
	}
	for i, x := range ms {
		if x.same(cur) {
			return i
		}
	}
	return 0
}

func (m *Model) changeAdv(step int, fine bool) {
	s := m.sel()
	if !s.Enabled {
		m.say(s.Label() + " is off")
		return
	}
	switch m.row {
	case rowRot:
		m.resize(func(x *Monitor) { x.Transform = (x.Transform + step + 8) % 8 })
	case rowMirror:
		opts := m.mirrorOptions(m.cur)
		i := 0
		for k, o := range opts {
			if o == s.MirrorOf {
				i = k
			}
		}
		j := (i + step + len(opts)) % len(opts)
		if len(opts) < 2 {
			m.say("Nothing else to mirror")
			return
		}
		m.setMirror(m.cur, opts[j])
	case rowOffset:
		if !s.Positioned() {
			m.say(s.Label() + " is mirroring; it has no place of its own")
			return
		}
		px := step * offsetStep
		if fine {
			px = step * 5
		}
		t, ok := slide(m.draft, m.cur, px)
		if !ok {
			m.say("It would lose contact with its neighbour")
			return
		}
		m.draft = t
	case rowX, rowY:
		t := clone(m.draft)
		dd := step * 10
		if fine {
			dd = step
		}
		if m.row == rowX {
			t[m.cur].X += dd
		} else {
			t[m.cur].Y += dd
		}
		if err := checkLayout(t); err != nil {
			m.say("Not moved: " + err.Error())
			return
		}
		m.draft = t
	case rowWS:
		if !s.Positioned() {
			m.say("A mirroring screen has no workspaces of its own")
			return
		}
		s.Workspace = (s.Workspace + step + 11) % 11
	}
}

// mirrorOptions: "" (extend) and every other monitor showing the desktop.
func (m *Model) mirrorOptions(i int) []string {
	opts := []string{""}
	for j, x := range m.draft {
		if j != i && x.Positioned() {
			opts = append(opts, x.Desc)
		}
	}
	return opts
}

func (m *Model) setMirror(i int, target string) {
	t := clone(m.draft)
	if target == "" {
		t, ok := unmirror(t, i)
		if !ok {
			m.fail(errors.New("no room to place it"))
			return
		}
		m.commit(t)
		return
	}
	// Whoever mirrored this monitor now mirrors the new target.
	for j := range t {
		if t[j].MirrorOf == t[i].Desc {
			t[j].MirrorOf = target
		}
	}
	t[i].MirrorOf = target
	t[i].Workspace = 0
	if !compact(t) {
		m.fail(errors.New("the others would come apart"))
		return
	}
	m.commit(t)
}

func (m *Model) setEnabled(i int, on bool) {
	t := clone(m.draft)
	if !on {
		n := 0
		for j, x := range t {
			if j != i && x.Enabled && x.MirrorOf != t[i].Desc {
				n++
			}
		}
		if n == 0 {
			m.say("The last screen stays on")
			return
		}
		t[i].Enabled = false
		// Monitors that mirrored it show the desktop again.
		for j := range t {
			if j != i && t[j].MirrorOf == t[i].Desc {
				if u, ok := unmirror(t, j); ok {
					t = u
				} else {
					t[j].MirrorOf = ""
					t[j].X, t[j].Y = rightOfAll(t, j)
				}
			}
		}
		if !compact(t) {
			m.fail(errors.New("the others would come apart"))
			return
		}
		m.commit(t)
		return
	}
	t[i].Enabled, t[i].MirrorOf = true, ""
	if t[i].Mode.W == 0 && len(t[i].Modes) > 0 { // off monitors may report no mode
		t[i].Mode = t[i].Preferred
		if t[i].Mode.W == 0 {
			t[i].Mode = t[i].Modes[0]
		}
	}
	t[i].Scale = nearestScale(t[i].Mode.W, t[i].Mode.H, max(t[i].Scale, 1))
	t[i].X, t[i].Y = rightOfAll(t, i)
	if !valid(t) {
		r := t[i].rect()
		var ok bool
		if t, ok = placeNear(t, i, r.cx2(), r.cy2()); !ok {
			m.fail(errors.New("no room to place it"))
			return
		}
	}
	m.commit(t)
}

func (m *Model) stepBright(d int) tea.Cmd {
	s := m.sel()
	b, ok := m.bright[s.Name]
	if !ok || b < 0 {
		return nil
	}
	lo := 0
	if s.Internal() {
		lo = 1
	}
	b = max(lo, min(100, b+d))
	m.bright[s.Name] = b
	m.seq[s.Name]++
	name, seq := s.Name, m.seq[s.Name]
	return tea.Tick(debounce, func(time.Time) tea.Msg { return brightSet{name, seq, b} })
}

// ---- apply, keep, undo ----

// apply saves the draft for this desk, reloads Hyprland and starts the
// keep-or-undo countdown.
func (m *Model) apply() tea.Cmd {
	if s := m.store.Find(deskKey(m.live)); !m.dirty() && s != nil && s.matches(m.live) {
		m.say("Nothing changed")
		return nil
	}
	t := clone(m.draft)
	normalize(t)
	if err := checkLayout(t); err != nil {
		m.fail(fmt.Errorf("not applied: %v", err))
		return nil
	}
	m.draft = t
	st := m.store
	st.Put(setFrom(t))
	p := pins{}
	for _, x := range t {
		if x.Positioned() {
			p[x.Desc] = x.Workspace
		}
	}
	be, prev := m.be, clone(m.live)
	m.busy = "Applying…"
	return func() tea.Msg {
		files := map[string][]byte{}
		for _, f := range []string{layoutFile, workspacesFile} {
			b, ok, err := be.ReadFile(f)
			if err != nil {
				return appliedMsg{err: err}
			}
			if ok {
				files[f] = b
			}
		}
		_, hadWS := files[workspacesFile]
		if err := be.WriteFile(layoutFile, formatStore(st)); err != nil {
			return appliedMsg{err: fmt.Errorf("writing layout: %w", err)}
		}
		if hadWS || p.any() {
			sets := withPins(parseWorkspaces(files[workspacesFile]), p)
			if err := be.WriteFile(workspacesFile, formatWorkspaces(sets)); err != nil {
				restore(be, files)
				return appliedMsg{err: fmt.Errorf("writing workspaces: %w", err)}
			}
		}
		stray, err := reloadAndWait(be, setFrom(t))
		if err == nil && stray {
			err = errors.New("Hyprland did not take the layout; is monitors.lua the just-os one?")
		}
		if err != nil {
			restore(be, files)
			be.Reload()
			return appliedMsg{err: err}
		}
		note := ""
		for _, x := range t {
			if x.Positioned() && x.Workspace > 0 {
				if err := be.MoveWorkspace(x.Workspace, x.Desc); err != nil && note == "" {
					note = err.Error()
				}
			}
		}
		return appliedMsg{note: note, confirm: &pending{deadline: time.Now().Add(confirmTimeout), prev: prev, files: files}}
	}
}

// restore puts the files back as they were (an empty one if there was none).
func restore(be Backend, files map[string][]byte) {
	if b, ok := files[layoutFile]; ok {
		be.WriteFile(layoutFile, b)
	} else {
		be.WriteFile(layoutFile, formatStore(Store{}))
	}
	if b, ok := files[workspacesFile]; ok {
		be.WriteFile(workspacesFile, b)
	}
}

// reloadAndWait reloads and polls until Hyprland shows s; stray is true when
// it still doesn't after settleTimeout.
func reloadAndWait(be Backend, s Set) (bool, error) {
	if err := be.Reload(); err != nil {
		return false, err
	}
	return waitFor(be, s)
}

func waitFor(be Backend, s Set) (bool, error) {
	deadline := time.Now().Add(settleTimeout)
	for {
		got, err := be.Monitors()
		if err != nil {
			return false, err
		}
		if s.matches(got) {
			return false, nil
		}
		if time.Now().After(deadline) {
			return true, nil
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// undo goes back to what Hyprland showed before the change.
func undo(be Backend, p *pending) error {
	if !p.quick {
		restore(be, p.files)
	}
	want := setFrom(p.prev)
	stray, err := reloadAndWait(be, want)
	if err != nil {
		return err
	}
	if stray { // the saved layout is not what was shown: set it directly
		if err := be.Live(p.prev); err != nil {
			return err
		}
		if stray, err = waitFor(be, want); err == nil && stray {
			err = errors.New("could not bring the previous layout back")
		}
	}
	return err
}

func (m *Model) revert(msg string) tea.Cmd {
	p, be := m.confirm, m.be
	m.confirm = nil
	m.busy = "Undoing…"
	return func() tea.Msg { return revertedMsg{err: undo(be, p), msg: msg} }
}

// revertNow undoes a pending change before quitting.
func (m *Model) revertNow() {
	if m.confirm != nil {
		undo(m.be, m.confirm)
		m.confirm = nil
	}
}

// ---- quick actions (temporary, like jos-mirror and jos-laptop-screen) ----

func (m *Model) laptop() int {
	for i, x := range m.live {
		if x.Internal() {
			return i
		}
	}
	return -1
}

func (m *Model) mirroring() bool {
	if m.be.MirrorActive() {
		return true
	}
	for _, x := range m.live {
		if x.Enabled && x.MirrorOf != "" {
			return true
		}
	}
	return false
}

func (m *Model) quickMirror() tea.Cmd {
	if m.dirty() {
		m.say("Apply (Enter) or discard (Esc) your changes first")
		return nil
	}
	l := m.laptop()
	if l < 0 {
		m.say("No laptop screen")
		return nil
	}
	be := m.be
	// jos-mirror (wl-mirror) is toggled by the script itself. Hyprland's own
	// mirror, set in the advanced settings, is switched off here instead.
	native := false
	for _, x := range m.live {
		native = native || (x.Enabled && x.MirrorOf != "")
	}
	if be.MirrorActive() || !native {
		if !be.MirrorActive() && !m.live[l].Enabled {
			m.say("The laptop screen is off; switch it on first (o)")
			return nil
		}
		on := !be.MirrorActive()
		if on {
			m.busy = "Mirroring…"
		} else {
			m.busy = "Stopping the mirror…"
		}
		return func() tea.Msg {
			if err := be.Mirror(); err != nil {
				return quickMsg{err: err}
			}
			if on {
				return quickMsg{msg: "Mirror on"}
			}
			return quickMsg{msg: "Mirror off"}
		}
	}
	m.busy = "Stopping the mirror…"
	return func() tea.Msg {
		// The saved layout comes back; if it mirrors too, extend directly.
		if err := be.Reload(); err != nil {
			return quickMsg{err: err}
		}
		time.Sleep(300 * time.Millisecond)
		got, err := be.Monitors()
		if err == nil {
			for _, x := range got {
				if x.Enabled && x.MirrorOf != "" {
					err = be.Live(unmirrored(got))
					break
				}
			}
		}
		return quickMsg{msg: "Mirror off", err: err}
	}
}

// unmirrored returns the mirroring monitors of ms set to extend, each placed
// to the right of the rest.
func unmirrored(ms []Monitor) []Monitor {
	t := clone(ms)
	var out []Monitor
	for i := range t {
		if t[i].Enabled && t[i].MirrorOf != "" {
			t[i].MirrorOf = ""
			t[i].X, t[i].Y = rightOfAll(t, i)
			out = append(out, t[i])
		}
	}
	return out
}

func (m *Model) quickLaptop() tea.Cmd {
	if m.dirty() {
		m.say("Apply (Enter) or discard (Esc) your changes first")
		return nil
	}
	l := m.laptop()
	if l < 0 {
		m.say("No laptop screen")
		return nil
	}
	be, prev := m.be, clone(m.live)
	lap := m.live[l]
	if !lap.Enabled {
		m.busy = "Switching the laptop screen on…"
		return func() tea.Msg {
			if err := be.Reload(); err != nil {
				return quickMsg{err: err}
			}
			time.Sleep(300 * time.Millisecond)
			got, err := be.Monitors()
			if err != nil {
				return quickMsg{err: err}
			}
			for i, x := range got {
				if x.Desc == lap.Desc && !x.Enabled {
					// Saved as off: switch it on next to the others.
					got[i].Enabled = true
					got[i].X, got[i].Y = rightOfAll(got, i)
					if err := be.Live([]Monitor{got[i]}); err != nil {
						return quickMsg{err: err}
					}
				}
			}
			return quickMsg{msg: "Laptop screen on"}
		}
	}
	others := 0
	for _, x := range m.live {
		if !x.Internal() && x.Positioned() {
			others++
		}
		if x.MirrorOf == lap.Desc && x.Enabled {
			m.say("Stop mirroring first (m)")
			return nil
		}
	}
	if others == 0 {
		m.say("No external monitor is on; the laptop screen stays on")
		return nil
	}
	lap.Enabled = false
	m.busy = "Switching the laptop screen off…"
	return func() tea.Msg {
		if err := be.Live([]Monitor{lap}); err != nil {
			return quickMsg{err: err}
		}
		return quickMsg{msg: "Laptop screen off · o again to switch it on · not saved",
			confirm: &pending{deadline: time.Now().Add(confirmTimeout), prev: prev, quick: true}}
	}
}

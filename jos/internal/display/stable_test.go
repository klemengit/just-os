package display

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// A shot is one render: its text lines (no colours) and where things were
// drawn.
type shot struct {
	lines []string
	hits  hits
	keys  bool
	cur   int
}

func shoot(m *Model, w, h int) shot {
	out := m.Render(w, h)
	f := shot{hits: m.hits, keys: m.keys, cur: m.cur}
	f.hits.boxes = map[int][4]int{}
	for k, v := range m.hits.boxes {
		f.hits.boxes[k] = v
	}
	for _, l := range strings.Split(out, "\n") {
		f.lines = append(f.lines, ansi.Strip(l))
	}
	return f
}

// rowOf is the line that starts with s after its padding, or -1.
func (f shot) rowOf(s string) int {
	for i, l := range f.lines {
		if strings.HasPrefix(strings.TrimLeft(l, " ▸"), s) {
			return i
		}
	}
	return -1
}

// session drives the model like the program does and renders after each step.
type session struct {
	t      *testing.T
	m      *Model
	w, h   int
	frames []shot
	steps  []string
}

func newSession(t *testing.T, w, h int) *session {
	be := NewDemo()
	ms, _ := be.Monitors()
	m := New(be, ms, time.Now())
	m.cellAR = 2.1
	s := &session{t: t, m: m, w: w, h: h}
	s.step("start")
	return s
}

func (s *session) step(what string) shot {
	f := shoot(s.m, s.w, s.h)
	s.frames = append(s.frames, f)
	s.steps = append(s.steps, what)
	return f
}

func (s *session) key(k string) shot {
	s.m.key(k)
	return s.step("key " + k)
}

// run executes the command of a key that applies or mirrors, like the loop.
func (s *session) keyDo(k string) shot {
	_, cmd := s.m.key(k)
	s.step("key " + k + " (busy)")
	if cmd != nil {
		s.m.Update(cmd())
	}
	return s.step("key " + k + " done")
}

func (s *session) mouse(msg tea.Msg) shot {
	s.m.Update(msg)
	return s.step("mouse")
}

func (s *session) boxOf(i int) (int, int) {
	b := s.m.hits.boxes[i]
	return canvasX + (b[0]+b[2])/2, s.m.hits.canvasY + (b[1]+b[3])/2
}

// Whatever the state, the rows of the screen stay where they are: header,
// canvas, settings, status and help.
func TestRowsStay(t *testing.T) {
	for _, size := range [][2]int{{72, 22}, {90, 24}, {99, 28}, {110, 34}} {
		s := newSession(t, size[0], size[1])
		m := s.m
		m.bright["eDP-1"], m.bright["DP-1"] = brightLoading, brightLoading
		s.key("tab")
		s.key("right")
		s.key("j")
		s.key("l")
		s.key("a") // advanced
		s.key("j")
		s.key("l")
		s.key("a")
		m.bright["eDP-1"] = 62 // brightness arrives late
		s.step("brightness")
		m.say("It can't go further that way")
		s.step("status")
		m.fail(errors.New("hyprctl said:\nno\nway")) // an error with newlines in it
		s.step("long status")
		s.key("?")
		s.key("x") // any key closes
		m.row = rowScreen
		s.key("tab")
		s.key("l") // screen off
		s.key("h") // and on
		m.cur = 0
		s.keyDo("o")
		s.keyDo("m")
		m.cur = 0
		s.key("down")
		s.keyDo("enter") // apply, countdown
		s.key("y")
		s.key("esc")

		base := s.frames[0]
		ref := -1
		for i, f := range s.frames {
			if f.keys {
				continue
			}
			if len(f.lines) != size[1] {
				t.Fatalf("%v %s: %d lines", size, s.steps[i], len(f.lines))
			}
			if f.hits.canvasY != base.hits.canvasY || f.hits.rowTop != base.hits.rowTop {
				t.Errorf("%v %s: canvas row %d, settings row %d; at start %d, %d", size, s.steps[i],
					f.hits.canvasY, f.hits.rowTop, base.hits.canvasY, base.hits.rowTop)
			}
			if r := f.rowOf("Displays"); r != base.rowOf("Displays") {
				t.Errorf("%v %s: header on row %d, was %d", size, s.steps[i], r, base.rowOf("Displays"))
			}
			if f.rowOf("tab monitor") >= 0 && f.rowOf("tab monitor") != size[1]-2 {
				t.Errorf("%v %s: help on row %d", size, s.steps[i], f.rowOf("tab monitor"))
			}
			// The first setting row sits right under the monitor's name.
			r := f.rowOf("Resolution")
			if !m.adv && r >= 0 {
				if ref < 0 {
					ref = r
				}
				if r != ref || r != f.hits.rowTop+rowRes {
					t.Errorf("%v %s: Resolution on row %d, was %d, hits say %d", size, s.steps[i], r, ref, f.hits.rowTop)
				}
			}
		}
		// Status and keys: on their rows, nothing else added.
		for i, st := range s.steps {
			f := s.frames[i]
			if st == "status" && f.rowOf("It can't go further") != size[1]-3 {
				t.Errorf("%v: status on row %d, want %d", size, f.rowOf("It can't go further"), size[1]-3)
			}
			if st == "long status" && (f.rowOf("✗ hyprctl said: no way") != size[1]-3 || len(f.lines) != size[1]) {
				t.Errorf("%v: a status with newlines broke the rows", size)
			}
		}
	}
}

// The keys overlay covers the lower rows and leaves the canvas as it is.
func TestKeysKeepCanvas(t *testing.T) {
	for _, size := range [][2]int{{72, 22}, {99, 28}} {
		s := newSession(t, size[0], size[1])
		a := s.frames[0]
		b := s.key("?")
		if !b.keys {
			t.Fatal("no overlay")
		}
		for i := 0; i < a.hits.canvasY+a.hits.cm.h; i++ {
			if a.lines[i] != b.lines[i] {
				t.Errorf("%v: row %d changed:\n%q\n%q", size, i, a.lines[i], b.lines[i])
			}
		}
		if b.rowOf("any key closes this") < 0 {
			t.Errorf("%v: the overlay is cut", size)
		}
		c := s.key("x")
		if strings.Join(a.lines, "\n") != strings.Join(c.lines, "\n") {
			t.Errorf("%v: the screen is not the same after the overlay", size)
		}
	}
}

func sameBox(a, b shot, i int) bool { return a.hits.boxes[i] == b.hits.boxes[i] }

// A box whose monitor did not change stays on its cells while others move,
// resize or switch off, or the window shows other things. In the demo, 0 is
// the laptop (left), 1 the Dell, 2 the BenQ (rotated, right).
func TestUnmovedMonitorsKeepCells(t *testing.T) {
	for _, size := range [][2]int{{72, 22}, {90, 24}, {99, 28}} {
		s := newSession(t, size[0], size[1])
		m := s.m
		last := func() shot { return s.frames[len(s.frames)-1] }
		same := func(what string, from shot, moved ...int) {
			t.Helper()
			to := last()
			if to.hits.cm.k != from.hits.cm.k {
				t.Errorf("%v %s: the scale changed, %.1f to %.1f px per column", size, what, from.hits.cm.k, to.hits.cm.k)
			}
			for i := range m.draft {
				if !slices.Contains(moved, i) && !sameBox(from, to, i) {
					t.Errorf("%v %s: box %d was %v, now %v", size, what, i, from.hits.boxes[i], to.hits.boxes[i])
				}
			}
		}
		// Nothing about the layout changes: nothing moves.
		m.cur = 0
		start := s.step("start")
		for _, k := range []string{"tab", "tab", "shift+tab", "j", "j", "k", "a", "j", "k", "a", "?", "x", "j"} {
			s.key(k)
			same("key "+k, start)
		}
		m.bright["DP-1"] = 40
		m.say("hello")
		s.step("late brightness and status")
		same("late brightness and status", start)

		// The laptop slides along the Dell's edge (advanced, edge offset).
		m.cur, m.adv, m.row = 0, true, rowOffset
		before := s.step("advanced")
		y0 := m.draft[0].Y
		for i := 0; i < 4; i++ {
			s.key("l")
		}
		same("laptop slides", before, 0)
		if m.draft[0].Y == y0 {
			t.Errorf("%v: the laptop did not move", size)
		}
		m.adv, m.row = false, rowSize
		s.key("esc")
		m.draft = clone(m.live) // start over

		// The laptop gets a bigger scale: it shrinks and the others move up
		// to it, the layout shifts as a whole; their boxes stay.
		m.cur, m.row = 0, rowSize
		before = s.step("size row")
		s.key("l")
		if m.draft[0].rect().w == m.live[0].rect().w {
			t.Fatalf("%v: the size did not change", size)
		}
		same("laptop size", before, 0)
		s.key("esc")

		// Drag the laptop down a little along the Dell and drop.
		before = s.step("again")
		x, y := s.boxOf(0)
		s.mouse(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
		s.mouse(tea.MouseMotionMsg{X: x, Y: y + 1, Button: tea.MouseLeft})
		same("during the drag", before, 0)
		s.mouse(tea.MouseReleaseMsg{X: x, Y: y + 1, Button: tea.MouseLeft})
		same("drag released", before, 0)
		s.key("esc")

		// The laptop switches off: the rest of the layout shifts by its width.
		before = s.step("back")
		m.cur, m.row = 0, rowScreen
		s.key("l")
		if m.draft[0].Enabled {
			t.Fatalf("%v: the laptop is still on", size)
		}
		same("laptop off", before, 0)
	}
}

// A real change of the monitor set or the window size refits the canvas.
func TestRefitOnRealChange(t *testing.T) {
	s := newSession(t, 90, 24)
	m := s.m
	a := s.frames[0]
	m.Update(tea.WindowSizeMsg{Width: 99, Height: 28})
	s.w, s.h = 99, 28
	b := s.step("bigger window")
	if a.hits.cm.w == b.hits.cm.w {
		t.Fatal("canvas should be wider")
	}
	if b.hits.cm.k >= a.hits.cm.k {
		t.Errorf("a bigger window should draw at a finer scale: %v -> %v", a.hits.cm.k, b.hits.cm.k)
	}
	// A monitor unplugged.
	m.draft = m.draft[:2]
	m.live = m.live[:2]
	normalize(m.draft)
	c := s.step("unplugged")
	if c.hits.cm.k == b.hits.cm.k && c.hits.cm.ox == b.hits.cm.ox {
		t.Errorf("a changed monitor set should refit the canvas")
	}
	// A layout that no longer fits (the Dell grows far beyond the canvas):
	// refit rather than cut off.
	m.draft[1].Scale = 0.5
	d := s.step("huge")
	cm := d.hits.cm
	for i := range m.draft {
		r := m.draft[i].rect()
		if cm.col(r.x) < 0 || cm.col(r.x+r.w) > cm.w-1 || cm.row(r.y) < 0 || cm.row(r.y+r.h) > cm.h-1 {
			t.Errorf("box %d is cut off after a refit", i)
		}
	}
}

// Only a bare terminal-size message starts drawing: before it View is empty.
func TestNoFrameBeforeSize(t *testing.T) {
	be := NewDemo()
	ms, _ := be.Monitors()
	m := New(be, ms, time.Now())
	if c := m.View().Content; c != "" {
		t.Errorf("drew %d bytes before the size was known", len(c))
	}
	m.Update(tea.WindowSizeMsg{Width: 90, Height: 24})
	if m.View().Content == "" {
		t.Error("no shot after the size")
	}
}

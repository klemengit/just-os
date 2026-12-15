package display

import (
	"math"
	"math/rand"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

func mon(name string, w, h int, scale float64, x, y int) Monitor {
	md := modeOf(w, h, 60)
	return Monitor{Name: name, Desc: "desc " + name, Mode: md, Modes: []Mode{md}, Preferred: md,
		Scale: scale, X: x, Y: y, Enabled: true}
}

func mustValid(t *testing.T, ms []Monitor, what string) {
	t.Helper()
	if err := checkLayout(ms); err != nil {
		t.Fatalf("%s: %v (%+v)", what, err, rects(ms))
	}
}

func rects(ms []Monitor) []rect {
	var out []rect
	for _, m := range ms {
		out = append(out, m.rect())
	}
	return out
}

func TestRectTouches(t *testing.T) {
	a := rect{0, 0, 100, 100}
	cases := []struct {
		b               rect
		touch, overlaps bool
	}{
		{rect{100, 0, 50, 50}, true, false},
		{rect{100, 100, 50, 50}, false, false}, // corner only
		{rect{50, 100, 100, 50}, true, false},
		{rect{99, 0, 50, 50}, false, true},
		{rect{101, 0, 50, 50}, false, false},
	}
	for _, c := range cases {
		if a.touches(c.b) != c.touch || a.overlaps(c.b) != c.overlaps {
			t.Errorf("%v vs %v: touches %v overlaps %v", a, c.b, a.touches(c.b), a.overlaps(c.b))
		}
	}
}

func TestCheckLayout(t *testing.T) {
	ms := []Monitor{mon("A", 1920, 1080, 1, 0, 0), mon("B", 1920, 1080, 1, 1920, 0)}
	mustValid(t, ms, "side by side")
	ms[1].X = 1900
	if checkLayout(ms) == nil {
		t.Error("overlap accepted")
	}
	ms[1].X = 2000
	if checkLayout(ms) == nil {
		t.Error("gap accepted")
	}
	ms[1].X, ms[1].MirrorOf = 0, ms[0].Desc
	mustValid(t, ms, "mirror on top")
	ms[0].Enabled = false
	if checkLayout(ms) == nil {
		t.Error("mirror of an off monitor accepted")
	}
	ms[1].MirrorOf = ""
	mustValid(t, ms, "one on")
	ms[1].Enabled = false
	if checkLayout(ms) == nil {
		t.Error("all off accepted")
	}
}

func TestPlaceTwo(t *testing.T) {
	// Laptop (1280x800 logical) right of a 2560x1440 monitor, centred.
	ms := []Monitor{mon("D", 2560, 1440, 1, 0, 0), mon("L", 1920, 1200, 1.5, 2560, 320)}
	mustValid(t, ms, "start")
	got, ok := place(ms, 1, dirLeft)
	if !ok {
		t.Fatal("left refused")
	}
	normalize(got)
	mustValid(t, got, "left")
	if got[1].X != 0 || got[0].X != 1280 {
		t.Errorf("left: L at %d, D at %d", got[1].X, got[0].X)
	}
	if _, ok := place(got, 1, dirLeft); ok {
		t.Error("left again should have nowhere to go")
	}
	up, ok := place(ms, 1, dirUp)
	if !ok {
		t.Fatal("up refused")
	}
	normalize(up)
	mustValid(t, up, "up")
	if up[1].Y+800 != up[0].Y {
		t.Errorf("up: L not above D: %v", rects(up))
	}
}

func TestPlaceRowSwap(t *testing.T) {
	ms := []Monitor{mon("A", 1920, 1080, 1, 0, 0), mon("S", 1280, 1024, 1, 1920, 28), mon("B", 2560, 1440, 1, 3200, -180)}
	mustValid(t, ms, "start")
	got, ok := place(ms, 1, dirRight)
	if !ok {
		t.Fatal("right refused")
	}
	mustValid(t, got, "right")
	if !(got[0].X < got[2].X && got[2].X < got[1].X) {
		t.Errorf("want A B S, got %v", rects(got))
	}
	back, ok := place(got, 1, dirLeft)
	if !ok {
		t.Fatal("left refused")
	}
	mustValid(t, back, "back")
	if !(back[0].X < back[1].X && back[1].X < back[2].X) {
		t.Errorf("want A S B, got %v", rects(back))
	}
}

func TestCompactClosesGap(t *testing.T) {
	ms := []Monitor{mon("A", 1920, 1080, 1, 0, 0), mon("S", 1280, 1024, 1, 1920, 28), mon("B", 1920, 1080, 1, 3200, 0)}
	got, ok := without(ms, 1)
	if !ok {
		t.Fatal("compact failed")
	}
	if got[2].X != 1920 || got[2].Y != 0 {
		t.Errorf("B should slide left to 1920,0: %v", rects(got))
	}
}

func TestResizedStaysValid(t *testing.T) {
	ms := []Monitor{mon("A", 1920, 1080, 1, 0, 0), mon("S", 1920, 1080, 1, 1920, 0), mon("B", 1920, 1080, 1, 3840, 0)}
	old := ms[1].rect()
	ms[1].Scale = 0.5 // twice as big: would overlap B
	got, ok := resized(ms, 1, old)
	if !ok {
		t.Fatal("resize refused")
	}
	mustValid(t, got, "resized")
	ms2 := []Monitor{mon("A", 1920, 1080, 1, 0, 0), mon("S", 1920, 1080, 1, 1920, 0)}
	old = ms2[1].rect()
	ms2[1].Transform = 1
	got, ok = resized(ms2, 1, old)
	if !ok {
		t.Fatal("rotate refused")
	}
	mustValid(t, got, "rotated")
	if got[1].X != 1920 {
		t.Errorf("rotated monitor should keep its left edge on A: %v", rects(got))
	}
}

func TestSlide(t *testing.T) {
	ms := []Monitor{mon("D", 2560, 1440, 1, 0, 0), mon("L", 1280, 800, 1, 2560, 320)}
	got, ok := slide(ms, 1, -offsetStep)
	if !ok || got[1].Y != 280 {
		t.Fatalf("slide up 40: %v %v", ok, rects(got))
	}
	// Big steps stop at the top-aligned spot, then can't go past contact.
	y := 320
	for i := 0; i < 100; i++ {
		got, ok = slide(ms, 1, -400)
		if !ok {
			break
		}
		ms = got
		mustValid(t, ms, "slide")
		if ms[1].Y >= y {
			t.Fatal("slide did not move")
		}
		y = ms[1].Y
	}
	if ms[1].Y <= -800 {
		t.Errorf("slid off: %v", rects(ms))
	}
	if !strings.Contains(offsetText(ms, 1), "higher") && !strings.Contains(offsetText(ms, 1), "top") {
		t.Errorf("offset text: %q", offsetText(ms, 1))
	}
}

// Random edits never produce an overlapping or detached layout.
func TestRandomEditsStayValid(t *testing.T) {
	sizes := [][3]float64{{1920, 1080, 1}, {2560, 1440, 1}, {3840, 2160, 1.5}, {1920, 1200, 1.5}, {1280, 1024, 1}}
	r := rand.New(rand.NewSource(1))
	for round := 0; round < 300; round++ {
		n := 2 + r.Intn(3)
		var ms []Monitor
		x := 0
		for i := 0; i < n; i++ {
			s := sizes[r.Intn(len(sizes))]
			m := mon(string(rune('A'+i)), int(s[0]), int(s[1]), s[2], x, 0)
			ms = append(ms, m)
			w, _ := m.LogicalSize()
			x += w
		}
		mustValid(t, ms, "start")
		for step := 0; step < 30; step++ {
			i := r.Intn(n)
			var got []Monitor
			ok := false
			switch r.Intn(4) {
			case 0, 1:
				got, ok = place(ms, i, r.Intn(4))
			case 2:
				t2 := clone(ms)
				old := t2[i].rect()
				t2[i].Transform = r.Intn(4)
				got, ok = resized(t2, i, old)
			case 3:
				got, ok = slide(ms, i, (r.Intn(3)-1)*offsetStep*3)
			}
			if ok {
				mustValid(t, got, "edit")
				ms = got
			}
		}
	}
}

func TestScaleSteps(t *testing.T) {
	st := scaleSteps(1920, 1080)
	has := func(v float64) bool {
		for _, s := range st {
			if s == v {
				return true
			}
		}
		return false
	}
	for _, v := range []float64{1, 1.25, 1.5, 2} {
		if !has(v) {
			t.Errorf("1920x1080 should offer %v: %v", v, st)
		}
	}
	for _, s := range st {
		if !validScale(1920, 1080, s) {
			t.Errorf("offered invalid scale %v", s)
		}
	}
	if validScale(1920, 1080, 1.1) {
		t.Error("1.1 is not whole pixels for 1920x1080")
	}
	if !validScale(2560, 1440, 4.0/3) {
		t.Error("4/3 fits 2560x1440")
	}
	if s := nearestScale(1366, 768, 1.5); !validScale(1366, 768, s) {
		t.Errorf("nearest %v not valid", s)
	}
}

func TestStoreRoundTrip(t *testing.T) {
	st := Store{}
	st.Put(Set{
		"BOE 0x06DF":     {Mode: "1920x1080@60.01", X: 0, Y: 1080, Scale: 1.5},
		`Odd "name" \ x`: {Mode: "2560x1440@59.95", X: 0, Y: 0, Scale: 4.0 / 3, Transform: 1, Mirror: "BOE 0x06DF"},
		"Off one 0x1":    {Disabled: true},
	})
	st.Put(Set{"BOE 0x06DF": {Mode: "1920x1080@48.01", Scale: 1.25}})
	got := parseStore(formatStore(st))
	if len(got.Sets) != 2 {
		t.Fatalf("sets: %d\n%s", len(got.Sets), formatStore(st))
	}
	for i := range st.Sets {
		for k, v := range st.Sets[i] {
			if got.Sets[i][k] != v {
				t.Errorf("set %d %q: got %+v want %+v", i, k, got.Sets[i][k], v)
			}
		}
	}
	if got.Sets[0]["BOE 0x06DF"].Mode != "1920x1080@48.01" {
		t.Error("last saved set should come first")
	}
}

func TestStoreOldFormat(t *testing.T) {
	old := `-- Generated by hyprlayout; arrange monitors with the TUI instead of editing this.
-- Layout keyed by monitor description, read by ~/.config/hypr/monitors.lua.
return {
  ["BOE 0x06DF"] = { x = 0, y = 1080, scale = 1.5, transform = 0 },
  ["Philips Consumer Electronics Company PHL 273V7 0x00001EDE"] = { x = 780, y = 0, scale = 1, transform = 0 },
}
`
	st := parseStore([]byte(old))
	if len(st.Sets) != 1 || len(st.Sets[0]) != 2 {
		t.Fatalf("old format: %+v", st)
	}
	ms, err := parseMonitors([]byte(x1JSON))
	if err != nil {
		t.Fatal(err)
	}
	s := st.Find(deskKey(ms))
	if s == nil {
		t.Fatal("old set should match the X1's monitors")
	}
	if !s.matches(ms) {
		t.Error("old set should match the live X1 layout (mode = preferred)")
	}
	// Saving keeps it as the new format, and a second desk adds a set.
	st.Put(Set{"BOE 0x06DF": {Mode: "1920x1080@60.01", Scale: 1.5}})
	again := parseStore(formatStore(st))
	if len(again.Sets) != 2 || again.Find(deskKey(ms)) == nil {
		t.Errorf("after save: %+v", again)
	}
}

func TestSetMatching(t *testing.T) {
	ms, _ := parseMonitors([]byte(x1JSON))
	s := setFrom(ms)
	if !s.matches(ms) {
		t.Fatal("a layout matches itself")
	}
	moved := clone(ms)
	moved[1].X += 10
	if s.matches(moved) {
		t.Error("moved layout matched")
	}
	fewer := ms[:1]
	if s.matches(fewer) || (Store{Sets: []Set{s}}).Find(deskKey(fewer)) != nil {
		t.Error("a subset must not match")
	}
	off := clone(ms)
	off[0].Enabled = false
	if setFrom(off).key() != s.key() {
		t.Error("an off monitor is still part of the desk")
	}
	applied := clone(ms)
	applySet(applied, setFrom(off))
	if applied[0].Enabled {
		t.Error("applySet should switch it off")
	}
}

func TestWorkspacesRoundTrip(t *testing.T) {
	sets := []pins{{"A": 1, "B": 2}, {"A": 3}, {"C": 0}}
	got := parseWorkspaces(formatWorkspaces(sets))
	if len(got) != 2 {
		t.Fatalf("got %v", got)
	}
	if p := pinsFor(got, setKey([]string{"B", "A"})); p["B"] != 2 || p["A"] != 1 {
		t.Errorf("pins: %v", p)
	}
}

func TestParseMonitors(t *testing.T) {
	ms, err := parseMonitors([]byte(x1JSON))
	if err != nil {
		t.Fatal(err)
	}
	if len(ms) != 2 || ms[0].Name != "eDP-1" {
		t.Fatalf("%+v", ms)
	}
	p := ms[1]
	if p.Label() != "Philips 273V7" {
		t.Errorf("label %q", p.Label())
	}
	if p.Preferred.Text != "1920x1080@60.00" || p.Mode.Text != "1920x1080@60.00" {
		t.Errorf("preferred %q current %q", p.Preferred.Text, p.Mode.Text)
	}
	if p.Modes[0].Text != "1920x1080@74.97" {
		t.Errorf("modes should be biggest, fastest first: %v", p.Modes[0])
	}
	seen := map[string]bool{}
	for _, md := range p.Modes {
		if seen[md.Text] {
			t.Errorf("duplicate mode %s", md.Text)
		}
		seen[md.Text] = true
	}
	if w, h := ms[0].LogicalSize(); w != 1280 || h != 720 {
		t.Errorf("laptop logical %dx%d", w, h)
	}
}

func TestParseDetectAndVCP(t *testing.T) {
	out := `Display 1
   I2C bus:  /dev/i2c-5
   DRM connector:           card1-HDMI-A-1
   Monitor:                 PHL:PHL 273V7:

Invalid display
   I2C bus:  /dev/i2c-3
   DRM connector:           card1-eDP-1
`
	m := parseDetect(out)
	if m["HDMI-A-1"] != "5" || m["eDP-1"] != "3" {
		t.Errorf("%v", m)
	}
	cur, mx, err := parseVCP("VCP 10 C 50 100\n")
	if err != nil || cur != 50 || mx != 100 {
		t.Errorf("%d %d %v", cur, mx, err)
	}
	if _, _, err := parseVCP("VCP 10 ERR\n"); err == nil {
		t.Error("error line accepted")
	}
}

// The model with the demo backend: place, apply, keep writes the set;
// undo puts the old file back.
func TestModelApplyKeepUndo(t *testing.T) {
	be := NewDemo()
	ms, _ := be.Monitors()
	m := New(be, ms, time.Now())
	m.cur = 0 // laptop, left of the Dell
	m.key("up")
	if !m.dirty() {
		t.Fatal("moving should make the draft dirty")
	}
	mustValid(t, m.draft, "draft")
	_, cmd := m.key("enter")
	if cmd == nil {
		t.Fatalf("enter gave no command: %s", m.status)
	}
	msg := cmd().(appliedMsg)
	if msg.err != nil {
		t.Fatal(msg.err)
	}
	m.Update(msg)
	if m.confirm == nil {
		t.Fatal("no countdown")
	}
	m.key("y")
	data, _, _ := be.ReadFile(layoutFile)
	st := parseStore(data)
	live, _ := be.Monitors()
	if s := st.Find(deskKey(live)); s == nil || !s.matches(live) {
		t.Fatalf("saved set does not match live:\n%s", data)
	}

	// Change again, then undo.
	m.Update(load(be, live))
	before := string(data)
	m.cur = 0
	m.key("down")
	_, cmd = m.key("enter")
	m.Update(cmd().(appliedMsg))
	_, cmd = m.key("n")
	if r := cmd().(revertedMsg); r.err != nil {
		t.Fatal(r.err)
	}
	after, _, _ := be.ReadFile(layoutFile)
	if string(after) != before {
		t.Errorf("undo did not restore the file:\n%s\nvs\n%s", after, before)
	}
}

func TestModelLastScreenStaysOn(t *testing.T) {
	be := NewDemo()
	ms, _ := be.Monitors()
	m := New(be, ms, time.Now())
	m.row = rowScreen
	for i := range m.draft {
		m.cur = i
		m.key("l")
	}
	on := 0
	for _, x := range m.draft {
		if x.Enabled {
			on++
		}
	}
	if on != 1 {
		t.Errorf("%d screens on, want 1", on)
	}
	mustValid(t, m.draft, "after switching off")
}

func TestRenderFitsPopup(t *testing.T) {
	be := NewDemo()
	ms, _ := be.Monitors()
	m := New(be, ms, time.Now())
	for _, adv := range []bool{false, true} {
		m.adv = adv
		out := m.Render(72, 22)
		lines := strings.Split(out, "\n")
		if len(lines) != 22 {
			t.Errorf("%d lines", len(lines))
		}
		if !strings.Contains(out, "apply") {
			t.Error("help line missing")
		}
	}
}

const x1JSON = `[{"id":0,"name":"eDP-1","description":"BOE 0x06DF","make":"BOE","model":"0x06DF","width":1920,"height":1080,"refreshRate":60.01200,"x":0,"y":1080,"scale":1.50,"transform":0,"focused":true,"disabled":false,"mirrorOf":"none","availableModes":["1920x1080@60.01Hz","1920x1080@48.01Hz"]},
{"id":1,"name":"HDMI-A-1","description":"Philips Consumer Electronics Company PHL 273V7 0x00001EDE","make":"Philips Consumer Electronics Company","model":"PHL 273V7","width":1920,"height":1080,"refreshRate":60.00000,"x":780,"y":0,"scale":1.00,"transform":0,"focused":false,"disabled":false,"mirrorOf":"none","availableModes":["1920x1080@60.00Hz","1920x1080@74.97Hz","1920x1080@60.00Hz","1680x1050@59.88Hz","1280x720@60.00Hz"]}]`

func TestDropSnaps(t *testing.T) {
	// D 2560x1440 at 0,0; L 1280x800 right of it.
	ms := []Monitor{mon("D", 2560, 1440, 1, 0, 0), mon("L", 1280, 800, 1, 2560, 320)}
	cases := []struct {
		name         string
		x, y         int
		wantX, wantY int
	}{
		{"near the left side, a bit low: slides along it", -1300, 500, -1280, 500},
		{"near the left side, near centre: snaps to centre", -1250, 330, -1280, 320},
		{"near top-aligned on the right", 2600, 15, 2560, 0},
		{"over the monitor: pushed out to the nearest side", 2000, 200, 2560, 200},
		{"far above: lands above, touching", 400, -3000, 400, -800},
		{"far above, near centre: snaps to centre", 610, -3000, 640, -800},
		{"past the corner: kept touching", 3000, 1500, 2560, 1439},
	}
	for _, c := range cases {
		got, ok := drop(ms, 1, c.x, c.y, 40)
		if !ok {
			t.Errorf("%s: refused", c.name)
			continue
		}
		mustValid(t, got, c.name)
		if got[1].X != c.wantX || got[1].Y != c.wantY {
			t.Errorf("%s: at %d,%d want %d,%d", c.name, got[1].X, got[1].Y, c.wantX, c.wantY)
		}
	}
}

func TestDropRandomAlwaysValid(t *testing.T) {
	r := rand.New(rand.NewSource(2))
	ms := []Monitor{mon("A", 1920, 1080, 1, 0, 0), mon("B", 2560, 1440, 1, 1920, -180), mon("C", 1920, 1200, 1.5, 4480, 0)}
	for i := 0; i < 500; i++ {
		s := r.Intn(3)
		got, ok := drop(ms, s, r.Intn(12000)-6000, r.Intn(8000)-4000, 40)
		if !ok {
			t.Fatal("drop refused")
		}
		mustValid(t, got, "drop")
		ms = got
		normalize(ms)
	}
}

// Drag the laptop box with the mouse: it follows, snaps, and a release
// outside the canvas puts it back.
func TestMouseDrag(t *testing.T) {
	be := NewDemo()
	ms, _ := be.Monitors()
	m := New(be, ms, time.Now())
	m.Render(99, 28)
	b := m.hits.boxes[0] // laptop
	x0, y0 := canvasX+(b[0]+b[2])/2, m.hits.canvasY+(b[1]+b[3])/2
	m.Update(tea.MouseClickMsg{X: x0, Y: y0, Button: tea.MouseLeft})
	if m.drag == nil || m.cur != 0 {
		t.Fatal("click on the laptop should select it and start a drag")
	}
	// Drag it up above the Dell.
	m.Update(tea.MouseMotionMsg{X: x0 + 20, Y: m.hits.canvasY, Button: tea.MouseLeft})
	m.Render(99, 28)
	m.Update(tea.MouseReleaseMsg{X: x0 + 20, Y: m.hits.canvasY, Button: tea.MouseLeft})
	mustValid(t, m.draft, "after drag")
	if m.draft[0].Y+800 != m.draft[1].Y && m.draft[0].Y+800 != m.draft[2].Y {
		t.Errorf("laptop should sit on top of a monitor: %v", rects(m.draft))
	}
	if !m.dirty() {
		t.Error("drag should change the draft")
	}
	// Drag again and let go outside the canvas: back where it was.
	before := clone(m.draft)
	m.Render(99, 28)
	b = m.hits.boxes[0]
	x0, y0 = canvasX+(b[0]+b[2])/2, m.hits.canvasY+(b[1]+b[3])/2
	m.Update(tea.MouseClickMsg{X: x0, Y: y0, Button: tea.MouseLeft})
	m.Update(tea.MouseMotionMsg{X: x0 + 30, Y: y0, Button: tea.MouseLeft})
	m.Update(tea.MouseReleaseMsg{X: x0, Y: 27, Button: tea.MouseLeft})
	for i := range before {
		if m.draft[i].X != before[i].X || m.draft[i].Y != before[i].Y {
			t.Fatalf("release outside should restore: %v vs %v", rects(m.draft), rects(before))
		}
	}
	// Click a setting row selects it.
	m.Render(99, 28)
	m.Update(tea.MouseClickMsg{X: 10, Y: m.hits.rowTop + rowScreen, Button: tea.MouseLeft})
	if m.row != rowScreen {
		t.Errorf("row %d, want %d", m.row, rowScreen)
	}
}

// Monitors that touch in the layout share one border line on the canvas,
// whatever their size: no gap cells, no doubled lines.
func TestCanvasNoGaps(t *testing.T) {
	x1 := []Monitor{mon("eDP-1", 1920, 1080, 1.2, 0, 1080), mon("HDMI-A-1", 1920, 1080, 1, 780, 0)}
	demo, _ := NewDemo().Monitors()
	layouts := [][]Monitor{x1, demo}
	r := rand.New(rand.NewSource(3))
	sizes := [][3]float64{{1920, 1080, 1}, {2560, 1440, 1.25}, {3840, 2160, 1.5}, {1920, 1200, 1.5}, {1366, 768, 1}}
	for n := 0; n < 40; n++ {
		var ms []Monitor
		for i := 0; i < 2+r.Intn(3); i++ {
			s := sizes[r.Intn(len(sizes))]
			ms = append(ms, mon(string(rune('A'+i)), int(s[0]), int(s[1]), s[2], 0, 0))
		}
		for i := 1; i < len(ms); i++ { // each one against a random side of an earlier one
			if t2, ok := place(ms, i, r.Intn(4)); ok {
				ms = t2
			}
		}
		layouts = append(layouts, ms)
	}
	for li, ms := range layouts {
		normalize(ms)
		for _, size := range [][2]int{{90, 24}, {72, 22}, {99, 28}} {
			m := New(NewDemo(), ms, time.Now())
			m.draft = clone(ms)
			m.Render(size[0], size[1])
			b := m.hits.boxes
			for _, i := range positioned(ms) {
				for _, j := range positioned(ms) {
					ri, rj := ms[i].rect(), ms[j].rect()
					if i == j || !ri.touches(rj) {
						continue
					}
					// At 72x22 a tiny box is stretched to the minimum size and
					// may overlap its neighbour by a cell; a gap is never allowed.
					if size[0] == 72 {
						if (ri.x+ri.w == rj.x && b[i][2]-1 < b[j][0]) || (ri.y+ri.h == rj.y && b[i][3]-1 < b[j][1]) {
							t.Errorf("layout %d %v: gap between %d and %d", li, size, i, j)
						}
						continue
					}
					switch {
					case ri.x+ri.w == rj.x && b[i][2]-1 != b[j][0]:
						t.Errorf("layout %d %v: %d|%d columns %d and %d, want one shared", li, size, i, j, b[i][2]-1, b[j][0])
					case ri.y+ri.h == rj.y && b[i][3]-1 != b[j][1]:
						t.Errorf("layout %d %v: %d over %d rows %d and %d, want one shared", li, size, i, j, b[i][3]-1, b[j][1])
					}
				}
			}
		}
	}
}

// At popup size each monitor is drawn with roughly its real shape, and
// a taller monitor is drawn taller.
func TestCanvasAspect(t *testing.T) {
	x1 := []Monitor{mon("eDP-1", 1920, 1080, 1.2, 0, 1080), mon("HDMI-A-1", 1920, 1080, 1, 780, 0)}
	demo, _ := NewDemo().Monitors()
	for _, ms := range [][]Monitor{x1, demo} {
		for _, size := range [][2]int{{90, 24}, {99, 28}} {
			m := New(NewDemo(), ms, time.Now())
			m.draft = clone(ms)
			m.cellAR = 2.1
			m.Render(size[0], size[1])
			b := m.hits.boxes
			for i := range ms {
				r := ms[i].rect()
				want := float64(r.w) / float64(r.h)
				got := float64(b[i][2]-1-b[i][0]) / (float64(b[i][3]-1-b[i][1]) * 2.1)
				if math.Abs(math.Log(got/want)) > math.Log(1.25) {
					t.Errorf("%v %s: drawn aspect %.2f, real %.2f", size, ms[i].Name, got, want)
				}
				for j := range ms {
					if ms[j].rect().h > r.h && b[j][3]-b[j][1] < b[i][3]-b[i][1] {
						t.Errorf("%v %s is taller than %s but drawn shorter", size, ms[j].Name, ms[i].Name)
					}
				}
			}
		}
	}
}

// A mirroring monitor goes back to its saved place when it stops mirroring,
// whatever position and scale Hyprland reported while it mirrored.
func TestUnmirrorGoesHome(t *testing.T) {
	lap := mon("eDP-1", 1920, 1080, 1.2, 0, 1080)
	ext := mon("HDMI-A-1", 1920, 1080, 1, 780, 0)
	st := Store{}
	st.Put(setFrom([]Monitor{lap, ext}))
	mirr := ext
	mirr.MirrorOf, mirr.X, mirr.Y, mirr.Scale = lap.Desc, -1337420, -1337420, 1.2
	m := New(NewDemo(), []Monitor{lap, ext}, time.Now())
	m.setLive(loadMsg{ms: []Monitor{lap, mirr}, store: st})
	if m.dirty() {
		t.Fatal("reading a mirror should not count as a change")
	}
	m.setMirror(1, "")
	got := m.draft[1]
	if got.MirrorOf != "" || got.X != 780 || got.Y != 0 || got.Scale != 1 {
		t.Fatalf("after unmirror: %+v, want back at 780,0 scale 1", got)
	}
	if !valid(m.draft) {
		t.Fatal("layout not valid")
	}
	// With nothing saved it still gets a valid place.
	m.setLive(loadMsg{ms: []Monitor{lap, mirr}})
	m.setMirror(1, "")
	if m.draft[1].MirrorOf != "" || !valid(m.draft) {
		t.Fatalf("unmirror without a saved place: %+v", m.draft)
	}
}

func TestParseMirrorByName(t *testing.T) {
	js := `[{"id":0,"name":"eDP-1","description":"Lap","width":1920,"height":1080,"refreshRate":60,"scale":1,"mirrorOf":"none"},
{"id":1,"name":"DP-1","description":"Ext","width":1920,"height":1080,"refreshRate":60,"scale":1,"mirrorOf":"eDP-1"},
{"id":2,"name":"DP-2","description":"Ext2","width":1920,"height":1080,"refreshRate":60,"scale":1,"mirrorOf":"0"}]`
	ms, err := parseMonitors([]byte(js))
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range ms {
		if x.Name != "eDP-1" && x.MirrorOf != "Lap" {
			t.Errorf("%s mirrors %q, want Lap", x.Name, x.MirrorOf)
		}
	}
}

func TestRaiseSteps(t *testing.T) {
	out := func(ws int, focused bool, mirror string, x int) hyprOut {
		o := hyprOut{X: x, Width: 1920, Height: 1080, Scale: 1, Focused: focused, MirrorOf: mirror}
		o.ActiveWorkspace.ID = ws
		return o
	}
	win := hyprClient{Address: "0xabc", Pid: 42, At: [2]int{500, 300}, Size: [2]int{760, 480}, Floating: true}
	win.Workspace.ID = 2
	other := hyprClient{Address: "0xdef", Pid: 7}
	// Shown and on screen: only focus.
	got := raiseSteps([]hyprClient{other, win}, []hyprOut{out(2, false, "none", 0), out(1, true, "none", 1920)}, []int{99, 42, 1})
	if len(got) != 1 || !strings.Contains(got[0], "focus") || !strings.Contains(got[0], "address:0xabc") {
		t.Fatalf("shown window: %v", got)
	}
	// Its workspace is on a monitor that now mirrors: move to the focused one, centre, focus.
	got = raiseSteps([]hyprClient{win}, []hyprOut{out(2, false, "0", 0), out(1, true, "none", 1920)}, []int{42})
	if len(got) != 3 || !strings.Contains(got[0], `workspace = "1"`) || !strings.Contains(got[1], "center") {
		t.Fatalf("hidden window: %v", got)
	}
	// Not our window: nothing.
	if got = raiseSteps([]hyprClient{other}, nil, []int{42}); got != nil {
		t.Fatalf("no window: %v", got)
	}
}

// m uses jos-mirror unless a monitor mirrors natively (and jos-mirror is off).
func TestQuickMirror(t *testing.T) {
	lap := mon("eDP-1", 1920, 1080, 1.2, 0, 1080)
	ext := mon("HDMI-A-1", 1920, 1080, 1, 780, 0)
	nat := ext
	nat.MirrorOf = lap.Desc
	run := func(be *Demo, ms []Monitor) tea.Msg {
		m := New(be, ms, time.Now())
		cmd := m.quickMirror()
		if cmd == nil {
			t.Fatal("no command")
		}
		return cmd()
	}
	be := NewDemo()
	be.mirror = true // state file present: jos-mirror turns it off
	if msg := run(be, []Monitor{lap, ext}).(quickMsg); be.mirrorCalls != 1 || be.mirror || msg.msg != "Mirror off" {
		t.Fatalf("state file: calls %d, mirror %v, %+v", be.mirrorCalls, be.mirror, msg)
	}
	be = NewDemo() // native mirror, no state file: old path
	if msg := run(be, []Monitor{lap, nat}).(quickMsg); be.mirrorCalls != 0 || msg.msg != "Mirror off" {
		t.Fatalf("native: calls %d, %+v", be.mirrorCalls, msg)
	}
	be = NewDemo() // neither: jos-mirror turns it on
	if msg := run(be, []Monitor{lap, ext}).(quickMsg); be.mirrorCalls != 1 || !be.mirror || msg.msg != "Mirror on" {
		t.Fatalf("neither: calls %d, mirror %v, %+v", be.mirrorCalls, be.mirror, msg)
	}
}

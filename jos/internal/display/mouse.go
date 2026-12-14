package display

import (
	"math"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

// canvasMap turns canvas cells into layout pixels: k logical px per column,
// k*a per row (a = cell height / width), (ox, oy) the cell where (minX, minY)
// is drawn.
type canvasMap struct {
	k, a, ox, oy float64
	minX, minY   int
	w, h         int
}

// hits records where things were drawn, for the mouse.
type hits struct {
	cm      canvasMap
	canvasY int            // screen row of the canvas top (its left is column 2)
	boxes   map[int][4]int // monitor -> c0, r0, c1, r1 in canvas cells
	rowTop  int            // screen row of the first setting row, -1 none
	btnY    int            // screen row of the buttons, -1 none
}

type dragState struct {
	i            int
	grabX, grabY float64 // where in the monitor it was grabbed
	start        []Monitor
	cm           canvasMap
}

const canvasX = 2

// box is the monitor drawn at screen cell x, y, or -1. The selected one is
// drawn on top, so it wins.
func (m *Model) box(x, y int) int {
	cx, cy := x-canvasX, y-m.hits.canvasY
	found := -1
	for i, b := range m.hits.boxes {
		if cx >= b[0] && cx < b[2] && cy >= b[1] && cy < b[3] && (found < 0 || i == m.cur) {
			found = i
		}
	}
	return found
}

// world is the layout position at the centre of screen cell x, y.
func (cm canvasMap) world(x, y, canvasY int) (float64, float64) {
	cx, cy := float64(x-canvasX)+0.5, float64(y-canvasY)+0.5
	return float64(cm.minX) + (cx-cm.ox)*cm.k, float64(cm.minY) + (cy-cm.oy)*cm.a*cm.k
}

// col and row are the cell lines an edge at x or y is drawn on. Both edges of
// a box are rounded the same way, so a shared edge is one line.
func (cm canvasMap) col(x int) int { return int(math.Round(cm.ox + float64(x-cm.minX)/cm.k)) }
func (cm canvasMap) row(y int) int {
	return int(math.Round(cm.oy + float64(y-cm.minY)/cm.k/cm.a))
}

// fitCanvas picks the scale and the sub-cell offset that draw the boxes as
// close to their real sizes and proportions as whole cells allow, within a
// w x h canvas whose cells are a times taller than wide.
func fitCanvas(rs []rect, w, h int, a float64) canvasMap {
	minX, minY, maxX, maxY := math.MaxInt, math.MaxInt, math.MinInt, math.MinInt
	for _, r := range rs {
		minX, minY = min(minX, r.x), min(minY, r.y)
		maxX, maxY = max(maxX, r.x+r.w), max(maxY, r.y+r.h)
	}
	bw, bh := float64(maxX-minX), float64(maxY-minY)
	// A box spans from its left edge line to its right edge line, so the
	// drawing has w-1 columns and h-1 rows of room (one column spare).
	kfit := math.Max(bw/float64(w-2), bh/a/float64(h-1))
	best := canvasMap{k: kfit, a: a, minX: minX, minY: minY, w: w, h: h}
	bestErr := math.Inf(1)
	for ki := 0; ki <= 30; ki++ {
		k := kfit * (1 + float64(ki)*0.01)
		cx := (float64(w-1) - bw/k) / 2
		cy := (float64(h-1) - bh/k/a) / 2
		for dx := -0.5; dx <= 0.5; dx += 0.125 {
			for dy := -0.5; dy <= 0.5; dy += 0.125 {
				cm := canvasMap{k: k, a: a, ox: cx + dx, oy: cy + dy, minX: minX, minY: minY, w: w, h: h}
				if cm.col(minX) < 0 || cm.col(maxX) > w-1 || cm.row(minY) < 0 || cm.row(maxY) > h-1 {
					continue
				}
				// Size error of each box (log, so too big and too small weigh
				// the same), a little for shrinking and off-centre.
				e := 0.02*float64(ki) + 0.01*(math.Abs(dx)+math.Abs(dy))
				for _, r := range rs {
					sw := float64(cm.col(r.x+r.w) - cm.col(r.x))
					sh := float64(cm.row(r.y+r.h) - cm.row(r.y))
					if sw < 2 || sh < 2 {
						e += 10 // no room for text inside
						sw, sh = max(sw, 0.5), max(sh, 0.5)
					}
					e += math.Abs(math.Log(sw*k/float64(r.w))) + math.Abs(math.Log(sh*k*a/float64(r.h)))
				}
				if e < bestErr {
					best, bestErr = cm, e
				}
			}
		}
	}
	return best
}

// shown is what the canvas looked like when it was last drawn: the map, the
// connected monitors, and the layout rectangle of each one drawn.
type shown struct {
	cm   canvasMap
	set  string
	pos  map[string]rect
	have bool
}

func (m *Model) remember(cm canvasMap, idx []int) canvasMap {
	v := &m.view
	v.cm, v.have, v.set, v.pos = cm, true, m.connected(), map[string]rect{}
	for _, i := range idx {
		v.pos[m.draft[i].Name] = m.draft[i].rect()
	}
	return cm
}

// connected names the monitors that are plugged in (on, off or mirroring).
func (m *Model) connected() string {
	var n []string
	for _, x := range m.draft {
		n = append(n, x.Name)
	}
	slices.Sort(n)
	return strings.Join(n, "\x00")
}

// stableMap is the map to draw the boxes rs (the draft's monitors idx) with.
// The scale and place on the canvas stay as they were, so a monitor that did
// not change keeps its cells, and the others move or resize alone. It
// refits only when the monitors plugged in or the canvas changed, or the old
// map no longer shows the layout well: something is cut off, the drawing has
// become far too small or is far off-centre. While dragging the map is the
// one the drag began with.
func (m *Model) stableMap(idx []int, rs []rect, w, h int) canvasMap {
	if m.drag != nil {
		return m.remember(m.drag.cm, idx)
	}
	v, a := m.view, m.aspect()
	if !v.have || v.set != m.connected() || v.cm.w != w || v.cm.h != h || v.cm.a != a {
		return m.remember(fitCanvas(rs, w, h, a), idx)
	}
	// normalize and the others shift the whole layout in layout pixels; the
	// monitors that kept their size and moved together by the same amount
	// are the ones that did not move (the selected one counts less: it is
	// the one the user is moving).
	type d struct{ x, y int }
	votes := map[d]int{}
	for _, i := range idx {
		p, ok := v.pos[m.draft[i].Name]
		r := m.draft[i].rect()
		if ok && p.w == r.w && p.h == r.h {
			wt := 2
			if i == m.cur {
				wt = 1
			}
			votes[d{r.x - p.x, r.y - p.y}] += wt
		}
	}
	best, n := d{}, 0
	for k, c := range votes {
		if c > n || (c == n && (k.x*k.x+k.y*k.y < best.x*best.x+best.y*best.y)) {
			best, n = k, c
		}
	}
	fit := fitCanvas(rs, w, h, a)
	if n == 0 {
		return m.remember(fit, idx)
	}
	cm := v.cm
	cm.minX += best.x
	cm.minY += best.y
	minX, minY, maxX, maxY := math.MaxInt, math.MaxInt, math.MinInt, math.MinInt
	for _, r := range rs {
		minX, minY = min(minX, r.x), min(minY, r.y)
		maxX, maxY = max(maxX, r.x+r.w), max(maxY, r.y+r.h)
	}
	c0, c1, r0, r1 := cm.col(minX), cm.col(maxX), cm.row(minY), cm.row(maxY)
	cut := c0 < 0 || c1 > w-1 || r0 < 0 || r1 > h-1
	small := cm.k > 1.8*fit.k // a refit would draw it much bigger
	off := math.Abs(float64(c0+c1)/2-float64(w-1)/2) > 0.3*float64(w) ||
		math.Abs(float64(r0+r1)/2-float64(h-1)/2) > 0.3*float64(h)
	if cut || small || off {
		return m.remember(fit, idx)
	}
	return m.remember(cm, idx)
}

func (m *Model) inCanvas(x, y int) bool {
	cx, cy := x-canvasX, y-m.hits.canvasY
	return cx >= 0 && cx < m.hits.cm.w && cy >= 0 && cy < m.hits.cm.h
}

func (m *Model) mouse(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	if m.busy != "" || m.confirm != nil || m.typing {
		return m, nil
	}
	mo := msg.Mouse()
	switch msg.(type) {
	case tea.MouseClickMsg:
		if mo.Button != tea.MouseLeft {
			return m, nil
		}
		m.keys = false
		m.status, m.isErr = "", false
		if i := m.box(mo.X, mo.Y); i >= 0 {
			m.cur = i
			if len(positioned(m.draft)) > 1 {
				wx, wy := m.hits.cm.world(mo.X, mo.Y, m.hits.canvasY)
				m.drag = &dragState{i: i, grabX: wx - float64(m.draft[i].X), grabY: wy - float64(m.draft[i].Y),
					start: clone(m.draft), cm: m.hits.cm}
			}
			return m, nil
		}
		rows := basicRows
		if m.adv {
			rows = advRows
		}
		if r := mo.Y - m.hits.rowTop; m.hits.rowTop >= 0 && r >= 0 && r < rows {
			m.row = r
			return m, nil
		}
		if mo.Y == m.hits.btnY {
			mir, lap := m.buttonLabels()
			w1, w2 := lipgloss.Width("[ m  "+mir+" ]"), lipgloss.Width("[ o  "+lap+" ]")
			switch x := mo.X - canvasX; {
			case x >= 0 && x < w1:
				return m, m.quickMirror()
			case x >= w1+3 && x < w1+3+w2:
				return m, m.quickLaptop()
			}
		}
	case tea.MouseMotionMsg:
		d := m.drag
		if d == nil {
			return m, nil
		}
		if !m.inCanvas(mo.X, mo.Y) {
			m.draft = clone(d.start) // shown back in place; dropping here cancels
			return m, nil
		}
		wx, wy := d.cm.world(mo.X, mo.Y, m.hits.canvasY)
		x, y := int(math.Round(wx-d.grabX)), int(math.Round(wy-d.grabY))
		if t, ok := drop(d.start, d.i, x, y, int(2*d.cm.k)); ok {
			m.draft = t
		}
	case tea.MouseReleaseMsg:
		d := m.drag
		if d == nil {
			return m, nil
		}
		m.drag = nil
		if !m.inCanvas(mo.X, mo.Y) {
			m.draft = clone(d.start)
			m.say("Dropped outside the layout, so it went back")
			return m, nil
		}
		normalize(m.draft)
	case tea.MouseWheelMsg:
		i := m.box(mo.X, mo.Y)
		if i < 0 || m.drag != nil {
			return m, nil
		}
		m.cur = i
		step := 0
		switch mo.Button {
		case tea.MouseWheelUp:
			step = 1
		case tea.MouseWheelDown:
			step = -1
		}
		if step != 0 && m.draft[i].Enabled {
			m.stepScale(step)
		}
	}
	return m, nil
}

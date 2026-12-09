package display

import (
	"errors"
	"fmt"
	"math"
)

// Layout rules: every positioned monitor (on, not mirroring) touches another
// along a stretch of edge, and none overlap. Every edit below builds its result
// from adjacency (a monitor is put against a side of another) and checks it,
// so an edit that would break the rules is never made.

type rect struct{ x, y, w, h int }

func (m Monitor) rect() rect {
	w, h := m.LogicalSize()
	return rect{m.X, m.Y, w, h}
}

func (r rect) overlaps(o rect) bool {
	return r.x < o.x+o.w && o.x < r.x+r.w && r.y < o.y+o.h && o.y < r.y+r.h
}

// touches: the two share a stretch of edge, so the cursor can cross.
func (r rect) touches(o rect) bool {
	side := (r.x+r.w == o.x || o.x+o.w == r.x) && r.y < o.y+o.h && o.y < r.y+r.h
	stack := (r.y+r.h == o.y || o.y+o.h == r.y) && r.x < o.x+o.w && o.x < r.x+r.w
	return side || stack
}

// centre, doubled to stay in whole numbers.
func (r rect) cx2() int { return 2*r.x + r.w }
func (r rect) cy2() int { return 2*r.y + r.h }

// positioned returns the indices of monitors that take part in the layout.
func positioned(ms []Monitor) []int {
	var out []int
	for i, m := range ms {
		if m.Positioned() {
			out = append(out, i)
		}
	}
	return out
}

// checkLayout returns why the layout can't be applied, or nil.
func checkLayout(ms []Monitor) error {
	on := 0
	for _, m := range ms {
		if m.Enabled {
			on++
		}
	}
	if on == 0 {
		return errors.New("at least one screen has to stay on")
	}
	idx := positioned(ms)
	if len(idx) == 0 {
		return errors.New("every screen is mirroring, one has to show the desktop")
	}
	for a := 0; a < len(idx); a++ {
		for b := a + 1; b < len(idx); b++ {
			if ms[idx[a]].rect().overlaps(ms[idx[b]].rect()) {
				return fmt.Errorf("%s and %s overlap", ms[idx[a]].Label(), ms[idx[b]].Label())
			}
		}
	}
	if !connected(ms) {
		return errors.New("a monitor does not touch the others")
	}
	for _, m := range ms {
		if m.MirrorOf == "" || !m.Enabled {
			continue
		}
		ok := false
		for _, t := range ms {
			ok = ok || (t.Desc == m.MirrorOf && t.Positioned())
		}
		if !ok {
			return fmt.Errorf("%s mirrors a monitor that is off", m.Label())
		}
	}
	return nil
}

func valid(ms []Monitor) bool { return checkLayout(ms) == nil }

// components groups positioned monitors that reach each other over shared edges.
func components(ms []Monitor) [][]int {
	idx := positioned(ms)
	seen := map[int]bool{}
	var out [][]int
	for _, s := range idx {
		if seen[s] {
			continue
		}
		comp := []int{s}
		seen[s] = true
		for k := 0; k < len(comp); k++ {
			for _, j := range idx {
				if !seen[j] && ms[comp[k]].rect().touches(ms[j].rect()) {
					seen[j] = true
					comp = append(comp, j)
				}
			}
		}
		out = append(out, comp)
	}
	return out
}

func connected(ms []Monitor) bool { return len(components(ms)) <= 1 }

func overlapsAny(ms []Monitor) bool {
	idx := positioned(ms)
	for a := 0; a < len(idx); a++ {
		for b := a + 1; b < len(idx); b++ {
			if ms[idx[a]].rect().overlaps(ms[idx[b]].rect()) {
				return true
			}
		}
	}
	return false
}

// Side of a neighbour a monitor is put against.
const (
	sideLeft = iota
	sideRight
	sideAbove
	sideBelow
)

// against is where r goes on side of o, centred on it.
func against(r, o rect, side int) (int, int) {
	switch side {
	case sideLeft:
		return o.x - r.w, o.y + (o.h-r.h)/2
	case sideRight:
		return o.x + o.w, o.y + (o.h-r.h)/2
	case sideAbove:
		return o.x + (o.w-r.w)/2, o.y - r.h
	default:
		return o.x + (o.w-r.w)/2, o.y + o.h
	}
}

func clone(ms []Monitor) []Monitor { return append([]Monitor(nil), ms...) }

// compact joins split groups of monitors back together, moving each group as
// little as possible: first straight along one axis, then centred on a side.
// It returns false when no valid join exists.
func compact(ms []Monitor) bool {
	for guard := 0; guard < 8; guard++ {
		comps := components(ms)
		if len(comps) <= 1 {
			return !overlapsAny(ms)
		}
		// Keep the group with the biggest area still; move the others.
		main, best := 0, -1
		for ci, c := range comps {
			a := 0
			for _, i := range c {
				r := ms[i].rect()
				a += r.w * r.h
			}
			if a > best {
				main, best = ci, a
			}
		}
		moved := false
		for ci, c := range comps {
			if ci == main {
				continue
			}
			if dx, dy, ok := joinShift(ms, comps[main], c); ok {
				for _, i := range c {
					ms[i].X += dx
					ms[i].Y += dy
				}
				moved = true
				break
			}
		}
		if !moved {
			return false
		}
	}
	return connected(ms) && !overlapsAny(ms)
}

// joinShift finds the smallest move of group g that makes it touch group main
// without overlapping anything.
func joinShift(ms []Monitor, main, g []int) (int, int, bool) {
	bestD, bx, by := math.MaxInt, 0, 0
	try := func(dx, dy int) {
		d := abs(dx) + abs(dy)
		if d >= bestD {
			return
		}
		t := clone(ms)
		for _, i := range g {
			t[i].X += dx
			t[i].Y += dy
		}
		if overlapsAny(t) {
			return
		}
		for _, i := range g {
			for _, j := range main {
				if t[i].rect().touches(t[j].rect()) {
					bestD, bx, by = d, dx, dy
					return
				}
			}
		}
	}
	for _, i := range g {
		r := ms[i].rect()
		for _, j := range main {
			o := ms[j].rect()
			// straight along x or y, keeping the other coordinate
			try(o.x+o.w-r.x, 0)
			try(o.x-r.w-r.x, 0)
			try(0, o.y+o.h-r.y)
			try(0, o.y-r.h-r.y)
			for side := sideLeft; side <= sideBelow; side++ {
				x, y := against(r, o, side)
				try(x-r.x, y-r.y)
			}
		}
	}
	return bx, by, bestD != math.MaxInt
}

// candidates lists layouts with monitor s placed against another one, with
// the others as they are in base (s's old spot already closed up). Besides the
// four sides of every other monitor it tries slotting s in between two
// monitors that touch, pushing the ones behind it out of the way.
func candidates(base []Monitor, s int) [][]Monitor {
	var out [][]Monitor
	sr := base[s].rect()
	others := positioned(base)
	add := func(t []Monitor) {
		if valid(t) {
			out = append(out, t)
		}
	}
	for _, o := range others {
		if o == s {
			continue
		}
		for side := sideLeft; side <= sideBelow; side++ {
			t := clone(base)
			t[s].X, t[s].Y = against(sr, t[o].rect(), side)
			add(t)
		}
	}
	for _, p := range others {
		for _, q := range others {
			if p == s || q == s || p == q {
				continue
			}
			pr, qr := base[p].rect(), base[q].rect()
			if !pr.touches(qr) {
				continue
			}
			if pr.x+pr.w == qr.x { // p left of q: slot s between them
				t := clone(base)
				for _, k := range others {
					if k != s && t[k].X >= qr.x {
						t[k].X += sr.w
					}
				}
				t[s].X, t[s].Y = against(sr, pr, sideRight)
				add(t)
			}
			if pr.y+pr.h == qr.y { // p above q
				t := clone(base)
				for _, k := range others {
					if k != s && t[k].Y >= qr.y {
						t[k].Y += sr.h
					}
				}
				t[s].X, t[s].Y = against(sr, pr, sideBelow)
				add(t)
			}
		}
	}
	return out
}

// without returns ms with monitor s lifted out (still in the slice, but not
// positioned) and the rest joined back up.
func without(ms []Monitor, s int) ([]Monitor, bool) {
	t := clone(ms)
	en, mir := t[s].Enabled, t[s].MirrorOf
	t[s].Enabled = false
	ok := compact(t)
	t[s].Enabled, t[s].MirrorOf = en, mir
	return t, ok
}

// frame is the top-left of every positioned monitor except s, the reference
// that s's moves are measured against.
func frame(ms []Monitor, s int) (int, int) {
	x, y := math.MaxInt, math.MaxInt
	for _, i := range positioned(ms) {
		if i != s {
			x, y = min(x, ms[i].X), min(y, ms[i].Y)
		}
	}
	if x == math.MaxInt {
		return 0, 0
	}
	return x, y
}

// relCentre is s's centre (doubled) relative to the others' frame.
func relCentre(ms []Monitor, s int) (int, int) {
	fx, fy := frame(ms, s)
	r := ms[s].rect()
	return r.cx2() - 2*fx, r.cy2() - 2*fy
}

// Directions for place.
const (
	dirLeft = iota
	dirRight
	dirUp
	dirDown
)

// place moves monitor s to the next valid spot in direction dir: beside,
// above or below another monitor, or between two. It returns the new layout,
// or false when there is nowhere further to go.
func place(ms []Monitor, s, dir int) ([]Monitor, bool) {
	if !ms[s].Positioned() || len(positioned(ms)) < 2 {
		return ms, false
	}
	base, ok := without(ms, s)
	if !ok {
		return ms, false
	}
	ox, oy := relCentre(ms, s)
	var best []Monitor
	bestScore := math.MaxInt
	for _, c := range candidates(base, s) {
		cx, cy := relCentre(c, s)
		dx, dy := cx-ox, cy-oy
		var along, across int
		switch dir {
		case dirLeft:
			along, across = -dx, dy
		case dirRight:
			along, across = dx, dy
		case dirUp:
			along, across = -dy, dx
		default:
			along, across = dy, dx
		}
		if along <= 0 {
			continue
		}
		// Prefer moves straight in the direction over sideways jumps.
		if sc := along + 3*abs(across); sc < bestScore {
			best, bestScore = c, sc
		}
	}
	if best == nil {
		return ms, false
	}
	return best, true
}

// placeNear puts monitor s in the valid spot closest to where its centre was
// (used after s changes size, or when it is switched on or stops mirroring).
func placeNear(ms []Monitor, s int, wantX2, wantY2 int) ([]Monitor, bool) {
	if len(positioned(ms)) == 1 && ms[s].Positioned() {
		return clone(ms), true
	}
	base, ok := without(ms, s)
	if !ok {
		return ms, false
	}
	fx, fy := frame(ms, s)
	tx, ty := wantX2-2*fx, wantY2-2*fy
	var best []Monitor
	bestD := math.MaxInt
	for _, c := range candidates(base, s) {
		cx, cy := relCentre(c, s)
		if d := abs(cx-tx) + abs(cy-ty); d < bestD {
			best, bestD = c, d
		}
	}
	if best == nil {
		return ms, false
	}
	return best, true
}

// resized repairs the layout after monitor s changed size (mode, scale,
// rotation). old is s's rect before the change. It first keeps the edge s
// shared with a neighbour and its centre along that edge; if that breaks the
// rules, s goes to the nearest valid spot.
func resized(ms []Monitor, s int, old rect) ([]Monitor, bool) {
	if !ms[s].Positioned() {
		return ms, true
	}
	if valid(ms) {
		return ms, true
	}
	w, h := ms[s].LogicalSize()
	for _, i := range positioned(ms) {
		if i == s {
			continue
		}
		o := ms[i].rect()
		if !old.touches(o) {
			continue
		}
		t := clone(ms)
		cx, cy := old.x+(old.w-w)/2, old.y+(old.h-h)/2
		switch {
		case old.x+old.w == o.x: // s was left of o
			t[s].X, t[s].Y = o.x-w, cy
		case o.x+o.w == old.x:
			t[s].X, t[s].Y = o.x+o.w, cy
		case old.y+old.h == o.y: // s was above o
			t[s].X, t[s].Y = cx, o.y-h
		default:
			t[s].X, t[s].Y = cx, o.y+o.h
		}
		if valid(t) {
			return t, true
		}
	}
	return placeNear(ms, s, old.cx2(), old.cy2())
}

// edgeNeighbour is the monitor s shares the longest edge with, and whether
// they sit side by side (so s slides up and down along it).
func edgeNeighbour(ms []Monitor, s int) (int, bool) {
	r := ms[s].rect()
	best, bestLen, beside := -1, 0, false
	for _, i := range positioned(ms) {
		if i == s {
			continue
		}
		o := ms[i].rect()
		if !r.touches(o) {
			continue
		}
		if r.x+r.w == o.x || o.x+o.w == r.x {
			if l := min(r.y+r.h, o.y+o.h) - max(r.y, o.y); l > bestLen {
				best, bestLen, beside = i, l, true
			}
		} else if l := min(r.x+r.w, o.x+o.w) - max(r.x, o.x); l > bestLen {
			best, bestLen, beside = i, l, false
		}
	}
	return best, beside
}

// offsetStep is the fine-offset step in logical pixels.
const offsetStep = 40

// slide moves s along its shared edge by about step pixels (sign gives the
// direction), stopping at the spots where edges or centres line up. It returns
// false when the move would leave s detached or overlapping.
func slide(ms []Monitor, s, step int) ([]Monitor, bool) {
	n, beside := edgeNeighbour(ms, s)
	if n < 0 {
		return ms, false
	}
	r, o := ms[s].rect(), ms[n].rect()
	pos, lo, size, osize := r.y, o.y, r.h, o.h
	if !beside {
		pos, lo, size, osize = r.x, o.x, r.w, o.w
	}
	target := pos + step
	// Stops: start edges, centres, end edges lined up.
	for _, stop := range []int{lo, lo + (osize-size)/2, lo + osize - size} {
		if (step > 0 && stop > pos && stop < target) || (step < 0 && stop < pos && stop > target) {
			target = stop
		}
	}
	t := clone(ms)
	if beside {
		t[s].Y = target
	} else {
		t[s].X = target
	}
	if !valid(t) {
		return ms, false
	}
	return t, true
}

// offsetText describes where s sits along its shared edge.
func offsetText(ms []Monitor, s int) string {
	n, beside := edgeNeighbour(ms, s)
	if n < 0 {
		return "—"
	}
	r, o := ms[s].rect(), ms[n].rect()
	name := ms[n].Label()
	if beside {
		switch {
		case abs(r.cy2()-o.cy2()) <= 1:
			return "centred on " + name
		case r.y == o.y:
			return "top aligned with " + name
		case r.y+r.h == o.y+o.h:
			return "bottom aligned with " + name
		}
		d := (r.cy2() - o.cy2()) / 2
		if d < 0 {
			return fmt.Sprintf("%d px higher than centre", -d)
		}
		return fmt.Sprintf("%d px lower than centre", d)
	}
	switch {
	case abs(r.cx2()-o.cx2()) <= 1:
		return "centred on " + name
	case r.x == o.x:
		return "left aligned with " + name
	case r.x+r.w == o.x+o.w:
		return "right aligned with " + name
	}
	d := (r.cx2() - o.cx2()) / 2
	if d < 0 {
		return fmt.Sprintf("%d px left of centre", -d)
	}
	return fmt.Sprintf("%d px right of centre", d)
}

// rightOfAll is a spot for s to the right of the layout, centred on the
// rightmost monitor (used when a monitor is switched on).
func rightOfAll(ms []Monitor, s int) (int, int) {
	best := -1
	for _, i := range positioned(ms) {
		if i != s && (best < 0 || ms[i].rect().x+ms[i].rect().w > ms[best].rect().x+ms[best].rect().w) {
			best = i
		}
	}
	if best < 0 {
		return 0, 0
	}
	return against(ms[s].rect(), ms[best].rect(), sideRight)
}

// normalize moves the layout so its top-left corner is at 0,0.
func normalize(ms []Monitor) {
	x, y := frame(ms, -1)
	for i := range ms {
		ms[i].X -= x
		ms[i].Y -= y
	}
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// drop is where monitor s lands when dragged to top-left x, y: the nearest
// valid spot, against a side of another monitor (sliding along it, pulled to
// lined-up edges and centres within snap px) or between two. It returns false
// when there is no valid spot at all.
func drop(ms []Monitor, s, x, y, snap int) ([]Monitor, bool) {
	if !ms[s].Positioned() {
		return ms, false
	}
	if len(positioned(ms)) == 1 {
		return clone(ms), true
	}
	base, ok := without(ms, s)
	if !ok {
		return ms, false
	}
	w, h := ms[s].LogicalSize()
	cands := candidates(base, s)
	for _, o := range positioned(base) {
		if o == s {
			continue
		}
		r := base[o].rect()
		ys := alongEdge(y, h, r.y, r.h, snap)
		xs := alongEdge(x, w, r.x, r.w, snap)
		for _, p := range [][2]int{{r.x - w, ys}, {r.x + r.w, ys}, {xs, r.y - h}, {xs, r.y + r.h}} {
			t := clone(base)
			t[s].X, t[s].Y = p[0], p[1]
			if valid(t) {
				cands = append(cands, t)
			}
		}
	}
	var best []Monitor
	bestD := math.MaxInt
	for _, c := range cands {
		if d := abs(c[s].X-x) + abs(c[s].Y-y); d < bestD {
			best, bestD = c, d
		}
	}
	if best == nil {
		return ms, false
	}
	return best, true
}

// alongEdge keeps a span (pos, size) touching another (lo, osize) and pulls it
// onto a lined-up start, centre or end within snap.
func alongEdge(pos, size, lo, osize, snap int) int {
	pos = max(lo-size+1, min(lo+osize-1, pos))
	for _, stop := range []int{lo + (osize-size)/2, lo, lo + osize - size} {
		if abs(pos-stop) <= snap {
			return stop
		}
	}
	return pos
}

// unmirror lets mirroring monitor i show its own desktop again: where it
// was before it mirrored if that spot is free, else in the free spot
// nearest to it, else to the right of the rest.
func unmirror(ms []Monitor, i int) ([]Monitor, bool) {
	t := clone(ms)
	t[i].MirrorOf = ""
	if valid(t) {
		return t, true
	}
	r := t[i].rect()
	if u, ok := placeNear(t, i, r.cx2(), r.cy2()); ok && valid(u) {
		return u, true
	}
	t[i].X, t[i].Y = rightOfAll(t, i)
	return t, valid(t)
}

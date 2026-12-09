package display

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// The layout file (~/.config/hypr/monitor-layout.lua) keeps one layout per
// set of connected monitors ("desk"). monitors.lua applies the set whose
// monitors are exactly the ones connected:
//
//	return { sets = {
//	  {
//	    ["BOE 0x06DF"] = { mode = "1920x1080@60.01", x = 0, y = 1080, scale = 1.5, transform = 0 },
//	    ["Philips ... 0x00001EDE"] = { mode = "1920x1080@60.00", x = 780, y = 0, scale = 1, transform = 0 },
//	  },
//	} }
//
// A monitor that is off has { disabled = true }; one that mirrors another has
// mirror = "<description>". The older hyprlayout file, a single table keyed
// by description (no mode), is read as one set.
//
// Only jos display writes the file, one monitor per line, so it is read back
// line by line rather than with a Lua parser.

// Placement is one monitor's saved state within a set.
type Placement struct {
	Mode      string // "1920x1080@60.01", "" = preferred
	X, Y      int
	Scale     float64
	Transform int
	Mirror    string
	Disabled  bool
}

// Set maps monitor descriptions to their placement.
type Set map[string]Placement

func (s Set) key() string {
	d := make([]string, 0, len(s))
	for k := range s {
		d = append(d, k)
	}
	return setKey(d)
}

// setKey names a set of monitors regardless of order.
func setKey(descs []string) string {
	s := append([]string(nil), descs...)
	sort.Strings(s)
	return strings.Join(s, "\x00")
}

// deskKey is the key of every connected monitor, on or off.
func deskKey(ms []Monitor) string {
	d := make([]string, len(ms))
	for i, m := range ms {
		d[i] = m.Desc
	}
	return setKey(d)
}

// Store is the whole layout file, most recently saved set first.
type Store struct{ Sets []Set }

// Find returns the set saved for exactly these monitors, or nil.
func (st Store) Find(key string) Set {
	for _, s := range st.Sets {
		if s.key() == key {
			return s
		}
	}
	return nil
}

// home is the last saved placement of monitor desc showing its own
// desktop: from the set for this desk first, then from any other set.
func (st Store) home(desk, desc string) (Placement, bool) {
	sets := st.Sets
	if s := st.Find(desk); s != nil {
		sets = append([]Set{s}, sets...)
	}
	for _, s := range sets {
		if p, ok := s[desc]; ok && !p.Disabled && p.Mirror == "" && p.Scale > 0 {
			return p, true
		}
	}
	return Placement{}, false
}

// Put saves s, replacing the entry for the same monitors, and moves it first.
func (st *Store) Put(s Set) {
	out := []Set{s}
	for _, o := range st.Sets {
		if o.key() != s.key() {
			out = append(out, o)
		}
	}
	st.Sets = out
}

// setFrom builds the saved form of a layout.
func setFrom(ms []Monitor) Set {
	s := Set{}
	for _, m := range ms {
		if !m.Enabled {
			s[m.Desc] = Placement{Disabled: true}
			continue
		}
		s[m.Desc] = Placement{Mode: m.Mode.Text, X: m.X, Y: m.Y, Scale: m.Scale,
			Transform: m.Transform, Mirror: m.MirrorOf}
	}
	return s
}

// applySet changes ms the way monitors.lua would with set s.
func applySet(ms []Monitor, s Set) {
	for i := range ms {
		p, ok := s[ms[i].Desc]
		if !ok {
			continue
		}
		m := &ms[i]
		if p.Disabled {
			m.Enabled = false
			continue
		}
		m.Enabled = true
		m.X, m.Y, m.Transform, m.MirrorOf = p.X, p.Y, p.Transform, p.Mirror
		if p.Scale > 0 {
			m.Scale = p.Scale
		}
		want := m.Preferred
		if md, ok := parseMode(p.Mode); ok {
			want = md
		}
		for _, md := range m.Modes {
			if md.same(want) {
				m.Mode = md
				break
			}
		}
	}
}

// matches reports whether the live monitors show set s.
func (s Set) matches(ms []Monitor) bool {
	if s.key() != deskKey(ms) {
		return false
	}
	for _, m := range ms {
		p := s[m.Desc]
		if p.Disabled || !m.Enabled {
			if p.Disabled != !m.Enabled {
				return false
			}
			continue
		}
		if p.Mirror != m.MirrorOf {
			return false
		}
		if p.Mirror != "" {
			continue // a mirror takes its picture from the other monitor
		}
		if p.Transform != m.Transform || (p.Scale > 0 && math.Abs(p.Scale-m.Scale) > 0.01) {
			return false
		}
		if md, ok := parseMode(p.Mode); ok && !md.same(m.Mode) {
			return false
		}
		if p.X != m.X || p.Y != m.Y {
			return false
		}
	}
	return true
}

var (
	entryRe = regexp.MustCompile(`^\s*\["((?:[^"\\]|\\.)*)"\]\s*=\s*\{(.*)\}\s*,?\s*(--.*)?$`)
	fieldRe = regexp.MustCompile(`(\w+)\s*=\s*("(?:[^"\\]|\\.)*"|[^,\s}]+)`)
	openRe  = regexp.MustCompile(`^\s*\{\s*(--.*)?$`)
	closeRe = regexp.MustCompile(`^\s*\}\s*,?\s*$`)
	setsRe  = regexp.MustCompile(`\bsets\s*=\s*\{`)
)

func parsePlacement(body string) Placement {
	var p Placement
	for _, f := range fieldRe.FindAllStringSubmatch(body, -1) {
		v := f[2]
		str := v
		if strings.HasPrefix(v, `"`) {
			str = luaUnquote(strings.Trim(v, `"`))
		}
		switch f[1] {
		case "mode":
			p.Mode = str
		case "x":
			p.X, _ = strconv.Atoi(v)
		case "y":
			p.Y, _ = strconv.Atoi(v)
		case "scale":
			p.Scale, _ = strconv.ParseFloat(v, 64)
		case "transform":
			p.Transform, _ = strconv.Atoi(v)
		case "mirror":
			p.Mirror = str
		case "disabled":
			p.Disabled = v == "true"
		}
	}
	return p
}

// parseStore reads the layout file, new or old format.
func parseStore(data []byte) Store {
	text := string(data)
	lines := strings.Split(text, "\n")
	if !setsRe.MatchString(text) {
		// hyprlayout's format: one table keyed by description.
		s := Set{}
		for _, l := range lines {
			if m := entryRe.FindStringSubmatch(l); m != nil {
				s[luaUnquote(m[1])] = parsePlacement(m[2])
			}
		}
		if len(s) == 0 {
			return Store{}
		}
		return Store{Sets: []Set{s}}
	}
	var st Store
	var cur Set
	for _, l := range lines {
		switch {
		case openRe.MatchString(l):
			cur = Set{}
		case entryRe.MatchString(l) && cur != nil:
			m := entryRe.FindStringSubmatch(l)
			cur[luaUnquote(m[1])] = parsePlacement(m[2])
		case closeRe.MatchString(l) && cur != nil:
			if len(cur) > 0 {
				st.Sets = append(st.Sets, cur)
			}
			cur = nil
		}
	}
	return st
}

const storeHeader = `-- Written by jos display: one monitor layout per set of connected monitors.
-- Read by /usr/share/just-os/hypr/monitors.lua. Change it with jos display.
return { sets = {
`

func formatStore(st Store) []byte {
	var b strings.Builder
	b.WriteString(storeHeader)
	for _, s := range st.Sets {
		descs := make([]string, 0, len(s))
		for d := range s {
			descs = append(descs, d)
		}
		sort.Strings(descs)
		b.WriteString("  {\n")
		for _, d := range descs {
			p := s[d]
			fmt.Fprintf(&b, "    [%s] = { ", luaQuote(d))
			if p.Disabled {
				b.WriteString("disabled = true },\n")
				continue
			}
			if p.Mode != "" {
				fmt.Fprintf(&b, "mode = %s, ", luaQuote(p.Mode))
			}
			fmt.Fprintf(&b, "x = %d, y = %d", p.X, p.Y)
			if p.Scale > 0 {
				fmt.Fprintf(&b, ", scale = %s", strconv.FormatFloat(p.Scale, 'f', -1, 64))
			}
			fmt.Fprintf(&b, ", transform = %d", p.Transform)
			if p.Mirror != "" {
				fmt.Fprintf(&b, ", mirror = %s", luaQuote(p.Mirror))
			}
			b.WriteString(" },\n")
		}
		b.WriteString("  },\n")
	}
	b.WriteString("} }\n")
	return []byte(b.String())
}

// ---- workspace pins (monitor-workspaces.lua), hyprlayout's format ----
//
//	return {
//	  { ["Dell ..."] = 2, ["BOE ..."] = 1 },
//	}
//
// One line per set of monitors that are on and not mirroring (the list
// hl.get_monitors() gives), each with the workspace it opens (0 = none).

type pins map[string]int

const workspacesHeader = "-- Written by jos display; set workspaces there (a, Workspace) instead of editing this.\n" +
	"-- One line per monitor set: every monitor in the set, with the workspace it\n" +
	"-- opens (0 = none). Read by monitors.lua.\n" +
	"return {\n"

var (
	pinSetRe = regexp.MustCompile(`^\s*\{(.*)\},?\s*$`)
	pinRe    = regexp.MustCompile(`\["((?:[^"\\]|\\.)*)"\]\s*=\s*(\d+)`)
)

func parseWorkspaces(data []byte) []pins {
	var sets []pins
	for _, line := range strings.Split(string(data), "\n") {
		m := pinSetRe.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		p := pins{}
		for _, kv := range pinRe.FindAllStringSubmatch(m[1], -1) {
			ws, _ := strconv.Atoi(kv[2])
			p[luaUnquote(kv[1])] = ws
		}
		if len(p) > 0 {
			sets = append(sets, p)
		}
	}
	return sets
}

func formatWorkspaces(sets []pins) []byte {
	var keys []string
	byKey := map[string]string{}
	for _, p := range sets {
		if !p.any() {
			continue
		}
		descs := p.descs()
		parts := make([]string, len(descs))
		for i, d := range descs {
			parts[i] = fmt.Sprintf("[%s] = %d", luaQuote(d), p[d])
		}
		k := setKey(descs)
		keys = append(keys, k)
		byKey[k] = "  { " + strings.Join(parts, ", ") + " },\n"
	}
	sort.Strings(keys)
	var b strings.Builder
	b.WriteString(workspacesHeader)
	for _, k := range keys {
		b.WriteString(byKey[k])
	}
	b.WriteString("}\n")
	return []byte(b.String())
}

func (p pins) any() bool {
	for _, ws := range p {
		if ws > 0 {
			return true
		}
	}
	return false
}

func (p pins) descs() []string {
	d := make([]string, 0, len(p))
	for k := range p {
		d = append(d, k)
	}
	sort.Strings(d)
	return d
}

// pinKey is the key workspace pins use: monitors on and not mirroring.
func pinKey(ms []Monitor) string {
	var d []string
	for _, m := range ms {
		if m.Positioned() {
			d = append(d, m.Desc)
		}
	}
	return setKey(d)
}

func pinsFor(sets []pins, key string) pins {
	for _, p := range sets {
		if setKey(p.descs()) == key {
			return p
		}
	}
	return nil
}

func withPins(sets []pins, p pins) []pins {
	key := setKey(p.descs())
	out := []pins{p}
	for _, o := range sets {
		if setKey(o.descs()) != key {
			out = append(out, o)
		}
	}
	return out
}

// luaQuote returns s as a double-quoted Lua string literal.
func luaQuote(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == '"' || c == '\\':
			b.WriteByte('\\')
			b.WriteByte(c)
		case c < 0x20 || c == 0x7f:
			fmt.Fprintf(&b, "\\%03d", c)
		default:
			b.WriteByte(c)
		}
	}
	b.WriteByte('"')
	return b.String()
}

// luaUnquote reverses luaQuote for the text between the quotes.
func luaUnquote(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] != '\\' || i+1 >= len(s) {
			b.WriteByte(s[i])
			continue
		}
		i++
		if s[i] >= '0' && s[i] <= '9' {
			j := i
			for j < len(s) && j < i+3 && s[j] >= '0' && s[j] <= '9' {
				j++
			}
			n, _ := strconv.Atoi(s[i:j])
			b.WriteByte(byte(n))
			i = j - 1
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// writeFileAtomic replaces path in one rename, so Hyprland never reads a
// half-written file.
func writeFileAtomic(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+"-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o644); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

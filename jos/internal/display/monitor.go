// Package display is the `jos display` TUI: where each monitor sits, its
// resolution, size (scale), brightness and on/off state. Layouts are saved
// per set of connected monitors in ~/.config/hypr/monitor-layout.lua, which
// the default monitors.lua reads.
package display

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
)

// Mode is one resolution and refresh rate a monitor offers.
type Mode struct {
	W, H int
	Hz   float64
	Text string // as Hyprland writes it, without "Hz": "1920x1080@60.01"
}

func parseMode(s string) (Mode, bool) {
	s = strings.TrimSuffix(strings.TrimSpace(s), "Hz")
	res, hz, ok := strings.Cut(s, "@")
	if !ok {
		return Mode{}, false
	}
	ws, hs, ok := strings.Cut(res, "x")
	if !ok {
		return Mode{}, false
	}
	w, e1 := strconv.Atoi(ws)
	h, e2 := strconv.Atoi(hs)
	f, e3 := strconv.ParseFloat(hz, 64)
	if e1 != nil || e2 != nil || e3 != nil || w <= 0 || h <= 0 {
		return Mode{}, false
	}
	return Mode{W: w, H: h, Hz: f, Text: s}, true
}

func modeOf(w, h int, hz float64) Mode {
	return Mode{W: w, H: h, Hz: hz, Text: fmt.Sprintf("%dx%d@%.2f", w, h, hz)}
}

// HzText is the refresh rate for the screen: 60 Hz, 59.94 Hz.
func (m Mode) HzText() string {
	if math.Abs(m.Hz-math.Round(m.Hz)) < 0.05 {
		return fmt.Sprintf("%d Hz", int(math.Round(m.Hz)))
	}
	return fmt.Sprintf("%.2f Hz", m.Hz)
}

func (m Mode) same(o Mode) bool {
	return m.W == o.W && m.H == o.H && math.Abs(m.Hz-o.Hz) < 0.05
}

// Monitor is one output: what Hyprland reports, and the draft being edited.
type Monitor struct {
	Name, Desc  string
	Make, Model string
	Mode        Mode   // current mode
	Modes       []Mode // offered modes, sorted; Preferred is one of them
	Preferred   Mode
	Scale       float64
	Transform   int // 0-3 quarter turns, 4-7 flipped
	X, Y        int
	Enabled     bool
	MirrorOf    string // description of the monitor shown, "" when extended
	Focused     bool
	Workspace   int // default workspace with this set of monitors, 0 none
}

// Internal reports whether the output is a laptop panel.
func (m Monitor) Internal() bool { return isInternal(m.Name) }

func isInternal(name string) bool {
	for _, p := range []string{"eDP", "LVDS", "DSI"} {
		if strings.HasPrefix(name, p) {
			return true
		}
	}
	return false
}

// Positioned reports whether the monitor takes part in the layout: on and
// not mirroring another one.
func (m Monitor) Positioned() bool { return m.Enabled && m.MirrorOf == "" }

// LogicalSize is the footprint in layout pixels: pixels divided by scale,
// width and height swapped for 90° and 270°.
func (m Monitor) LogicalSize() (int, int) {
	s := m.Scale
	if s <= 0 {
		s = 1
	}
	w := int(math.Round(float64(m.Mode.W) / s))
	h := int(math.Round(float64(m.Mode.H) / s))
	if m.Transform%2 == 1 {
		w, h = h, w
	}
	return w, h
}

// EDID makes that don't start with the brand people know them by.
var makeAliases = map[string]string{
	"Ancor Communications Inc":             "ASUS",
	"Goldstar Company Ltd":                 "LG",
	"Hewlett Packard":                      "HP",
	"Microstep":                            "MSI",
	"BNQ":                                  "BenQ",
	"Philips Consumer Electronics Company": "Philips",
}

// Label is a short name such as "Dell U2723QE" or "Laptop".
func (m Monitor) Label() string {
	if m.Internal() {
		return "Laptop"
	}
	brand, ok := makeAliases[m.Make]
	if !ok {
		if f := strings.Fields(m.Make); len(f) > 0 {
			brand = strings.TrimRight(f[0], ".,")
		}
	}
	model := strings.TrimSpace(m.Model)
	// Many EDIDs repeat the brand, or its short code, in the model name.
	if f := strings.Fields(model); len(f) > 1 && (strings.EqualFold(f[0], brand) ||
		(len(f[0]) == 3 && strings.HasPrefix(strings.ToUpper(brand), strings.ToUpper(f[0][:2])))) {
		model = strings.Join(f[1:], " ")
	}
	switch {
	case brand == "" && model == "":
		return m.Name
	case brand == "":
		return model
	case model == "":
		return brand
	}
	return brand + " " + model
}

// scaleSteps lists scales Hyprland accepts as given: multiples of 1/120
// (Wayland's fractional-scale unit) that divide the mode into whole logical
// pixels. Only round-looking ones are offered (steps of 5 %, 1/8 or 1/3),
// from 50 % to 300 %.
func scaleSteps(w, h int) []float64 {
	var out []float64
	for n := 60; n <= 360; n++ {
		if (w*120)%n != 0 || (h*120)%n != 0 {
			continue
		}
		if n%6 == 0 || n%15 == 0 || n%40 == 0 {
			out = append(out, float64(n)/120)
		}
	}
	return out
}

// ScaleSteps is scaleSteps for the monitor's current mode, with the current
// scale kept in the list even when it is not a round one.
func (m Monitor) ScaleSteps() []float64 {
	steps := scaleSteps(m.Mode.W, m.Mode.H)
	for _, s := range steps {
		if math.Abs(s-m.Scale) < 0.005 {
			return steps
		}
	}
	if validScale(m.Mode.W, m.Mode.H, m.Scale) {
		steps = append(steps, m.Scale)
		sort.Float64s(steps)
	}
	return steps
}

// validScale reports whether Hyprland takes scale s as given for a w x h mode.
func validScale(w, h int, s float64) bool {
	n := math.Round(s * 120)
	if s <= 0 || math.Abs(n-s*120) > 0.05 {
		return false
	}
	return (w*120)%int(n) == 0 && (h*120)%int(n) == 0
}

// cleanScale snaps a reported scale (1.33333) to the 1/120 step it stands for.
func cleanScale(s float64) float64 { return math.Round(s*120) / 120 }

// nearestScale is the valid step closest to s for a w x h mode.
func nearestScale(w, h int, s float64) float64 {
	if validScale(w, h, s) {
		return s
	}
	best, bd := 1.0, math.Inf(1)
	for n := 60; n <= 480; n++ {
		if (w*120)%n == 0 && (h*120)%n == 0 {
			if d := math.Abs(float64(n)/120 - s); d < bd {
				best, bd = float64(n)/120, d
			}
		}
	}
	return best
}

// Percent shows a scale as a size: 1.5 -> "150 %", 4/3 -> "133 %".
func Percent(s float64) string { return fmt.Sprintf("%d %%", int(math.Round(s*100))) }

var transformNames = []string{
	"normal", "90°", "180°", "270°",
	"flipped", "flipped 90°", "flipped 180°", "flipped 270°",
}

func transformName(t int) string {
	if t < 0 || t >= len(transformNames) {
		return fmt.Sprintf("transform %d", t)
	}
	return transformNames[t]
}

// hyprMon is one entry of `hyprctl monitors all -j`.
type hyprMon struct {
	ID             int      `json:"id"`
	Name           string   `json:"name"`
	Description    string   `json:"description"`
	Make           string   `json:"make"`
	Model          string   `json:"model"`
	Width          int      `json:"width"`
	Height         int      `json:"height"`
	RefreshRate    float64  `json:"refreshRate"`
	X              int      `json:"x"`
	Y              int      `json:"y"`
	Scale          float64  `json:"scale"`
	Transform      int      `json:"transform"`
	Focused        bool     `json:"focused"`
	Disabled       bool     `json:"disabled"`
	MirrorOf       string   `json:"mirrorOf"`
	AvailableModes []string `json:"availableModes"`
}

// parseMonitors turns hyprctl JSON into Monitors, mirror ids resolved to
// descriptions, sorted left to right (positioned ones first).
func parseMonitors(data []byte) ([]Monitor, error) {
	var raw []hyprMon
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("reading hyprctl monitors: %w", err)
	}
	byID, byName := map[int]string{}, map[string]string{}
	for _, r := range raw {
		byID[r.ID], byName[r.Name] = r.Description, r.Description
	}
	var out []Monitor
	for _, r := range raw {
		m := Monitor{Name: r.Name, Desc: r.Description, Make: r.Make, Model: r.Model,
			Mode: modeOf(r.Width, r.Height, r.RefreshRate), Scale: cleanScale(r.Scale),
			Transform: r.Transform, X: r.X, Y: r.Y, Enabled: !r.Disabled, Focused: r.Focused}
		if r.MirrorOf != "" && r.MirrorOf != "none" {
			if id, err := strconv.Atoi(r.MirrorOf); err == nil {
				m.MirrorOf = byID[id]
			} else {
				m.MirrorOf = byName[r.MirrorOf] // in case it is given by name
			}
		}
		seen := map[string]bool{}
		for i, s := range r.AvailableModes {
			md, ok := parseMode(s)
			if !ok || seen[md.Text] {
				continue
			}
			seen[md.Text] = true
			if i == 0 {
				m.Preferred = md
			}
			m.Modes = append(m.Modes, md)
		}
		// Use the offered mode's own text for the current one, so it round-trips.
		found := false
		for _, md := range m.Modes {
			if md.same(m.Mode) {
				m.Mode, found = md, true
				break
			}
		}
		if !found && m.Mode.W > 0 {
			m.Modes = append(m.Modes, m.Mode)
		}
		if m.Mode.W == 0 { // an off monitor may report no mode
			m.Mode = m.Preferred
		}
		if m.Scale <= 0 {
			m.Scale = 1
		}
		sortModes(m.Modes)
		out = append(out, m)
	}
	sortMonitors(out)
	return out, nil
}

// sortModes: biggest resolution first, then highest refresh rate.
func sortModes(ms []Mode) {
	sort.SliceStable(ms, func(i, j int) bool {
		a, b := ms[i], ms[j]
		if a.W*a.H != b.W*b.H {
			return a.W*a.H > b.W*b.H
		}
		if a.W != b.W {
			return a.W > b.W
		}
		return a.Hz > b.Hz
	})
}

// sortMonitors puts positioned monitors first, left to right, then the rest.
func sortMonitors(ms []Monitor) {
	sort.SliceStable(ms, func(i, j int) bool {
		a, b := ms[i], ms[j]
		if a.Positioned() != b.Positioned() {
			return a.Positioned()
		}
		if a.X != b.X {
			return a.X < b.X
		}
		return a.Y < b.Y
	})
}

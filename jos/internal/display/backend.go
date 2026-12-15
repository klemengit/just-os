package display

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
)

// Backend is everything the UI needs from the system.
type Backend interface {
	Monitors() ([]Monitor, error)
	// ReadFile and WriteFile reach the files in ~/.config/hypr.
	ReadFile(name string) ([]byte, bool, error)
	WriteFile(name string, data []byte) error
	// Reload makes Hyprland read its config again (monitors.lua applies the
	// saved layout for the connected set).
	Reload() error
	// Live sets these monitors right now, without saving anything.
	Live(ms []Monitor) error
	MoveWorkspace(ws int, desc string) error
	// Mirror runs jos-mirror (wl-mirror copy of the laptop screen; it toggles).
	Mirror() error
	// MirrorActive: the jos-mirror state file exists.
	MirrorActive() bool
	Raise() error                      // focus our own window again after a monitor change
	Brightness(m Monitor) (int, error) // slow for external monitors
	SetBrightness(m Monitor, pct int) error
}

const (
	layoutFile     = "monitor-layout.lua"
	workspacesFile = "monitor-workspaces.lua"
)

// Hypr is the real backend: hyprctl, brightnessctl, ddcutil.
type Hypr struct {
	dir    string
	hasBL  bool
	hasDDC bool

	ddc   sync.Mutex // one ddcutil at a time
	mu    sync.Mutex
	buses map[string]string // connector -> i2c bus number
	max   map[string]int    // DDC brightness maximum per connector
	found bool              // bus map read this run
}

func NewHypr() *Hypr {
	home, _ := os.UserHomeDir()
	_, e1 := exec.LookPath("brightnessctl")
	_, e2 := exec.LookPath("ddcutil")
	return &Hypr{dir: filepath.Join(home, ".config", "hypr"), hasBL: e1 == nil, hasDDC: e2 == nil,
		buses: map[string]string{}, max: map[string]int{}}
}

func (h *Hypr) Monitors() ([]Monitor, error) {
	out, err := exec.Command("hyprctl", "monitors", "all", "-j").Output()
	if err != nil {
		return nil, errors.New("hyprctl monitors failed (is Hyprland running?)")
	}
	return parseMonitors(out)
}

func (h *Hypr) ReadFile(name string) ([]byte, bool, error) {
	b, err := os.ReadFile(filepath.Join(h.dir, name))
	if errors.Is(err, os.ErrNotExist) {
		return nil, false, nil
	}
	return b, err == nil, err
}

func (h *Hypr) WriteFile(name string, data []byte) error {
	return writeFileAtomic(filepath.Join(h.dir, name), data)
}

func (h *Hypr) Reload() error {
	out, err := exec.Command("hyprctl", "reload").CombinedOutput()
	if err != nil {
		return fmt.Errorf("hyprctl reload: %v %s", err, strings.TrimSpace(string(out)))
	}
	if out, err := exec.Command("hyprctl", "configerrors").Output(); err == nil {
		if msg := strings.TrimSpace(string(out)); msg != "" {
			first, _, _ := strings.Cut(msg, "\n")
			return fmt.Errorf("hyprland config error: %s", first)
		}
	}
	return nil
}

// mirrorState is the file jos-mirror keeps while its mirror is on.
func mirrorState() string {
	d := os.Getenv("XDG_RUNTIME_DIR")
	if d == "" {
		d = "/tmp"
	}
	return filepath.Join(d, "jos-mirror")
}

func (h *Hypr) MirrorActive() bool {
	_, err := os.Stat(mirrorState())
	return err == nil
}

func (h *Hypr) Mirror() error {
	out, err := exec.Command("jos-mirror").CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if msg == "" {
			msg = err.Error()
		}
		return errors.New(msg)
	}
	return nil
}

// ruleLua is the hl.monitor call for m as it is now.
func ruleLua(m Monitor) string {
	out := luaQuote("desc:" + m.Desc)
	if !m.Enabled {
		return fmt.Sprintf("hl.monitor({ output = %s, disabled = true })", out)
	}
	pos := fmt.Sprintf("%dx%d", m.X, m.Y)
	mirror := ""
	if m.MirrorOf != "" {
		pos, mirror = "auto", "desc:"+m.MirrorOf
	}
	return fmt.Sprintf("hl.monitor({ output = %s, mode = %s, position = %s, scale = %s, transform = %d, mirror = %s })",
		out, luaQuote(m.Mode.Text), luaQuote(pos), strconv.FormatFloat(m.Scale, 'f', -1, 64), m.Transform, luaQuote(mirror))
}

func (h *Hypr) Live(ms []Monitor) error {
	for _, m := range ms {
		out, err := exec.Command("hyprctl", "eval", ruleLua(m)).CombinedOutput()
		msg := strings.TrimSpace(string(out))
		if err != nil || (msg != "" && msg != "ok") {
			return fmt.Errorf("setting %s: %v %s", m.Label(), err, msg)
		}
	}
	return nil
}

// MoveWorkspace moves an open workspace to a monitor. A workspace that isn't
// open is left alone: its rule places it when it opens.
func (h *Hypr) MoveWorkspace(ws int, desc string) error {
	out, err := exec.Command("hyprctl", "-j", "workspaces").Output()
	if err != nil {
		return fmt.Errorf("hyprctl workspaces: %w", err)
	}
	var open []struct {
		ID int `json:"id"`
	}
	if err := json.Unmarshal(out, &open); err != nil {
		return err
	}
	found := false
	for _, w := range open {
		found = found || w.ID == ws
	}
	if !found {
		return nil
	}
	arg := fmt.Sprintf("hl.dsp.workspace.move({ workspace = %s, monitor = %s })",
		luaQuote(strconv.Itoa(ws)), luaQuote("desc:"+desc))
	out, err = exec.Command("hyprctl", "dispatch", arg).CombinedOutput()
	if msg := strings.TrimSpace(string(out)); err != nil || msg != "ok" {
		return fmt.Errorf("moving workspace %d: %v %s", ws, err, msg)
	}
	return nil
}

// ---- brightness ----

// errNoDDC: the monitor does not answer DDC/CI.
var errNoDDC = errors.New("not supported")

func (h *Hypr) Brightness(m Monitor) (int, error) {
	if m.Internal() {
		if !h.hasBL {
			return 0, errors.New("brightnessctl missing")
		}
		out, err := exec.Command("brightnessctl", "-c", "backlight", "-m").Output()
		if err != nil {
			return 0, errors.New("no backlight")
		}
		return parseBL(string(out))
	}
	if !h.hasDDC {
		return 0, errors.New("ddcutil missing")
	}
	bus, err := h.bus(m)
	if err != nil {
		return 0, err
	}
	h.ddc.Lock()
	out, err := exec.Command("ddcutil", "--bus", bus, "getvcp", "10", "--brief").Output()
	h.ddc.Unlock()
	cur, mx, perr := parseVCP(string(out))
	if err != nil || perr != nil {
		h.forget(m)
		return 0, errNoDDC
	}
	h.mu.Lock()
	h.max[m.Name] = mx
	h.mu.Unlock()
	return (cur*100 + mx/2) / mx, nil
}

func (h *Hypr) SetBrightness(m Monitor, pct int) error {
	pct = max(0, min(100, pct))
	if m.Internal() {
		pct = max(1, pct) // 0 % can turn the panel fully black
		return exec.Command("brightnessctl", "-c", "backlight", "-m", "set", fmt.Sprintf("%d%%", pct)).Run()
	}
	bus, err := h.bus(m)
	if err != nil {
		return err
	}
	h.mu.Lock()
	mx := h.max[m.Name]
	h.mu.Unlock()
	if mx == 0 {
		mx = 100
	}
	h.ddc.Lock()
	defer h.ddc.Unlock()
	return exec.Command("ddcutil", "--bus", bus, "--noverify", "setvcp", "10", strconv.Itoa(pct*mx/100)).Run()
}

// parseBL reads "dev,class,cur,pct%,max" from brightnessctl -m.
func parseBL(s string) (int, error) {
	line, _, _ := strings.Cut(strings.TrimSpace(s), "\n")
	f := strings.Split(line, ",")
	if len(f) < 4 {
		return 0, errors.New("no backlight")
	}
	return strconv.Atoi(strings.TrimSuffix(f[3], "%"))
}

// parseVCP reads "VCP 10 C 50 100" from ddcutil getvcp --brief.
func parseVCP(s string) (int, int, error) {
	f := strings.Fields(s)
	if len(f) < 5 || f[0] != "VCP" || f[2] != "C" {
		return 0, 0, errNoDDC
	}
	cur, e1 := strconv.Atoi(f[3])
	mx, e2 := strconv.Atoi(f[4])
	if e1 != nil || e2 != nil || mx <= 0 {
		return 0, 0, errNoDDC
	}
	return cur, mx, nil
}

// parseDetect maps DRM connectors (HDMI-A-1) to i2c bus numbers from
// `ddcutil detect --brief`.
func parseDetect(out string) map[string]string {
	m := map[string]string{}
	bus := ""
	for _, l := range strings.Split(out, "\n") {
		l = strings.TrimSpace(l)
		switch {
		case strings.HasPrefix(l, "I2C bus:"):
			bus = l[strings.LastIndex(l, "i2c-")+4:]
		case strings.HasPrefix(l, "DRM connector:") && bus != "":
			c := l[strings.LastIndex(l, " ")+1:]
			if i := strings.Index(c, "-"); i >= 0 && strings.HasPrefix(c, "card") { // card1-HDMI-A-1
				c = c[i+1:]
			}
			m[c] = bus
			bus = ""
		case l == "":
			bus = ""
		}
	}
	return m
}

// busCache keeps connector -> bus between runs (detect takes seconds):
// one "connector<TAB>description<TAB>bus" line each.
func busCache() string {
	d := os.Getenv("XDG_RUNTIME_DIR")
	if d == "" {
		d = os.TempDir()
	}
	return filepath.Join(d, "jos-ddc-buses")
}

func (h *Hypr) bus(m Monitor) (string, error) {
	h.mu.Lock()
	b, ok := h.buses[m.Name]
	h.mu.Unlock()
	if ok {
		return b, nil
	}
	if data, err := os.ReadFile(busCache()); err == nil {
		for _, l := range strings.Split(string(data), "\n") {
			f := strings.Split(l, "\t")
			if len(f) == 3 && f[0] == m.Name && f[1] == m.Desc {
				h.mu.Lock()
				h.buses[m.Name] = f[2]
				h.mu.Unlock()
				return f[2], nil
			}
		}
	}
	h.ddc.Lock()
	h.mu.Lock()
	done := h.found
	h.mu.Unlock()
	if !done {
		out, err := exec.Command("ddcutil", "--skip-ddc-checks", "detect", "--brief").Output()
		h.mu.Lock()
		h.found = true
		if err == nil {
			for c, bus := range parseDetect(string(out)) {
				h.buses[c] = bus
			}
		}
		h.mu.Unlock()
	}
	h.ddc.Unlock()
	h.mu.Lock()
	b, ok = h.buses[m.Name]
	h.mu.Unlock()
	if !ok {
		return "", errNoDDC
	}
	h.saveBus(m, b)
	return b, nil
}

func (h *Hypr) saveBus(m Monitor, bus string) {
	var keep []string
	if data, err := os.ReadFile(busCache()); err == nil {
		for _, l := range strings.Split(string(data), "\n") {
			if l != "" && !strings.HasPrefix(l, m.Name+"\t") {
				keep = append(keep, l)
			}
		}
	}
	keep = append(keep, m.Name+"\t"+m.Desc+"\t"+bus)
	_ = os.WriteFile(busCache(), []byte(strings.Join(keep, "\n")+"\n"), 0o600)
}

// forget drops a cached bus that stopped answering, so the next try detects again.
func (h *Hypr) forget(m Monitor) {
	h.mu.Lock()
	delete(h.buses, m.Name)
	h.mu.Unlock()
	data, err := os.ReadFile(busCache())
	if err != nil {
		return
	}
	var keep []string
	for _, l := range strings.Split(string(data), "\n") {
		if l != "" && !strings.HasPrefix(l, m.Name+"\t") {
			keep = append(keep, l)
		}
	}
	_ = os.WriteFile(busCache(), []byte(strings.Join(keep, "\n")+"\n"), 0o600)
}

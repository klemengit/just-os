package power

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/godbus/dbus/v5"
)

const supplyDir = "/sys/class/power_supply"

// limitFile holds the saved charge limit; the udev rule from install step
// 75-charge-limit.sh re-applies it at boot. Group wheel may write it.
const limitFile = "/etc/just-os/charge-limit"

type target struct {
	dest  string
	path  dbus.ObjectPath
	iface string
}

var targets = []target{
	{"org.freedesktop.UPower.PowerProfiles", "/org/freedesktop/UPower/PowerProfiles", "org.freedesktop.UPower.PowerProfiles"},
	{"net.hadess.PowerProfiles", "/net/hadess/PowerProfiles", "net.hadess.PowerProfiles"},
}

var order = []string{"power-saver", "balanced", "performance"}

// Sys reads sysfs and talks to power-profiles-daemon over the system D-Bus.
type Sys struct {
	bus *dbus.Conn
	tg  *target // the name that answered last time
}

func NewSys() *Sys {
	bus, _ := dbus.SystemBus() // nil bus: the profile part shows "not running"
	return &Sys{bus: bus}
}

func (s *Sys) Snapshot() (State, error) {
	st := State{Bat: readBattery()}
	s.readProfiles(&st)
	return st, nil
}

func (s *Sys) readProfiles(st *State) {
	if s.bus == nil {
		return
	}
	try := targets
	if s.tg != nil {
		try = []target{*s.tg}
	}
	for i := range try {
		t := try[i]
		o := s.bus.Object(t.dest, t.path)
		v, err := o.GetProperty(t.iface + ".ActiveProfile")
		if err != nil {
			continue
		}
		active, _ := v.Value().(string)
		var have []string
		if pv, err := o.GetProperty(t.iface + ".Profiles"); err == nil {
			list, _ := pv.Value().([]map[string]dbus.Variant)
			for _, e := range list {
				if n, ok := e["Profile"].Value().(string); ok {
					have = append(have, n)
				}
			}
		}
		for _, n := range order {
			for _, h := range have {
				if h == n {
					st.Profiles = append(st.Profiles, n)
				}
			}
		}
		st.Daemon, st.Active = true, active
		s.tg = &t
		return
	}
	s.tg = nil
}

func (s *Sys) SetProfile(name string) error {
	if s.bus == nil || s.tg == nil {
		return errors.New("power-profiles-daemon not running")
	}
	t := s.tg
	return s.bus.Object(t.dest, t.path).Call("org.freedesktop.DBus.Properties.Set", 0,
		t.iface, "ActiveProfile", dbus.MakeVariant(name)).Err
}

func (s *Sys) SetLimit(pct int) error {
	bats, _ := filepath.Glob(filepath.Join(supplyDir, "BAT*"))
	if len(bats) == 0 {
		return errors.New("no battery")
	}
	return setLimit(bats[0], limitFile, pct)
}

// startFor returns the new start threshold for an end threshold: end-5, or the
// current start when it is already lower (never below 0). ThinkPads refuse a
// start at or above the end.
func startFor(end, curStart int) int {
	return max(0, min(curStart, end-5))
}

// setLimit writes the charge limit into the battery dir d and saves it in
// saved. Start goes first: lowering end below the old start would be refused.
func setLimit(d, saved string, pct int) error {
	if pct < 20 || pct > 100 {
		return fmt.Errorf("charge limit %d%% out of range", pct)
	}
	if cur, ok := readInt(d, "charge_control_start_threshold"); ok {
		if n := startFor(pct, int(cur)); n != int(cur) {
			if err := writeInt(d, "charge_control_start_threshold", n); err != nil {
				return err
			}
		}
	}
	if err := writeInt(d, "charge_control_end_threshold", pct); err != nil {
		return err
	}
	// the limit is set; a failed save only means it is lost at reboot
	if err := os.WriteFile(saved, []byte(fmt.Sprintln(pct)), 0o664); err != nil {
		return fmt.Errorf("set, but not saved for reboot: %w", err)
	}
	return nil
}

func writeInt(dir, name string, n int) error {
	return os.WriteFile(filepath.Join(dir, name), []byte(strconv.Itoa(n)), 0o644)
}

// ---- sysfs ----

func readStr(dir, name string) (string, bool) {
	b, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		return "", false
	}
	return strings.TrimSpace(string(b)), true
}

func readInt(dir, name string) (int64, bool) {
	s, ok := readStr(dir, name)
	if !ok {
		return 0, false
	}
	n, err := strconv.ParseInt(s, 10, 64)
	return n, err == nil
}

func readBattery() Battery {
	b := Battery{Percent: -1, Watts: -1, Seconds: -1, Health: -1, Cycles: -1, Limit: -1}
	bats, _ := filepath.Glob(filepath.Join(supplyDir, "BAT*"))
	if len(bats) > 0 {
		b.fillBattery(bats[0])
	}
	// mains: any non-battery supply of type Mains
	all, _ := filepath.Glob(filepath.Join(supplyDir, "*"))
	for _, d := range all {
		if t, _ := readStr(d, "type"); t == "Mains" {
			if on, ok := readInt(d, "online"); ok {
				b.ACKnown = true
				b.AC = b.AC || on == 1
			}
		}
	}
	return b
}

func (b *Battery) fillBattery(d string) {
	if p, _ := readInt(d, "present"); p == 0 {
		if _, ok := readInt(d, "present"); ok {
			return
		}
	}
	b.Present = true
	b.Status, _ = readStr(d, "status")
	if c, ok := readInt(d, "capacity"); ok {
		b.Percent = int(c)
	}
	if n, ok := readInt(d, "cycle_count"); ok && n >= 0 {
		b.Cycles = int(n)
	}
	if n, ok := readInt(d, "charge_control_end_threshold"); ok {
		b.Limit = int(n)
	}

	// energy_* (uWh, uW) or charge_* (uAh, uA)
	unit := "energy"
	rateName := "power_now"
	if _, ok := readInt(d, "energy_full"); !ok {
		unit, rateName = "charge", "current_now"
	}
	now, okNow := readInt(d, unit+"_now")
	full, okFull := readInt(d, unit+"_full")
	design, okDes := readInt(d, unit+"_full_design")
	rate, okRate := readInt(d, rateName)
	if b.Percent < 0 && okNow && okFull && full > 0 {
		b.Percent = int(now * 100 / full)
	}
	if okFull && okDes && design > 0 {
		b.Health = float64(full) * 100 / float64(design)
	}
	if okRate {
		if rate < 0 {
			rate = -rate
		}
		if unit == "energy" {
			b.Watts = float64(rate) / 1e6
		} else if v, ok := readInt(d, "voltage_now"); ok {
			b.Watts = float64(rate) * float64(v) / 1e12
		}
		if rate > 0 && okNow && okFull {
			switch b.Status {
			case "Discharging":
				b.Seconds = int(float64(now) / float64(rate) * 3600)
			case "Charging":
				b.Seconds = int(float64(max(full-now, 0)) / float64(rate) * 3600)
			}
		}
	}
}

// fmtDuration renders seconds as "1h 12m" or "35m".
func fmtDuration(sec int) string {
	d := time.Duration(sec) * time.Second
	h, m := int(d.Hours()), int(d.Minutes())%60
	if h == 0 {
		return fmt.Sprintf("%dm", m)
	}
	return fmt.Sprintf("%dh %02dm", h, m)
}

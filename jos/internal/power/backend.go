// Package power is the `jos power` TUI: battery state and power profile.
package power

// Battery is one reading of the battery. Fields that the system does not
// report hold their "unknown" value: -1 for numbers, empty for strings.
type Battery struct {
	Present bool
	Percent int     // 0-100
	Status  string  // Charging, Discharging, Full, Not charging
	Watts   float64 // power draw (or charge rate), -1 unknown
	Seconds int     // to empty or to full, -1 unknown
	Health  float64 // energy_full / energy_full_design in %, -1 unknown
	Cycles  int     // -1 unknown
	Limit   int     // charge_control_end_threshold in %, -1 not available
	ACKnown bool
	AC      bool // mains plugged in
}

// State is a snapshot of battery and power profile.
type State struct {
	Bat      Battery
	Daemon   bool     // power-profiles-daemon answers
	Profiles []string // in the order power-saver, balanced, performance
	Active   string
}

// Backend is everything the UI needs from the system.
type Backend interface {
	Snapshot() (State, error)
	SetProfile(name string) error
	SetLimit(pct int) error // charge limit in %, needs Battery.Limit >= 0
}

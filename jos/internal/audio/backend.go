// Package audio is the `jos audio` TUI: output and input devices of PipeWire,
// with volume, mute and the default device.
package audio

// Device is one sink (output) or source (input).
type Device struct {
	ID      int    // PipeWire node id, what wpctl takes
	Name    string // node.name, stable
	Label   string // friendly name shown in the list
	Percent int    // volume as wpctl shows it (cubic), 0-150
	Muted   bool
	Default bool
}

// State is a snapshot of all outputs and inputs, in a stable order.
type State struct {
	Sinks   []Device
	Sources []Device
}

// Backend is everything the UI needs from the system.
type Backend interface {
	Snapshot() (State, error)
	// Step changes the volume of node id by delta percent points (capped at 100).
	Step(id, delta int) error
	ToggleMute(id int) error
	SetDefault(id int) error
}

// master returns the default device of a list, or nil.
func master(l []Device) *Device {
	for i := range l {
		if l[i].Default {
			return &l[i]
		}
	}
	return nil
}

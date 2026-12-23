package bar

import "context"

const demoDefault = `// made-up default bar
{
  "expand-left": true,
  "expand-right": true,
  "modules-left": ["hyprland/workspaces", "custom/fill", "custom/idle", "custom/nightlight"],
  "modules-center": ["clock"],
  "modules-right": ["custom/updates", "custom/fill", "custom/nosleep", "tray", "custom/agents", "custom/vpn", "bluetooth", "network", "wireplumber", "backlight", "custom/recording", "battery"],
  "clock": { "format": "{:%H:%M}" },
  "tray": { "spacing": 8 },
  "custom/fill": { "format": " ", "expand": true },
  "custom/drives": { "exec": "jos drives --status" },
  "custom/top": { "format": "󰍛" }
}
`

// demoConfig is a user file in the old layout.
const demoConfig = `{
  // Bar layout
  "modules-left": ["hyprland/workspaces"],
  "modules-center": ["custom/idle", "custom/nightlight", "clock", "custom/pad", "custom/pad"],
  "modules-right": ["custom/nosleep", "custom/screenshot", "tray", "custom/agents", "custom/vpn", "bluetooth", "network", "wireplumber", "backlight", "custom/recording", "battery"],
  "include": ["/usr/share/just-os/waybar/config.jsonc"],
  "custom/screenshot": {
    "format": "󰄀",
    "tooltip-format": "Screenshot of an area",
    "on-click": "grim -g \"$(slurp)\" - | wl-copy"
  },
  "custom/notes": { "format": "󰎞", "on-click": "foot -e nvim ~/notes.md" }
}
`

// Demo is an in-memory backend: nothing is read, written or restarted.
type Demo struct{ files Files }

// NewDemo returns the demo system, with one icon new since the last time.
func NewDemo() *Demo {
	return &Demo{Files{
		Config:      []byte(demoConfig),
		Default:     []byte(demoDefault),
		ConfigPath:  "~/.config/waybar/config.jsonc",
		DefaultPath: "/usr/share/just-os/waybar/config.jsonc",
		Seen: []string{"custom/idle", "custom/nightlight", "custom/updates", "custom/nosleep", "tray",
			"custom/agents", "custom/vpn", "bluetooth", "network", "wireplumber", "backlight",
			"custom/recording", "battery", "custom/top"},
		HaveSeen: true,
	}}
}

// Load returns the files in memory.
func (d *Demo) Load() (Files, error) { return d.files, nil }

// Save keeps the config in memory.
func (d *Demo) Save(config []byte) error {
	d.files.Config = config
	return nil
}

// Remember does nothing.
func (d *Demo) Remember([]string) error { return nil }

// Pull, Changed and Commit are not used: the demo has no repo.
func (d *Demo) Pull(context.Context) string { return "" }

// Changed reports no change.
func (d *Demo) Changed() (bool, error) { return false, nil }

// Commit does nothing.
func (d *Demo) Commit(string) error { return nil }

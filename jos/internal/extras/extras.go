// Package extras reads which optional parts of just-os are switched on.
// `jos sync` writes the list (one name per line) to ~/.local/state/just-os/extras.
package extras

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// StatePath is the file `jos sync` writes the enabled extras to.
func StatePath() string {
	h, _ := os.UserHomeDir()
	return filepath.Join(h, ".local/state/just-os/extras")
}

// List returns the enabled extras (empty when the file is missing).
func List() []string {
	b, _ := os.ReadFile(StatePath())
	return strings.Fields(string(b))
}

// Enabled reports whether the extra name is switched on.
func Enabled(name string) bool { return slices.Contains(List(), name) }

// NotEnabled is the one line printed by a command whose extra is off.
func NotEnabled(name string) string {
	return "Not enabled: add " + name + " to the extras file in your personal repo"
}

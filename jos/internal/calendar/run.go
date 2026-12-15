package calendar

import (
	"fmt"
	"os"
	"slices"
	"time"

	tea "charm.land/bubbletea/v2"
)

// demoNow is the fixed instant of --demo: 09:00 in Ljubljana.
var demoNow = time.Date(2026, 12, 15, 8, 0, 0, 0, time.UTC)

// Run starts `jos calendar`. It returns the process exit code.
func Run(args []string, t0 time.Time) int {
	demo := os.Getenv("JOS_DEMO") != "" || slices.Contains(args, "--demo")
	once := slices.Contains(args, "--once")
	timing := slices.Contains(args, "--timing") || os.Getenv("JOS_TIMING") != ""

	now := time.Now
	local := localZone()
	var clocks []Zone
	if demo {
		now = func() time.Time { return demoNow }
		local = newZone("", "Europe/Ljubljana")
		if local.Loc == nil {
			local = Zone{Name: "Local", ID: "Local", Loc: time.UTC}
		}
		for _, id := range defaultZones {
			clocks = append(clocks, newZone(defaultNames[id], id))
		}
		clocks = withoutLocal(clocks, local)
	} else {
		clocks = loadClocks(local)
	}
	m := New(now, t0, local, clocks)

	if once {
		fmt.Println(m.Render(72, 22))
		if timing {
			fmt.Fprintf(os.Stderr, "render: %s\n", time.Since(t0))
		}
		return 0
	}
	if _, err := tea.NewProgram(m).Run(); err != nil {
		fmt.Fprintln(os.Stderr, "jos calendar:", err)
		return 1
	}
	if timing {
		fmt.Fprintf(os.Stderr, "first frame: %s after start\n", m.FirstFrame)
	}
	return 0
}

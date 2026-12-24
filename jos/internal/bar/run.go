package bar

import (
	"fmt"
	"os"
	"slices"
	"time"

	tea "charm.land/bubbletea/v2"
)

// Run starts `jos bar`. It returns the process exit code.
func Run(args []string, t0 time.Time) int {
	demo := os.Getenv("JOS_DEMO") != "" || slices.Contains(args, "--demo")
	once := slices.Contains(args, "--once")
	timing := slices.Contains(args, "--timing") || os.Getenv("JOS_TIMING") != ""

	var be Backend = NewSys()
	if demo {
		be = NewDemo()
	}
	m := New(be, t0)
	m.load()

	if once {
		fmt.Println(m.Render(72, 22))
		if timing {
			fmt.Fprintf(os.Stderr, "load+render: %s\n", time.Since(t0))
		}
		return 0
	}
	m.remember()
	if _, err := tea.NewProgram(m).Run(); err != nil {
		fmt.Fprintln(os.Stderr, "jos bar:", err)
		return 1
	}
	if timing {
		fmt.Fprintf(os.Stderr, "first frame: %s after start\n", m.FirstFrame)
	}
	return 0
}

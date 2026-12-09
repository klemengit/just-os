package wifi

import (
	"fmt"
	"os"
	"slices"
	"time"

	tea "charm.land/bubbletea/v2"
)

// Run starts `jos wifi`. It returns the process exit code.
func Run(args []string, t0 time.Time) int {
	demo := os.Getenv("JOS_DEMO") != ""
	once := slices.Contains(args, "--once")
	timing := slices.Contains(args, "--timing") || os.Getenv("JOS_TIMING") != ""
	demo = demo || slices.Contains(args, "--demo")

	var be Backend
	if demo {
		be = NewDemo()
	} else {
		nm, err := NewNM()
		if err != nil {
			fmt.Fprintln(os.Stderr, "jos wifi: cannot reach the system bus:", err)
			return 1
		}
		be = nm
	}
	st, err := be.Snapshot()
	if err != nil {
		fmt.Fprintln(os.Stderr, "jos wifi: NetworkManager:", err)
		return 1
	}
	m := New(be, st, t0)

	if once {
		fmt.Println(m.Render(72, 22))
		if timing {
			fmt.Fprintf(os.Stderr, "snapshot+render: %s\n", time.Since(t0))
		}
		return 0
	}
	if _, err := tea.NewProgram(m).Run(); err != nil {
		fmt.Fprintln(os.Stderr, "jos wifi:", err)
		return 1
	}
	if timing {
		fmt.Fprintf(os.Stderr, "first frame: %s after start\n", m.FirstFrame)
	}
	return 0
}

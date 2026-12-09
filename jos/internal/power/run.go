package power

import (
	"fmt"
	"os"
	"slices"
	"strconv"
	"time"

	tea "charm.land/bubbletea/v2"
)

// Run starts `jos power`. It returns the process exit code.
func Run(args []string, t0 time.Time) int {
	demo := os.Getenv("JOS_DEMO") != "" || slices.Contains(args, "--demo")
	once := slices.Contains(args, "--once")
	timing := slices.Contains(args, "--timing") || os.Getenv("JOS_TIMING") != ""

	var be Backend
	if demo {
		be = NewDemo()
	} else {
		be = NewSys()
	}
	st, err := be.Snapshot()
	if err != nil {
		fmt.Fprintln(os.Stderr, "jos power:", err)
		return 1
	}
	if i := slices.Index(args, "--limit"); i >= 0 {
		n, err := strconv.Atoi(args[min(i+1, len(args)-1)])
		if i+1 >= len(args) || err != nil {
			fmt.Fprintln(os.Stderr, "jos power: --limit needs a number, e.g. --limit 80")
			return 2
		}
		if st.Bat.Limit < 0 {
			fmt.Fprintln(os.Stderr, "jos power: charge limit not supported here")
			return 1
		}
		if err := be.SetLimit(n); err != nil {
			fmt.Fprintln(os.Stderr, "jos power:", err)
			return 1
		}
		fmt.Printf("Charge limit set to %d%%\n", n)
		return 0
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
		fmt.Fprintln(os.Stderr, "jos power:", err)
		return 1
	}
	if timing {
		fmt.Fprintf(os.Stderr, "first frame: %s after start\n", m.FirstFrame)
	}
	return 0
}

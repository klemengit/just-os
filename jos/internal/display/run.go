package display

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
)

// Run starts `jos display`. It returns the process exit code.
// --size=WxH sets the --once frame size (default 72x22).
func Run(args []string, t0 time.Time) int {
	demo := os.Getenv("JOS_DEMO") != "" || slices.Contains(args, "--demo")
	once := slices.Contains(args, "--once")
	timing := slices.Contains(args, "--timing") || os.Getenv("JOS_TIMING") != ""
	w, h := 72, 22
	for _, a := range args {
		if v, ok := strings.CutPrefix(a, "--size="); ok {
			fmt.Sscanf(v, "%dx%d", &w, &h)
		}
	}

	var be Backend
	if demo {
		be = NewDemo()
	} else {
		be = NewHypr()
	}
	ms, err := be.Monitors()
	if err != nil {
		fmt.Fprintln(os.Stderr, "jos display:", err)
		return 1
	}
	m := New(be, ms, t0)

	if once {
		fmt.Println(m.Render(w, h))
		if timing {
			fmt.Fprintf(os.Stderr, "snapshot+render: %s\n", time.Since(t0))
		}
		return 0
	}
	_, err = tea.NewProgram(m).Run()
	m.revertNow() // a change nobody kept must not outlive the window
	if err != nil {
		fmt.Fprintln(os.Stderr, "jos display:", err)
		return 1
	}
	if timing {
		fmt.Fprintf(os.Stderr, "first frame: %s after start\n", m.FirstFrame)
	}
	return 0
}

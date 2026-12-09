package drives

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
)

// Run starts `jos drives`. It returns the process exit code.
func Run(args []string, t0 time.Time) int {
	demo := os.Getenv("JOS_DEMO") != "" || slices.Contains(args, "--demo")
	once := slices.Contains(args, "--once")

	var be Backend
	if demo {
		be = NewDemo()
	} else {
		be = NewSys()
	}
	if slices.Contains(args, "--status") {
		return status(be, slices.Contains(args, "--keep-space"))
	}
	ds, err := be.Drives()
	if err != nil {
		fmt.Fprintln(os.Stderr, "jos drives:", err)
		return 1
	}
	m := New(be, ds, t0)
	if once {
		fmt.Println(m.Render(72, 22))
		return 0
	}
	if _, err := tea.NewProgram(m).Run(); err != nil {
		fmt.Fprintln(os.Stderr, "jos drives:", err)
		return 1
	}
	return 0
}

// status prints the bar module's JSON: an icon while a drive is plugged in, else
// nothing. With keepSpace the icon stays, class "none" (the style makes it
// invisible), so a bar centred with custom/pad does not shift.
func status(be Backend, keepSpace bool) int {
	ds, _ := be.Drives()
	out := map[string]string{"text": ""}
	if keepSpace {
		out["text"], out["class"] = "󰕓", "none"
	}
	if len(ds) > 0 {
		var tip []string
		for _, d := range ds {
			tip = append(tip, driveName(d)+"  "+human(d.Size))
		}
		out["text"], out["class"] = "󰕓", "on"
		out["tooltip"] = strings.Join(tip, "\n")
	}
	b, _ := json.Marshal(out)
	fmt.Println(string(b))
	return 0
}

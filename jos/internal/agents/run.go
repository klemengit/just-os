package agents

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
)

// Run starts `jos agents`. It returns the process exit code.
func Run(args []string, t0 time.Time) int {
	demo := os.Getenv("JOS_DEMO") != "" || slices.Contains(args, "--demo")
	once := slices.Contains(args, "--once")
	status := slices.Contains(args, "--status")
	timing := slices.Contains(args, "--timing") || os.Getenv("JOS_TIMING") != ""

	var be Backend
	if demo {
		be = NewDemo()
	} else {
		s := NewSys()
		if status {
			s.Timeout = 10 * time.Second
		}
		be = s
	}

	if status {
		fmt.Println(StatusLine(be))
		return 0
	}

	if once {
		st, err := be.Snapshot()
		m := New(be, t0)
		m.setLoaded(st, err)
		fmt.Println(m.Render(85, 20))
		if timing {
			fmt.Fprintf(os.Stderr, "snapshot+render: %s\n", time.Since(t0))
		}
		return 0
	}
	m := New(be, t0)
	if _, err := tea.NewProgram(m).Run(); err != nil {
		fmt.Fprintln(os.Stderr, "jos agents:", err)
		return 1
	}
	if timing {
		fmt.Fprintf(os.Stderr, "first frame: %s after start\n", m.FirstFrame)
	}
	return 0
}

type waybar struct {
	Text    string `json:"text"`
	Class   string `json:"class"`
	Tooltip string `json:"tooltip"`
}

const statusIcon = "\U000F06A9" // nf-md-robot

// StatusLine returns one line of Waybar JSON. It never fails: any error gives
// class "none". The backend itself holds the timeout.
func StatusLine(be Backend) string {
	type res struct {
		st  State
		err error
	}
	ch := make(chan res, 1)
	go func() { st, err := be.Snapshot(); ch <- res{st, err} }()
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	var r res
	select {
	case r = <-ch:
	case <-ctx.Done():
		r.err = fmt.Errorf("timed out")
	}
	w := waybar{Text: statusIcon, Class: "none"}
	if r.err != nil {
		w.Tooltip = "claude-swap: " + r.err.Error()
	} else if len(r.st.Accounts) == 0 {
		w.Tooltip = "claude-swap: no accounts"
	} else {
		var lines []string
		for _, a := range r.st.Accounts {
			mark := " "
			if a.Active {
				mark = "●"
				if a.FiveHour.Pct >= 0 || a.SevenDay.Pct >= 0 {
					w.Class = classFor(max(a.FiveHour.Pct, a.SevenDay.Pct))
				}
			}
			name := a.Email
			if name == "" {
				name = a.Name()
			}
			lines = append(lines, fmt.Sprintf("%s %d %s  5h %s  7d %s", mark, a.Number, name, pctText(a.FiveHour.Pct), pctText(a.SevenDay.Pct)))
		}
		w.Tooltip = strings.Join(lines, "\n")
	}
	b, _ := json.Marshal(w)
	return string(b)
}

func classFor(p float64) string {
	switch {
	case p < 70:
		return "ok"
	case p < 90:
		return "warn"
	}
	return "crit"
}

func pctText(p float64) string {
	if p < 0 {
		return "?"
	}
	return fmt.Sprintf("%.0f%%", p)
}

package agents

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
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
	var or Router
	if demo {
		be, or = NewDemo(), NewDemoOR()
	} else {
		s := NewSys()
		if status {
			s.Timeout = 10 * time.Second
		}
		be, or = s, NewOR()
	}

	if status {
		fmt.Println(statusLine(be, or, loadPaceMode()))
		return 0
	}

	if once {
		var wg sync.WaitGroup
		var st State
		var err error
		m := New(be, or, t0)
		m.pace = loadPaceMode()
		wg.Add(1)
		go func() { defer wg.Done(); st, err = be.Snapshot() }()
		if m.orSrc != SrcNone {
			c, e := or.Fetch()
			m.setOR(orMsg{src: m.orSrc, c: c, err: e})
		}
		wg.Wait()
		m.setLoaded(st, err)
		h := 20
		if m.orSrc != SrcNone {
			h = 26 // room for the OpenRouter lines
		}
		fmt.Println(m.Render(85, h))
		if timing {
			fmt.Fprintf(os.Stderr, "snapshot+render: %s\n", time.Since(t0))
		}
		return 0
	}
	m := New(be, or, t0)
	m.pace = loadPaceMode()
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
func StatusLine(be Backend, or Router) string {
	return statusLine(be, or, loadPaceMode())
}

// statusLine is StatusLine with the pace mode given; the tooltip shows the pace
// after each 7d percentage unless the mode is off or the reset time is unknown.
func statusLine(be Backend, or Router, mode PaceMode) string {
	type res struct {
		st  State
		err error
	}
	ch := make(chan res, 1)
	go func() { st, err := be.Snapshot(); ch <- res{st, err} }()
	// The credit is fetched at the same time; the client holds its own 10 s limit.
	orLine := make(chan string, 1)
	go func() {
		line := ""
		if or != nil && or.Source() != SrcNone {
			if v, err := or.Balance(); err == nil {
				line = "OpenRouter " + money(v) + " left"
			}
		}
		orLine <- line
	}()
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
			line := fmt.Sprintf("%s %d %s", mark, a.Number, name)
			if a.hasFiveHour() {
				line += "  5h " + pctText(a.FiveHour.Pct)
			}
			line += "  7d " + pctText(a.SevenDay.Pct)
			if p := paceFor(a.SevenDay, mode, time.Now()); p >= 0 {
				line += fmt.Sprintf(" (pace %.0f%%)", p)
			}
			lines = append(lines, line)
		}
		w.Tooltip = strings.Join(lines, "\n")
	}
	select {
	case l := <-orLine:
		if l != "" {
			w.Tooltip += "\n" + l
		}
	case <-ctx.Done():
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

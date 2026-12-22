package agents

import (
	"os"
	"path/filepath"
	"strings"
	"time"
)

// PaceMode says how the "pace" mark on the 7d bar is worked out.
type PaceMode string

const (
	PaceOff      PaceMode = "off"      // no mark
	Pace7Days    PaceMode = "7days"    // the week's allowance used evenly over 7 days
	PaceWeekdays PaceMode = "weekdays" // used evenly over Monday to Friday, none at the weekend
)

const weekLen = 7 * 24 * time.Hour

// Next is the mode after m when cycling: off, 7 days, week-days.
func (m PaceMode) Next() PaceMode {
	switch m {
	case PaceOff:
		return Pace7Days
	case Pace7Days:
		return PaceWeekdays
	}
	return PaceOff
}

// Label is the text shown in the help line.
func (m PaceMode) Label() string {
	switch m {
	case Pace7Days:
		return "7 days"
	case PaceWeekdays:
		return "week-days"
	}
	return "off"
}

// Pace returns where the 7d usage would be now (0-100) if the allowance were
// used evenly, and false when there is no reset time or the mode is off.
// The window starts at resets - 7 days.
func Pace(now, resets time.Time, mode PaceMode, loc *time.Location) (float64, bool) {
	if resets.IsZero() || (mode != Pace7Days && mode != PaceWeekdays) {
		return 0, false
	}
	start := resets.Add(-weekLen)
	if !now.After(start) {
		return 0, true
	}
	if !now.Before(resets) {
		return 100, true
	}
	if mode == Pace7Days {
		return float64(now.Sub(start)) / float64(weekLen) * 100, true
	}
	// Week-days: walk the local calendar days. Monday to Friday add 20 % each,
	// growing evenly from local midnight to midnight (a day with a clock change
	// is 23 or 25 hours long); Saturday and Sunday add nothing.
	s, n := start.In(loc), now.In(loc)
	day := time.Date(s.Year(), s.Month(), s.Day(), 0, 0, 0, 0, loc)
	total := 0.0
	for day.Before(n) {
		next := time.Date(day.Year(), day.Month(), day.Day()+1, 0, 0, 0, 0, loc)
		if wd := day.Weekday(); wd != time.Saturday && wd != time.Sunday {
			from, to := day, next
			if s.After(from) {
				from = s
			}
			if n.Before(to) {
				to = n
			}
			if to.After(from) {
				total += float64(to.Sub(from)) / float64(next.Sub(day)) * 20
			}
		}
		day = next
	}
	return min(total, 100), true
}

// paceFile is ~/.local/state/just-os/pace (XDG_STATE_HOME is honoured), next
// to the theme link that jos-theme keeps there.
func paceFile() string {
	dir := os.Getenv("XDG_STATE_HOME")
	if dir == "" {
		home, _ := os.UserHomeDir()
		dir = filepath.Join(home, ".local", "state")
	}
	return filepath.Join(dir, "just-os", "pace")
}

// loadPaceMode reads the saved mode; anything unknown means off.
func loadPaceMode() PaceMode {
	b, err := os.ReadFile(paceFile())
	if err != nil {
		return PaceOff
	}
	switch m := PaceMode(strings.TrimSpace(string(b))); m {
	case Pace7Days, PaceWeekdays:
		return m
	}
	return PaceOff
}

// savePaceMode stores the mode; a failure only means it is not remembered.
func savePaceMode(m PaceMode) {
	p := paceFile()
	if os.MkdirAll(filepath.Dir(p), 0o755) == nil {
		_ = os.WriteFile(p, []byte(string(m)+"\n"), 0o644)
	}
}

// paceFor is the pace of a limit, -1 when there is none to show.
func paceFor(l Limit, mode PaceMode, now time.Time) float64 {
	if p, ok := Pace(now, l.ResetsAt, mode, time.Local); ok {
		return p
	}
	return -1
}

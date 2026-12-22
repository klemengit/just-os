package agents

import (
	"math"
	"os"
	"testing"
	"time"
)

func TestMain(m *testing.M) {
	dir, _ := os.MkdirTemp("", "agents-state")
	os.Setenv("XDG_STATE_HOME", dir) // never read or write the real mode file
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

func TestPace(t *testing.T) {
	loc, err := time.LoadLocation("Europe/Ljubljana")
	if err != nil {
		t.Skip("no tz data")
	}
	at := func(s string) time.Time {
		v, err := time.ParseInLocation("2006-01-02 15:04", s, loc)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	// the window start; resets is 168 hours later, as cswap reports it
	win := func(start string) time.Time { return at(start).Add(weekLen) }
	tests := []struct {
		name  string
		now   string
		start string
		mode  PaceMode
		want  float64
	}{
		{"7d start", "2027-01-04 00:00", "2027-01-04 00:00", Pace7Days, 0},
		{"7d middle", "2027-01-07 12:00", "2027-01-04 00:00", Pace7Days, 50},
		{"7d end", "2027-01-11 00:00", "2027-01-04 00:00", Pace7Days, 100},
		{"7d after end", "2027-01-12 00:00", "2027-01-04 00:00", Pace7Days, 100},
		{"wd Mon start, Mon 00:00", "2027-01-04 00:00", "2027-01-04 00:00", PaceWeekdays, 0},
		{"wd Mon start, Wed noon", "2027-01-06 12:00", "2027-01-04 00:00", PaceWeekdays, 50},
		{"wd Mon start, Fri end", "2027-01-08 23:59", "2027-01-04 00:00", PaceWeekdays, 99.9861},
		{"wd Mon start, Sat plateau", "2027-01-09 10:00", "2027-01-04 00:00", PaceWeekdays, 100},
		{"wd Mon start, Sun plateau", "2027-01-10 20:00", "2027-01-04 00:00", PaceWeekdays, 100},
		{"wd Mon start, at reset", "2027-01-11 00:00", "2027-01-04 00:00", PaceWeekdays, 100},
		{"wd Wed 14:00 start, +10h", "2027-01-06 00:00", "2027-01-06 14:00", PaceWeekdays, 0},
		{"wd Wed 14:00 start, Thu 00:00", "2027-01-07 00:00", "2027-01-06 14:00", PaceWeekdays, 20 * 10.0 / 24},
		{"wd Wed 14:00 start, Fri 12:00", "2027-01-08 12:00", "2027-01-06 14:00", PaceWeekdays, 20 * (10.0/24 + 1.5)},
		{"wd Wed 14:00 start, Mon 00:00", "2027-01-11 00:00", "2027-01-06 14:00", PaceWeekdays, 20 * (10.0/24 + 2)},
		{"wd Wed 14:00 start, next Wed 14:00", "2027-01-13 14:00", "2027-01-06 14:00", PaceWeekdays, 100},
		{"wd Sat 10:00 start, Mon 12:00", "2027-01-11 12:00", "2027-01-09 10:00", PaceWeekdays, 10},
		{"wd Sat 10:00 start, Sat 18:00", "2027-01-09 18:00", "2027-01-09 10:00", PaceWeekdays, 0},
		// DST: clocks go forward Sun 2027-03-28 and back Sun 2027-10-31
		{"wd spring DST, Mon noon", "2027-03-29 12:00", "2027-03-27 00:00", PaceWeekdays, 10},
		{"wd spring DST, Mon start", "2027-03-29 00:00", "2027-03-27 00:00", PaceWeekdays, 0},
		{"wd autumn DST, Mon noon", "2027-11-01 12:00", "2027-10-30 00:00", PaceWeekdays, 10},
		{"wd autumn DST, Fri to Mon", "2027-11-01 00:00", "2027-10-29 12:00", PaceWeekdays, 10},
		{"wd spring DST week, end", "2027-04-02 00:30", "2027-03-26 00:00", PaceWeekdays, 100},
	}
	for _, c := range tests {
		got, ok := Pace(at(c.now), win(c.start), c.mode, loc)
		if !ok || math.Abs(got-c.want) > 0.01 {
			t.Errorf("%s: got %.4f (%v), want %.4f", c.name, got, ok, c.want)
		}
	}
	if _, ok := Pace(at("2027-01-05 00:00"), time.Time{}, Pace7Days, loc); ok {
		t.Error("no reset time must give no pace")
	}
	if _, ok := Pace(at("2027-01-05 00:00"), win("2027-01-04 00:00"), PaceOff, loc); ok {
		t.Error("off must give no pace")
	}
}

func TestPaceModeFile(t *testing.T) {
	if loadPaceMode() != PaceOff {
		t.Fatal("default must be off")
	}
	for _, m := range []PaceMode{Pace7Days, PaceWeekdays, PaceOff} {
		savePaceMode(m)
		if got := loadPaceMode(); got != m {
			t.Errorf("saved %q, loaded %q", m, got)
		}
	}
	if PaceOff.Next().Next().Next() != PaceOff {
		t.Error("cycle must return to off")
	}
}

func TestParseResetsAt(t *testing.T) {
	st, _ := Parse([]byte(`{"accounts":[{"number":1,"usage":{"sevenDay":{"pct":5,"resetsAt":"2026-12-25T19:00:00+00:00"}}},{"number":2,"usage":{"sevenDay":{"pct":5}}}]}`))
	if st.Accounts[0].SevenDay.ResetsAt.IsZero() || !st.Accounts[1].SevenDay.ResetsAt.IsZero() {
		t.Fatalf("resetsAt: %v %v", st.Accounts[0].SevenDay.ResetsAt, st.Accounts[1].SevenDay.ResetsAt)
	}
	if paceFor(st.Accounts[1].SevenDay, Pace7Days, time.Now()) != -1 {
		t.Error("no reset time, no pace")
	}
}

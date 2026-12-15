package calendar

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"charm.land/lipgloss/v2"
)

func TestMonthGrid(t *testing.T) {
	// Month starting on Monday: 2025-09-01, five rows, first cell is the 1st.
	g := monthGrid(2025, time.September)
	if g[0].Days[0].Day() != 1 || g[0].Days[0].Month() != time.September || len(g) != 5 {
		t.Errorf("Sep 2025: first %v rows %d", g[0].Days[0], len(g))
	}
	// Month starting on Sunday: 2026-02-01 is a Sunday: the 1st is in the last column,
	// the first cell is 26 Jan, and the month needs five rows.
	g = monthGrid(2026, time.February)
	if g[0].Days[6].Day() != 1 || g[0].Days[0].Day() != 26 || g[0].Days[0].Month() != time.January {
		t.Errorf("Feb 2026: %v", g[0].Days)
	}
	if len(g) != 5 {
		t.Errorf("Feb 2026 rows = %d, want 5", len(g))
	}
	// Month of four rows: 28 days starting on Monday (Feb 2021).
	if g = monthGrid(2021, time.February); len(g) != 4 {
		t.Errorf("Feb 2021 rows = %d, want 4", len(g))
	}
	// Six rows: Mar 2025 starts on Saturday and has 31 days.
	if g = monthGrid(2025, time.March); len(g) != 6 {
		t.Errorf("Mar 2025 rows = %d, want 6", len(g))
	}
	// Leap year February has 29 days, other years 28.
	if daysIn(2024, time.February) != 29 || daysIn(2100, time.February) != 28 || daysIn(2026, time.February) != 28 {
		t.Error("days in February")
	}
	last := monthGrid(2024, time.February)
	found := false
	for _, w := range last {
		for _, d := range w.Days {
			if d.Month() == time.February && d.Day() == 29 {
				found = true
			}
		}
	}
	if !found {
		t.Error("29 Feb 2024 missing from its grid")
	}
}

func TestISOWeeks(t *testing.T) {
	// 2026 has 53 weeks: Thursday 31 Dec 2026 is in week 53, and 1 Jan 2027 (Friday) too.
	g := monthGrid(2026, time.December)
	if w := g[len(g)-1]; w.Num != 53 {
		t.Errorf("last week of Dec 2026 = %d, want 53", w.Num)
	}
	if g = monthGrid(2027, time.January); g[0].Num != 53 {
		t.Errorf("first row of Jan 2027 = %d, want 53", g[0].Num)
	}
	// 2025-12-29 (Monday) already belongs to week 1 of 2026.
	if g = monthGrid(2025, time.December); g[len(g)-1].Num != 1 {
		t.Errorf("last row of Dec 2025 = %d, want 1", g[len(g)-1].Num)
	}
	// 2023-01-01 (Sunday) belongs to week 52 of 2022.
	if g = monthGrid(2023, time.January); g[0].Num != 52 {
		t.Errorf("first row of Jan 2023 = %d, want 52", g[0].Num)
	}
}

func TestClamping(t *testing.T) {
	for _, c := range []struct {
		from  time.Time
		n     int
		want  time.Time
		years bool
	}{
		{ymd(2026, 1, 31), 1, ymd(2026, 2, 28), false},
		{ymd(2024, 1, 31), 1, ymd(2024, 2, 29), false},
		{ymd(2026, 3, 31), -1, ymd(2026, 2, 28), false},
		{ymd(2026, 12, 31), 2, ymd(2027, 2, 28), false},
		{ymd(2026, 1, 15), -1, ymd(2025, 12, 15), false},
		{ymd(2024, 2, 29), 1, ymd(2025, 2, 28), true},
		{ymd(2024, 2, 29), -4, ymd(2020, 2, 29), true},
	} {
		got := addMonths(c.from, c.n)
		if c.years {
			got = addYears(c.from, c.n)
		}
		if !got.Equal(c.want) {
			t.Errorf("%v + %d (years=%v) = %v, want %v", c.from.Format("2006-01-02"), c.n, c.years, got.Format("2006-01-02"), c.want.Format("2006-01-02"))
		}
	}
}

func TestDistance(t *testing.T) {
	today := ymd(2026, 12, 15)
	for _, c := range []struct {
		d    time.Time
		want string
	}{
		{ymd(2026, 12, 15), "today"},
		{ymd(2026, 12, 16), "tomorrow"},
		{ymd(2026, 12, 14), "yesterday"},
		{ymd(2026, 12, 27), "in 12 days"},
		{ymd(2026, 12, 2), "13 days ago"},
		{ymd(2026, 11, 24), "3 weeks ago"},
		{ymd(2027, 1, 5), "in 3 weeks"},
		{ymd(2027, 6, 15), "in 6 months"},
		{ymd(2026, 6, 14), "6 months ago"},
		{ymd(2028, 12, 15), "in 2 years"},
		{ymd(2027, 12, 15), "in 1 year"},
	} {
		if got := distance(today, c.d); got != c.want {
			t.Errorf("distance to %s = %q, want %q", c.d.Format("2006-01-02"), got, c.want)
		}
	}
}

// Daylight saving: a day across the clock change is still one day.
func TestDaylightSaving(t *testing.T) {
	loc, err := time.LoadLocation("Europe/Ljubljana")
	if err != nil {
		t.Skip("no tz database")
	}
	a := civil(time.Date(2026, 3, 28, 23, 30, 0, 0, loc))
	b := civil(time.Date(2026, 3, 29, 0, 30, 0, 0, loc))
	if dayDiff(a, b) != 1 || !addDays(a, 1).Equal(b) {
		t.Error("day across the March change is not one day")
	}
	if dayDiff(civil(time.Date(2026, 10, 24, 12, 0, 0, 0, loc)), civil(time.Date(2026, 10, 26, 0, 5, 0, 0, loc))) != 2 {
		t.Error("two days across the October change")
	}
}

func TestKeysAndMidnight(t *testing.T) {
	cur := time.Date(2026, 12, 31, 23, 59, 0, 0, time.Local)
	m := New(func() time.Time { return cur }, time.Now(), Zone{Name: "Local", ID: "Local", Loc: time.Local}, nil)
	m.key("n")
	if !m.sel.Equal(ymd(2027, 1, 31)) {
		t.Errorf("n: %v", m.sel)
	}
	m.key("n")
	if !m.sel.Equal(ymd(2027, 2, 28)) {
		t.Errorf("n from 31 Jan: %v", m.sel)
	}
	m.key("P")
	if !m.sel.Equal(ymd(2026, 2, 28)) {
		t.Errorf("P: %v", m.sel)
	}
	m.key("j")
	m.key("h")
	if !m.sel.Equal(ymd(2026, 3, 6)) {
		t.Errorf("j h: %v", m.sel)
	}
	// Past midnight the tick moves today, not the selection.
	cur = time.Date(2027, 1, 1, 0, 0, 5, 0, time.Local)
	m.Update(tickMsg(cur))
	if !m.today.Equal(ymd(2027, 1, 1)) || !m.sel.Equal(ymd(2026, 3, 6)) {
		t.Errorf("after midnight today=%v sel=%v", m.today, m.sel)
	}
	m.key("t")
	if !m.sel.Equal(ymd(2027, 1, 1)) {
		t.Errorf("t: %v", m.sel)
	}
}

func zone(t *testing.T, id string) Zone {
	z := newZone("", id)
	if z.Loc == nil {
		t.Skip("no tzdata for " + id)
	}
	return z
}

func TestDiffs(t *testing.T) {
	lj := zone(t, "Europe/Ljubljana")
	now := time.Date(2026, 12, 15, 8, 0, 0, 0, time.UTC) // 09:00 in Ljubljana
	for _, c := range []struct{ id, diff, tm, day string }{
		{"Europe/London", "-1 h", "08:00", ""},
		{"America/New_York", "-6 h", "03:00", ""},
		{"America/Los_Angeles", "-9 h", "00:00", ""},
		{"Asia/Tokyo", "+8 h", "17:00", ""},
		{"Asia/Kolkata", "+4:30 h", "13:30", ""},
		{"Asia/Kathmandu", "+4:45 h", "13:45", ""},
	} {
		r := clockRow(zone(t, c.id), lj, now, false)
		if r.Diff != c.diff || r.Time != c.tm || r.Day != c.day {
			t.Errorf("%s: %+v", c.id, r)
		}
	}
	if r := clockRow(lj, lj, now, true); r.Diff != "" || r.Day != "" || r.Time != "09:00" {
		t.Errorf("local row: %+v", r)
	}
}

func TestDiffAcrossDST(t *testing.T) {
	lj, ny := zone(t, "Europe/Ljubljana"), zone(t, "America/New_York")
	// New York changed on 8 Mar 2026, Ljubljana on 29 Mar: three weeks with -5 h.
	if r := clockRow(ny, lj, time.Date(2026, 3, 15, 12, 0, 0, 0, time.UTC), false); r.Diff != "-5 h" {
		t.Errorf("15 Mar: %q", r.Diff)
	}
	if r := clockRow(ny, lj, time.Date(2026, 4, 15, 12, 0, 0, 0, time.UTC), false); r.Diff != "-6 h" {
		t.Errorf("15 Apr: %q", r.Diff)
	}
}

func TestTomorrowYesterday(t *testing.T) {
	lj := zone(t, "Europe/Ljubljana")
	now := time.Date(2026, 12, 15, 22, 30, 0, 0, time.UTC) // 23:30 in Ljubljana
	if r := clockRow(zone(t, "Asia/Tokyo"), lj, now, false); r.Day != "tomorrow" || r.Time != "07:30" {
		t.Errorf("Tokyo: %+v", r)
	}
	now = time.Date(2026, 12, 15, 0, 30, 0, 0, time.UTC) // 01:30 in Ljubljana
	if r := clockRow(zone(t, "America/Los_Angeles"), lj, now, false); r.Day != "yesterday" {
		t.Errorf("San Francisco: %+v", r)
	}
	if r := clockRow(zone(t, "Europe/London"), lj, now, false); r.Day != "" {
		t.Errorf("London: %+v", r)
	}
}

func TestParseClocks(t *testing.T) {
	zs := parseClocks("# my clocks\n\nHome = Europe/Ljubljana  # comment\nAsia/Tokyo\r\nBad\x1b[31m = Nowhere/Land\nLA = America/Los_Angeles\n = Europe/Paris\nAmerica/Port_of_Spain\n")
	var names []string
	for _, z := range zs {
		names = append(names, z.Name)
	}
	want := []string{"Home", "Tokyo", "Bad[31m", "LA", "Paris", "Port of Spain"}
	if strings.Join(names, "|") != strings.Join(want, "|") {
		t.Fatalf("names %q, want %q", names, want)
	}
	if zs[2].Loc != nil {
		t.Error("unknown zone should have no location")
	}
	r := clockRow(zs[2], Zone{Loc: time.UTC}, time.Now(), false)
	if !r.Unknown {
		t.Error("row of unknown zone is not marked")
	}
}

func TestClocksFile(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	lj := zone(t, "Europe/Ljubljana")
	if zs := loadClocks(lj); len(zs) != 4 || zs[2].Name != "Tokyo" && zs[3].Name != "Tokyo" {
		t.Errorf("defaults: %+v", zs)
	}
	os.MkdirAll(filepath.Join(dir, "just-os"), 0o755)
	os.WriteFile(filepath.Join(dir, "just-os", "clocks"), []byte("Sydney = Australia/Sydney\nEurope/Ljubljana\nBerlin = Europe/Berlin\n"), 0o644)
	zs := loadClocks(lj)
	if len(zs) != 2 || zs[0].Name != "Sydney" || zs[1].Name != "Berlin" {
		t.Errorf("file replaces defaults, local zone dropped: %+v", zs)
	}
	// Default London is dropped when it is the local zone.
	os.Remove(filepath.Join(dir, "just-os", "clocks"))
	if zs := loadClocks(zone(t, "Europe/London")); len(zs) != 3 {
		t.Errorf("London local: %d clocks", len(zs))
	}
}

func demoModel(t *testing.T, zs ...string) *Model {
	lj := zone(t, "Europe/Ljubljana")
	var clocks []Zone
	for _, id := range zs {
		clocks = append(clocks, newZone(defaultNames[id], id))
	}
	return New(func() time.Time { return time.Date(2026, 12, 15, 8, 0, 0, 0, time.UTC) }, time.Now(), lj, clocks)
}

func TestRenderFits(t *testing.T) {
	long := newZone("A very long name with\x07 bell and more", "Asia/Kathmandu")
	for _, sz := range [][2]int{{90, 24}, {72, 22}, {40, 16}, {50, 30}} {
		m := demoModel(t, defaultZones...)
		m.clocks = append(m.clocks, long, newZone("Nope", "Not/Real"))
		for _, sel := range []time.Time{ymd(2026, 12, 15), ymd(2026, 2, 14), ymd(2025, 3, 31), ymd(2027, 2, 1)} {
			m.sel = sel
			out := m.Render(sz[0], sz[1])
			lines := strings.Split(out, "\n")
			if len(lines) > sz[1] {
				t.Errorf("%dx%d: %d lines", sz[0], sz[1], len(lines))
			}
			for i, l := range lines {
				if w := lipgloss.Width(l); w > sz[0] {
					t.Errorf("%dx%d line %d is %d wide", sz[0], sz[1], i, w)
				}
			}
			if !strings.Contains(out, sel.Format("January 2006")) {
				t.Errorf("%dx%d: month title missing", sz[0], sz[1])
			}
			if strings.Contains(out, "\x07") {
				t.Error("control character in output")
			}
		}
	}
	m := demoModel(t, defaultZones...)
	if wide := m.Render(72, 22); !strings.Contains(wide, "Tokyo") || !strings.Contains(wide, "17:00") {
		t.Error("72x22 should show the world clock beside the month")
	}
	if below := m.Render(50, 30); !strings.Contains(below, "Tokyo") {
		t.Error("50x30 should show the clock below the month")
	}
	if small := m.Render(40, 16); strings.Contains(small, "Tokyo") {
		t.Error("40x16 should show only the month")
	}
}

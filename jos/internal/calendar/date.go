// Package calendar is `jos calendar`: a plain month calendar, Monday first.
//
// All date arithmetic uses calendar dates (midnight UTC, no time zone), never
// "plus 24 hours", so daylight saving cannot move a day.
package calendar

import (
	"fmt"
	"time"
)

// Week is one row of a month grid: the ISO week number and its seven days.
type Week struct {
	Num  int
	Days [7]time.Time
}

// civil returns the calendar date of t as midnight UTC.
func civil(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

func ymd(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }

func daysIn(y int, m time.Month) int { return ymd(y, m+1, 0).Day() }

// addDays moves d by n calendar days.
func addDays(d time.Time, n int) time.Time { return d.AddDate(0, 0, n) }

// addMonths moves d by n months and clamps the day to the last day of the
// target month (31 Jan + 1 month = 28 or 29 Feb).
func addMonths(d time.Time, n int) time.Time {
	first := ymd(d.Year(), d.Month()+time.Month(n), 1)
	return ymd(first.Year(), first.Month(), min(d.Day(), daysIn(first.Year(), first.Month())))
}

func addYears(d time.Time, n int) time.Time { return addMonths(d, 12*n) }

// monthGrid returns the weeks that show month m of year y, Monday first.
// The first and last week hold days of the neighbouring months.
func monthGrid(y int, m time.Month) []Week {
	first := ymd(y, m, 1)
	off := (int(first.Weekday()) + 6) % 7
	rows := (off + daysIn(y, m) + 6) / 7
	start := addDays(first, -off)
	ws := make([]Week, rows)
	for r := range ws {
		for c := 0; c < 7; c++ {
			ws[r].Days[c] = addDays(start, r*7+c)
		}
		_, ws[r].Num = ws[r].Days[0].ISOWeek()
	}
	return ws
}

// dayDiff is the number of calendar days from a to b.
func dayDiff(a, b time.Time) int { return int(b.Sub(a) / (24 * time.Hour)) }

// monthDiff counts the whole months from a to b (a <= b).
func monthDiff(a, b time.Time) int {
	n := (b.Year()-a.Year())*12 + int(b.Month()-a.Month())
	if b.Day() < a.Day() {
		n--
	}
	return n
}

func plural(n int, unit string) string {
	if n == 1 {
		return fmt.Sprintf("1 %s", unit)
	}
	return fmt.Sprintf("%d %ss", n, unit)
}

// distance says how far d is from today in plain words.
func distance(today, d time.Time) string {
	n := dayDiff(today, d)
	switch n {
	case 0:
		return "today"
	case 1:
		return "tomorrow"
	case -1:
		return "yesterday"
	}
	a, b, past := today, d, false
	if n < 0 {
		a, b, past = d, today, true
		n = -n
	}
	var s string
	switch {
	case n < 14:
		s = plural(n, "day")
	case n < 70:
		s = plural(n/7, "week")
	case monthDiff(a, b) < 12:
		s = plural(monthDiff(a, b), "month")
	default:
		s = plural(monthDiff(a, b)/12, "year")
	}
	if past {
		return s + " ago"
	}
	return "in " + s
}

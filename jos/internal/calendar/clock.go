package calendar

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"
)

// Zone is a place with a time zone.
type Zone struct {
	Name string         // shown name, cleaned
	ID   string         // Area/City as written
	Loc  *time.Location // nil: unknown zone
}

// defaultZones are the cities shown when the user has no clocks file.
var defaultZones = []string{"Europe/London", "America/New_York", "America/Los_Angeles", "Asia/Tokyo"}

var defaultNames = map[string]string{"America/Los_Angeles": "San Francisco"}

// cityOf makes a name from a zone id: Europe/Ljubljana -> Ljubljana.
func cityOf(id string) string {
	if i := strings.LastIndex(id, "/"); i >= 0 {
		id = id[i+1:]
	}
	return cleanName(strings.ReplaceAll(id, "_", " "))
}

// cleanName drops control characters and trims blanks.
func cleanName(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
	return strings.TrimSpace(s)
}

func newZone(name, id string) Zone {
	id = cleanName(id)
	z := Zone{Name: cleanName(name), ID: id}
	if z.Name == "" {
		z.Name = cityOf(id)
	}
	if id != "" {
		if loc, err := time.LoadLocation(id); err == nil {
			z.Loc = loc
		}
	}
	return z
}

// parseClocks reads the clocks file: "Name = Area/City" or "Area/City",
// one per line, # starts a comment.
func parseClocks(text string) []Zone {
	var zs []Zone
	for _, line := range strings.Split(text, "\n") {
		if i := strings.Index(line, "#"); i >= 0 {
			line = line[:i]
		}
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		name, id, ok := strings.Cut(line, "=")
		if !ok {
			name, id = "", name
		}
		if strings.TrimSpace(id) == "" {
			continue
		}
		zs = append(zs, newZone(strings.TrimSpace(name), strings.TrimSpace(id)))
		if len(zs) >= 50 {
			break
		}
	}
	return zs
}

func clocksPath() string {
	dir := os.Getenv("XDG_CONFIG_HOME")
	if dir == "" {
		home, _ := os.UserHomeDir()
		dir = filepath.Join(home, ".config")
	}
	return filepath.Join(dir, "just-os", "clocks")
}

// localZone finds the zone of this machine: $TZ, else the /etc/localtime link.
func localZone() Zone {
	if tz := strings.TrimPrefix(os.Getenv("TZ"), ":"); tz != "" {
		if z := newZone("", tz); z.Loc != nil {
			return z
		}
	}
	if t, err := os.Readlink("/etc/localtime"); err == nil {
		if _, id, ok := strings.Cut(t, "zoneinfo/"); ok {
			if z := newZone("", id); z.Loc != nil {
				return z
			}
		}
	}
	return Zone{Name: "Local", ID: "Local", Loc: time.Local}
}

// loadClocks returns the clocks to show below the local one: the user's
// file when it exists, else the defaults. A zone equal to the local one is dropped.
func loadClocks(local Zone) []Zone {
	var zs []Zone
	if b, err := os.ReadFile(clocksPath()); err == nil {
		zs = parseClocks(string(b[:min(len(b), 64<<10)]))
	} else {
		for _, id := range defaultZones {
			z := newZone(defaultNames[id], id)
			zs = append(zs, z)
		}
	}
	return withoutLocal(zs, local)
}

func withoutLocal(zs []Zone, local Zone) []Zone {
	var out []Zone
	for _, z := range zs {
		if z.ID != "" && z.ID == local.ID {
			continue
		}
		out = append(out, z)
	}
	return out
}

// ClockRow is one line of the world clock.
type ClockRow struct {
	Name    string
	Time    string // HH:MM, empty for an unknown zone
	Diff    string // "-6 h", "+5:30 h"; empty for the local row
	Day     string // "tomorrow" or "yesterday" when the date differs
	Unknown bool
	Local   bool
}

func diffText(secs int) string {
	sign := "+"
	if secs < 0 {
		sign, secs = "-", -secs
	}
	h, m := secs/3600, secs%3600/60
	if m > 0 {
		return fmt.Sprintf("%s%d:%02d h", sign, h, m)
	}
	if h == 0 {
		return "0 h"
	}
	return fmt.Sprintf("%s%d h", sign, h)
}

// clockRow computes the row of z at the instant now, seen from the local zone.
func clockRow(z, local Zone, now time.Time, isLocal bool) ClockRow {
	r := ClockRow{Name: z.Name, Local: isLocal}
	if z.Loc == nil {
		r.Unknown = true
		return r
	}
	t, lt := now.In(z.Loc), now.In(local.Loc)
	r.Time = t.Format("15:04")
	if isLocal {
		return r
	}
	_, off := t.Zone()
	_, loff := lt.Zone()
	r.Diff = diffText(off - loff)
	switch d := dayDiff(civil(lt), civil(t)); {
	case d > 0:
		r.Day = "tomorrow"
	case d < 0:
		r.Day = "yesterday"
	}
	return r
}

// clockRows is the local row first, then the others in order.
func clockRows(local Zone, zs []Zone, now time.Time) []ClockRow {
	rows := []ClockRow{clockRow(local, local, now, true)}
	for _, z := range zs {
		rows = append(rows, clockRow(z, local, now, false))
	}
	return rows
}

// Package bar is `jos bar`: the layout of the waybar icons.
package bar

import (
	"bytes"
	"errors"
	"maps"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

const (
	workspaces = "hyprland/workspaces"
	clock      = "clock"
	fill       = "custom/fill" // stretches: pushes the icons next to it against the clock
	pad        = "custom/pad"  // the spacer of the old layout, dropped on save
)

var listKeys = [3]string{"modules-left", "modules-center", "modules-right"}

var itoa = strconv.Itoa

// fixed modules have their own place and are not icons.
func fixed(id string) bool { return id == workspaces || id == clock || id == fill || id == pad }

// Layout is where the icons are. The clock is always in the middle.
type Layout struct {
	WSRight bool     // workspaces at the right end, the side icons at the left
	Before  []string // middle, left of the clock
	After   []string // middle, right of the clock
	Side    []string // the end opposite the workspaces
}

func (l Layout) clone() Layout {
	return Layout{l.WSRight, slices.Clone(l.Before), slices.Clone(l.After), slices.Clone(l.Side)}
}

func (l Layout) equal(o Layout) bool {
	return l.WSRight == o.WSRight && slices.Equal(l.Before, o.Before) &&
		slices.Equal(l.After, o.After) && slices.Equal(l.Side, o.Side)
}

// lists returns the three waybar lists; the center holds only the clock.
func (l Layout) lists() [3][]string {
	left := slices.Concat([]string{workspaces, fill}, l.Before)
	right := slices.Concat(l.After, []string{fill}, l.Side)
	if l.WSRight {
		left = slices.Concat(l.Side, []string{fill}, l.Before)
		right = slices.Concat(l.After, []string{fill, workspaces})
	}
	return [3][]string{left, {clock}, right}
}

// layoutOf reads the three lists, also of the old layout with icons beside
// the clock in the center.
func layoutOf(lists [3][]string) Layout {
	left, center, right := lists[0], lists[1], lists[2]
	l := Layout{WSRight: slices.Contains(right, workspaces)}
	seen := map[string]bool{}
	icons := func(names []string) []string {
		var out []string
		for _, n := range names {
			if !fixed(n) && !seen[n] {
				seen[n] = true
				out = append(out, n)
			}
		}
		return out
	}
	// split cuts a side list at its fill; without one everything is at the end
	split := func(names []string) (before, after []string, ok bool) {
		if i := slices.Index(names, fill); i >= 0 {
			return names[:i], names[i+1:], true
		}
		return nil, nil, false
	}
	at := slices.Index(center, clock)
	if at < 0 {
		at = len(center)
	}
	var before, after, side []string
	if !l.WSRight {
		before = slices.Clone(left)
		if x, y, ok := split(right); ok {
			after, side = x, y
		} else {
			side = right
		}
		before = append(before, center[:at]...)
		after = slices.Concat(center[at:], after)
	} else {
		if x, y, ok := split(left); ok {
			side, before = x, y
		} else {
			side = left
		}
		before = slices.Concat(before, center[:at])
		after = slices.Concat(center[at:], right)
	}
	// in bar order, so the first of a repeated name stays
	if l.WSRight {
		l.Side, l.Before, l.After = icons(side), icons(before), icons(after)
	} else {
		l.Before, l.After, l.Side = icons(before), icons(after), icons(side)
	}
	return l
}

// Doc is what the two config files say.
type Doc struct {
	Layout  Layout
	Default Layout            // the just-os default lists
	All     []string          // every icon there is, defaults first
	InBar   map[string]bool   // in the default lists
	Defined map[string]bool   // defined by just-os
	Format  map[string]string // the format of each defined icon
	Script  map[string]bool   // custom icons that run a script (exec)
}

// readLists returns the lists a config sets; nil for one it does not.
func readLists(src []byte) (out [3][]string, err error) {
	ms, err := members(src)
	if err != nil {
		return out, err
	}
	for i, k := range listKeys {
		var v []string
		ok, err := value(src, ms, k, &v)
		if err != nil {
			return out, errors.New(k + " is not a list of names")
		}
		if ok {
			out[i] = append([]string{}, v...)
		}
	}
	return out, nil
}

// effective is the lists waybar uses: a user list replaces the default one.
func effective(user, def [3][]string) [3][]string {
	for i := range user {
		if user[i] == nil {
			user[i] = def[i]
		}
	}
	return user
}

// definitions returns the names of the modules a config defines, in file order.
func definitions(src []byte) (ids []string, defs map[string]map[string]any, err error) {
	ms, err := members(src)
	if err != nil {
		return nil, nil, err
	}
	defs = map[string]map[string]any{}
	for _, m := range ms {
		var v map[string]any
		if src[m.valStart] != '{' || fixed(m.key) {
			continue
		}
		if _, err := value(src, ms, m.key, &v); err != nil {
			return nil, nil, err
		}
		if _, ok := defs[m.key]; !ok {
			ids = append(ids, m.key)
		}
		defs[m.key] = v
	}
	return ids, defs, nil
}

// parseDoc reads the user config (nil when there is none) and the default one.
func parseDoc(config, def []byte) (Doc, error) {
	d := Doc{InBar: map[string]bool{}, Defined: map[string]bool{}, Format: map[string]string{}, Script: map[string]bool{}}
	if config == nil {
		config = []byte("{}")
	}
	defLists, err := readLists(def)
	if err != nil {
		return d, errors.New("default config: " + err.Error())
	}
	defIDs, defDefs, err := definitions(def)
	if err != nil {
		return d, errors.New("default config: " + err.Error())
	}
	userLists, err := readLists(config)
	if err != nil {
		return d, err
	}
	userIDs, userDefs, err := definitions(config)
	if err != nil {
		return d, err
	}
	d.Layout = layoutOf(effective(userLists, defLists))
	d.Default = layoutOf(defLists)

	add := func(names ...string) {
		for _, n := range names {
			if !fixed(n) && !slices.Contains(d.All, n) {
				d.All = append(d.All, n)
			}
		}
	}
	for _, l := range defLists {
		add(l...)
		for _, n := range l {
			d.InBar[n] = true
		}
	}
	add(defIDs...)
	add(userIDs...)
	for _, l := range userLists {
		add(l...)
	}
	for _, id := range defIDs {
		d.Defined[id] = true
		d.Format[id], _ = defDefs[id]["format"].(string)
	}
	for _, id := range userIDs {
		if d.Defined[id] || d.InBar[id] {
			continue
		}
		_, d.Script[id] = userDefs[id]["exec"]
		d.Format[id], _ = userDefs[id]["format"].(string)
	}
	return d, nil
}

// centring are the bar keys that keep the clock in the middle; a user file
// that sets one of them otherwise is put right.
var centring = map[string]bool{"expand-left": true, "expand-right": true,
	"expand-center": false, "fixed-center": true, "no-center": false}

const newConfig = "{\n  \"include\": [\"/usr/share/just-os/waybar/config.jsonc\"]\n  // Your bar settings go here; a key set here wins over the default.\n}\n"

// build returns the new content of the user config (nil when there is none) with
// the icons as in layout; nil when the file can stay.
func build(config, def []byte, layout Layout) ([]byte, error) {
	old := config
	if old == nil {
		old = []byte(newConfig)
	}
	userLists, err := readLists(old)
	if err != nil {
		return nil, err
	}
	defLists, err := readLists(def)
	if err != nil {
		return nil, errors.New("default config: " + err.Error())
	}
	out := old
	have, want := effective(userLists, defLists), layout.lists()
	if !slices.EqualFunc(have[:], want[:], slices.Equal[[]string]) {
		// backwards: a missing key goes first, so they end up in order
		for i := len(listKeys) - 1; i >= 0; i-- {
			if userLists[i] != nil && slices.Equal(userLists[i], want[i]) {
				continue
			}
			v, err := list(out, listKeys[i], want[i])
			if err != nil {
				return nil, err
			}
			if out, err = setMember(out, listKeys[i], v); err != nil {
				return nil, err
			}
		}
	}

	for _, k := range slices.Sorted(maps.Keys(centring)) {
		ms, err := members(out)
		if err != nil {
			return nil, err
		}
		var v any
		if ok, _ := value(out, ms, k, &v); ok && v != centring[k] {
			if out, err = setMember(out, k, strconv.FormatBool(centring[k])); err != nil {
				return nil, err
			}
		}
	}
	if _, err := members(out); err != nil {
		return nil, errors.New("the new config would not parse: " + err.Error())
	}
	if bytes.Equal(out, old) {
		return nil, nil
	}
	return out, nil
}

// known are the readable names and symbols of the just-os icons.
var known = map[string][2]string{
	"custom/idle":       {"Screen on", "󰅶"},
	"custom/nightlight": {"Night light", "󰖔"},
	"custom/updates":    {"Updates", "󰚰"},
	"custom/nosleep":    {"No sleep", "󰒳"},
	"custom/drives":     {"Drives", "󰕓"},
	"custom/top":        {"System", "󰍛"},
	"custom/agents":     {"Agents", "󰚩"},
	"custom/vpn":        {"VPN", "󰦝"},
	"custom/recording":  {"Recording", "●"},
	"tray":              {"Tray", "󰀻"},
	"bluetooth":         {"Bluetooth", "󰂯"},
	"network":           {"Network", "󰖩"},
	"wireplumber":       {"Volume", "󰕾"},
	"backlight":         {"Brightness", "󰍹"},
	"battery":           {"Battery", "󰁹"},
}

// visibility says, for every just-os icon that runs a script (and the tray),
// when the bar shows it: the reason it can be missing, or "" for one that is always there.
var visibility = map[string]string{
	"custom/idle":       "",
	"custom/nightlight": "",
	"custom/agents":     "",
	"custom/updates":    "Shows only for a kernel update, or updates after a week",
	"custom/nosleep":    "Shows only while sleep is disabled",
	"custom/recording":  "Shows only while recording",
	"custom/drives":     "Shows only while a USB drive is plugged in",
	"custom/vpn":        "",
	"tray":              "Shows only while an app uses the tray",
}

// name is the readable name of a module.
func name(id string) string {
	if k, ok := known[id]; ok {
		return k[0]
	}
	s := id[strings.LastIndex(id, "/")+1:]
	r := []rune(strings.NewReplacer("-", " ", "_", " ").Replace(s))
	if len(r) > 0 {
		r[0] = unicode.ToUpper(r[0])
	}
	return string(r)
}

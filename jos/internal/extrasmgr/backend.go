// Package extrasmgr is `jos extras`: see the just-os extras, switch them on
// and uninstall them. The window and the command line share one code path.
package extrasmgr

import (
	"regexp"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
)

// Status says where an extra stands.
type Status int

const (
	Off     Status = iota // not in the extras file, not applied
	On                    // in the extras file and applied (or applied, file gone)
	Pending               // in the extras file, not applied yet (run jos sync)
	Layer                 // switched on by a shared layer, not by your repo
)

func (s Status) String() string {
	return [...]string{"off", "on", "pending", "layer"}[s]
}

// Extra is one directory under extras/ in the share.
type Extra struct {
	Name   string
	Desc   string // first line of its README
	Status Status
	Layer  string // for Status Layer: the layer that lists it
}

// Keep is a package that uninstalling an extra leaves in place.
type Keep struct{ Pkg, Why string }

// Plan is what uninstalling one extra does.
type Plan struct {
	Name     string
	Scripts  []string // uninstall/NN-*.sh, run first
	Remove   []string // packages to remove
	Keep     []Keep
	Also     []string // other packages pacman removes with them (no longer needed)
	Fallback bool     // no record of what the extra installed: guessed from its package list
	Err      string   // pacman refuses (something else needs the packages)
}

// Backend is everything the window needs from the system.
type Backend interface {
	Extras() ([]Extra, error)
	PlanRemove(names []string) ([]Plan, error)
	// ApplyCmd switches the add names on and uninstalls the remove names. The
	// command may take over the terminal; it ends with an opMsg.
	ApplyCmd(add, remove []string) tea.Cmd
}

// RemovalSet decides which packages uninstalling an extra removes.
//
// pkgs is the extra's package list. When have is true, recorded holds the
// packages that were not installed before the extra was switched on, and only
// those are candidates. Otherwise (the extra predates the record) the whole
// list is the candidate set, and fallback is true. protected maps a package to
// the reason it must stay (a default package, your own list, another extra).
// A candidate that is not installed is dropped silently.
func RemovalSet(pkgs, recorded []string, have bool, protected map[string]string, installed func(string) bool) (remove []string, keep []Keep, fallback bool) {
	cand := recorded
	if !have {
		cand, fallback = pkgs, true
	}
	for _, p := range cand {
		if slices.Contains(remove, p) || slices.ContainsFunc(keep, func(k Keep) bool { return k.Pkg == p }) {
			continue
		}
		switch why, ok := protected[p]; {
		case !installed(p):
		case ok:
			keep = append(keep, Keep{p, why})
		default:
			remove = append(remove, p)
		}
	}
	return remove, keep, fallback
}

// EditList adds and removes names in the text of an extras file. Comments and
// other lines stay as they are; a name already listed is not added twice.
func EditList(text string, add, remove []string) string {
	var out []string
	listed := map[string]bool{}
	for _, line := range strings.Split(strings.TrimRight(text, "\n"), "\n") {
		code := line
		if i := strings.Index(code, "#"); i >= 0 {
			code = code[:i]
		}
		if f := strings.Fields(code); len(f) > 0 && slices.Contains(remove, f[0]) {
			continue
		}
		for _, f := range strings.Fields(code) {
			listed[f] = true
		}
		out = append(out, line)
	}
	if len(out) == 1 && out[0] == "" {
		out = nil
	}
	for _, n := range add {
		if !listed[n] {
			out = append(out, n)
			listed[n] = true
		}
	}
	if len(out) == 0 {
		return ""
	}
	return strings.Join(out, "\n") + "\n"
}

var breaks = regexp.MustCompile(`removing (\S+) breaks dependency '[^']*' required by (\S+)`)

// Settle asks pacman (through dry, which runs `pacman -Rs -p` on a set and
// returns its output and whether it accepted) what removing remove would take
// out. A package that pacman says another, staying package needs is dropped
// from the set and returned in keep ("needed by udiskie"); then it asks again.
// also lists what pacman removes besides remove. msg is pacman's refusal when
// it still refuses after that (a blocker that is not in remove, or no progress).
func Settle(remove []string, dry func(set []string) (string, bool)) (rm []string, keep []Keep, also []string, msg string) {
	rm = slices.Clone(remove)
	needed := map[string][]string{}
	for range len(remove) + 1 {
		if len(rm) == 0 {
			return rm, keep, nil, ""
		}
		out, ok := dry(rm)
		if ok {
			for _, l := range strings.Fields(out) {
				if !slices.Contains(rm, l) {
					also = append(also, l)
				}
			}
			return rm, keep, also, ""
		}
		progress := false
		for _, m := range breaks.FindAllStringSubmatch(out, -1) {
			pkg, by := m[1], m[2]
			if !slices.Contains(rm, pkg) && !slices.ContainsFunc(keep, func(k Keep) bool { return k.Pkg == pkg }) {
				continue
			}
			if !slices.Contains(needed[pkg], by) {
				needed[pkg] = append(needed[pkg], by)
			}
			if i := slices.Index(rm, pkg); i >= 0 {
				rm = slices.Delete(rm, i, i+1)
				keep = append(keep, Keep{Pkg: pkg})
				progress = true
			}
		}
		for i := range keep {
			keep[i].Why = "needed by " + strings.Join(needed[keep[i].Pkg], ", ")
		}
		if !progress {
			return rm, keep, nil, pacmanError(out)
		}
	}
	return rm, keep, nil, "pacman still refuses to remove them"
}

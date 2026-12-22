package top

import (
	"cmp"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// This is list() of bin/jos-memory in Go; keep the two the same.

// Proc is one process of this user.
type Proc struct {
	PID, PPID int
	Name      string // first word of Name: in status, as jos-memory has it
	Bytes     uint64 // RssAnon + VmSwap
	Ticks     uint64 // utime + stime
	Cgroup    string // the 0:: line
}

// Term is a live local hc terminal.
type Term struct {
	PID            int
	Address, Title string
}

// Win is a Hyprland window.
type Win struct {
	PID   int
	Title string
}

// minProgram hides small programs, as jos-memory does.
const minProgram = 100 << 20

// The desktop itself and what holds the terminals: never offered, and what
// they started counts on its own.
var (
	baseRe  = regexp.MustCompile(`^(systemd|\(sd-pam\)|Hyprland|start-hyprland|herdr-core|login|dbus-.*|bash|sh|sshd.*|timeout|nice|setsid|systemd-run)$`)
	keepRe  = regexp.MustCompile(`^(waybar|mako|hypr.*|swaybg|fuzzel|jos-.*|pipewire.*|wireplumber|xdg-.*|Xwayland|ssh-agent|gnome-keyring.*|gpg-agent|hc-tui|hc)$`)
	sliceRe = regexp.MustCompile(`/user@[0-9]+\.service/app\.slice/`)
)

// group sums memory and CPU per thing that can be closed: the hc terminal a
// process runs in, else its systemd service, else the program that started it.
// cpu is percent per PID (may be nil). Biggest memory first.
func group(procs []Proc, terms []Term, wins []Win, cpu map[int]float64) []Program {
	byPID := map[int]Proc{}
	for _, p := range procs {
		byPID[p.PID] = p
	}
	term := map[int]Term{}
	for _, t := range terms {
		term[t.PID] = t
	}
	nwin, wtitle := map[int]int{}, map[int]string{}
	for _, w := range wins {
		nwin[w.PID]++
		wtitle[w.PID] = w.Title
	}

	sums := map[string]*Program{}
	for _, p := range procs {
		var prog Program
		r, depth := p, 0
		for q, ok := p, true; ok && depth <= len(procs); q, ok = byPID[q.PPID] {
			depth++
			if t, found := term[q.PID]; found {
				prog = Program{Kind: "terminal", ID: t.Address, Name: t.Title}
				break
			}
			if !baseRe.MatchString(q.Name) {
				r = q
			}
		}
		if prog.Kind == "" {
			if baseRe.MatchString(r.Name) || keepRe.MatchString(r.Name) {
				continue
			}
			unit := r.Cgroup[strings.LastIndexByte(r.Cgroup, '/')+1:]
			if sliceRe.MatchString(r.Cgroup) && strings.HasSuffix(unit, ".service") &&
				!strings.HasPrefix(unit, "hc-") && !strings.HasPrefix(unit, "dbus-") {
				name := strings.TrimSuffix(unit, ".service")
				if strings.HasPrefix(unit, "run-") {
					name = r.Name
				}
				prog = Program{Kind: "service", ID: unit, Name: name}
			} else {
				prog = Program{Kind: "app", ID: strconv.Itoa(r.PID), Name: r.Name}
			}
		}
		// A run- unit is labelled by process name, so the label is in the key.
		key := prog.Key() + "\t" + prog.Name
		s := sums[key]
		if s == nil {
			s = &prog
			sums[key] = s
		}
		s.Bytes += p.Bytes
		s.CPU += cpu[p.PID]
		if n := nwin[p.PID]; n > 0 {
			s.Windows += n
			s.Title = wtitle[p.PID]
		}
	}
	var out []Program
	for _, s := range sums {
		if s.Bytes >= minProgram {
			if s.Windows != 1 {
				s.Title = ""
			}
			out = append(out, *s)
		}
	}
	slices.SortFunc(out, func(a, b Program) int {
		return cmp.Or(cmp.Compare(b.Bytes, a.Bytes), cmp.Compare(a.Key(), b.Key()))
	})
	return out
}

// tree returns root and all its descendants; parent maps PID to parent PID.
func tree(parent map[int]int, root int) []int {
	kids := map[int][]int{}
	for p, pp := range parent {
		kids[pp] = append(kids[pp], p)
	}
	out := []int{root}
	seen := map[int]bool{root: true}
	for i := 0; i < len(out); i++ {
		k := kids[out[i]]
		slices.Sort(k)
		for _, c := range k {
			if !seen[c] {
				seen[c] = true
				out = append(out, c)
			}
		}
	}
	return out
}

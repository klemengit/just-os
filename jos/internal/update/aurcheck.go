package update

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/charmbracelet/x/term"

	"github.com/just-os/jos/internal/style"
)

const aurSearch = "https://aur.archlinux.org/rpc/v5/search/"

// Held is an AUR package that was not installed or updated, and why.
type Held struct{ Name, Why string }

// checker is the outside world of the AUR check; tests replace the parts.
type checker struct {
	info      func(names []string) (map[string]aurInfo, error)
	providers func(dep string) ([]string, error) // AUR packages that provide dep
	missing   func(deps []string) []string       // deps that neither an installed nor an official package meets
	ask       func(q string) bool                // default no
	now       func() time.Time
}

func newChecker() checker {
	return checker{
		info: func(names []string) (map[string]aurInfo, error) { return fetchInfo(aurRPC, names) },
		providers: func(dep string) ([]string, error) {
			m, err := getInfo(aurSearch + url.PathEscape(dep) + "?by=provides")
			var names []string
			for n := range m {
				names = append(names, n)
			}
			slices.Sort(names)
			return names, err
		},
		missing: missingDeps,
		ask:     askNo,
		now:     time.Now,
	}
}

// missingDeps returns the dependencies that would have to come from the AUR.
func missingDeps(deps []string) []string {
	if len(deps) == 0 {
		return nil
	}
	// prints the unmet ones and then exits with 127
	out, err := exec.Command("pacman", append([]string{"-T", "--"}, deps...)...).Output()
	unmet := strings.Fields(string(out))
	var ee *exec.ExitError
	if err != nil && !(errors.As(err, &ee) && ee.ExitCode() == 127) {
		unmet = deps // unknown: count none as installed
	}
	var ms []string
	for _, d := range unmet {
		if exec.Command("pacman", "-Spdd", "--noconfirm", "--", d).Run() != nil {
			ms = append(ms, d)
		}
	}
	return ms
}

// lookup is what the AUR says about some packages and everything they pull in from it.
type lookup struct {
	info   map[string]aurInfo
	needs  map[string][]string // package -> dependencies that must come from the AUR
	offers map[string][]string // such a dependency -> AUR packages that meet it
}

func (c checker) lookup(names []string) (*lookup, error) {
	l := &lookup{map[string]aurInfo{}, map[string][]string{}, map[string][]string{}}
	asked := map[string]bool{}
	fetch := func(names []string) error {
		var ask []string
		for _, n := range names {
			if !asked[n] {
				asked[n] = true
				ask = append(ask, n)
			}
		}
		if len(ask) == 0 {
			return nil
		}
		m, err := c.info(ask)
		for n, in := range m {
			l.info[n] = in
		}
		return err
	}
	seen := map[string]bool{}
	for queue := names; len(queue) > 0; {
		if err := fetch(queue); err != nil {
			return nil, err
		}
		var deps []string
		for _, n := range queue {
			seen[n] = true
			deps = append(deps, l.info[n].deps()...)
		}
		slices.Sort(deps)
		missing := c.missing(slices.Compact(deps))
		var fresh []string // dependency names not looked up yet
		for _, n := range queue {
			for _, d := range l.info[n].deps() {
				if !slices.Contains(missing, d) {
					continue
				}
				name := depName(d)
				l.needs[n] = append(l.needs[n], name)
				if _, ok := l.offers[name]; !ok {
					l.offers[name] = nil
					fresh = append(fresh, name)
				}
			}
		}
		if err := fetch(fresh); err != nil {
			return nil, err
		}
		queue = nil
		for _, d := range fresh {
			// Like yay: a package of that name, else one that provides it. yay
			// lets you choose between several, so all of them are checked.
			offers := []string{d}
			if _, ok := l.info[d]; !ok {
				var err error
				if offers, err = c.providers(d); err != nil {
					return nil, err
				}
			}
			l.offers[d] = offers
			for _, o := range offers {
				if !seen[o] {
					seen[o] = true
					queue = append(queue, o)
				}
			}
		}
	}
	return l, nil
}

// depName is a dependency without its version ("foo>=2" -> "foo").
func depName(d string) string {
	if i := strings.IndexAny(d, "<>="); i >= 0 {
		return d[:i]
	}
	return d
}

// pulls lists the AUR packages that name brings in, and the dependencies nothing offers.
func (l *lookup) pulls(name string) (pkgs, unknown []string) {
	seen := map[string]bool{name: true}
	var walk func(string)
	walk = func(n string) {
		for _, d := range l.needs[n] {
			if len(l.offers[d]) == 0 && !slices.Contains(unknown, d) {
				unknown = append(unknown, d)
			}
			for _, o := range l.offers[d] {
				if !seen[o] {
					seen[o] = true
					pkgs = append(pkgs, o)
					walk(o)
				}
			}
		}
	}
	walk(name)
	return pkgs, unknown
}

// reasons is holdReasons for name and for everything it pulls in.
func (l *lookup) reasons(name string, stored map[string]string, now time.Time) []string {
	rs := holdReasons(name, l.info, stored, now)
	pkgs, unknown := l.pulls(name)
	for _, p := range pkgs {
		if why := holdReasons(p, l.info, stored, now); len(why) > 0 {
			rs = append(rs, "needs "+p+" from the AUR ("+strings.Join(why, "; ")+")")
		}
	}
	for _, d := range unknown {
		rs = append(rs, "needs "+d+", which was not found")
	}
	return rs
}

// state is what must stay the same between the check and the build.
func (l *lookup) state(name string) map[string]aurInfo {
	pkgs, _ := l.pulls(name)
	m := map[string]aurInfo{}
	for _, p := range append(pkgs, name) {
		in, ok := l.info[p]
		if !ok {
			continue
		}
		in.Depends, in.MakeDepends, in.CheckDepends = nil, nil, nil // LastModified covers them
		m[p] = in
	}
	return m
}

// vet checks names, asks about each risky one (question has one %s, the name),
// and checks the approved ones again, as the AUR may have changed meanwhile.
// versions is an optional text shown after a name.
func (c checker) vet(names []string, versions map[string]string, question string) (ok []string, held []Held, l *lookup, err error) {
	if l, err = c.lookup(names); err != nil {
		return nil, nil, nil, err
	}
	stored, now := loadMaintainers(), c.now()
	var risky []Held
	for _, n := range names {
		if rs := l.reasons(n, stored, now); len(rs) > 0 {
			risky = append(risky, Held{n, strings.Join(rs, "; ")})
		}
	}
	if len(risky) > 0 {
		say("", style.Yellow, "Held back (new or changed in the AUR):")
		for _, h := range risky {
			fmt.Println("  " + h.Name + "  " + versions[h.Name] + muted(h.Why))
		}
	}
	for _, h := range risky {
		// not in the AUR: yay would take another package that provides the name
		if _, there := l.info[h.Name]; !there || !c.ask(fmt.Sprintf(question, h.Name)) {
			held = append(held, h)
		}
	}
	var approved []string
	for _, n := range names {
		if !slices.ContainsFunc(held, func(h Held) bool { return h.Name == n }) {
			approved = append(approved, n)
		}
	}
	if len(approved) == 0 {
		return nil, held, l, nil
	}

	again, err := c.lookup(approved)
	for _, n := range approved {
		why := ""
		if err != nil {
			why = "could not check it again just before building: " + err.Error()
		} else if !reflect.DeepEqual(l.state(n), again.state(n)) {
			why = "it, or a package it needs, changed in the AUR since the check a moment ago"
		}
		if why == "" {
			ok = append(ok, n)
			continue
		}
		say("", style.Yellow, "Held back: "+n+"  "+muted(why))
		held = append(held, Held{n, why})
	}
	return ok, held, l, nil
}

// aurTargets names packages so that yay takes them from the AUR only.
func aurTargets(names []string) []string {
	var ts []string
	for _, n := range names {
		ts = append(ts, "aur/"+n)
	}
	return ts
}

// recordInstalled stores the maintainers of the packages in info that are now
// installed: new ones, and known ones that are at the checked version (yay also
// succeeds when an update is skipped in its own menu). Held ones are never
// stored: their new maintainer was not approved.
func recordInstalled(info map[string]aurInfo, held []Held) {
	for _, h := range held {
		delete(info, h.Name)
	}
	out, _ := exec.Command("pacman", "-Qm").Output()
	stored := loadMaintainers()
	_ = saveMaintainers(withApproved(stored, info, toRecord(string(out), info, stored)))
}

// toRecord picks the packages for recordInstalled; installed is `pacman -Qm` output.
func toRecord(installed string, info map[string]aurInfo, stored map[string]string) []string {
	var names []string
	for _, line := range strings.Split(installed, "\n") {
		f := strings.Fields(line)
		if len(f) != 2 {
			continue
		}
		in, ok := info[f[0]]
		if _, known := stored[f[0]]; ok && (!known || in.Version == f[1]) {
			names = append(names, f[0])
		}
	}
	return names
}

// InstallNew installs AUR packages with yay after the same check as for
// updates. Risky ones are asked about one by one; without a terminal (the
// installer) nothing is asked and they are skipped.
func InstallNew(names []string) (skipped []Held, err error) { return newChecker().install(names) }

func (c checker) install(names []string) (skipped []Held, err error) {
	ok, skipped, l, err := c.vet(names, nil, "Install %s anyway?")
	if err != nil {
		say("", style.Yellow, "AUR check failed ("+err.Error()+"), so risky packages cannot be held back.")
		if !c.ask("Install without the check: " + strings.Join(names, " ") + "?") {
			for _, n := range names {
				skipped = append(skipped, Held{n, "the AUR check failed (" + err.Error() + ")"})
			}
			return skipped, nil
		}
		ok, l = names, &lookup{}
	}
	if len(ok) == 0 {
		return skipped, nil
	}
	err = run(false, "yay", append([]string{"-S", "--needed"}, aurTargets(ok)...)...)
	recordInstalled(l.info, skipped)
	return skipped, err
}

// RunInstall is the hidden `jos aur-install NAME...`, used by jos-menu.
func RunInstall(names []string) int {
	if len(names) == 0 {
		fmt.Fprintln(os.Stderr, "usage: jos aur-install NAME...")
		return 2
	}
	skipped, err := InstallNew(names)
	for _, h := range skipped {
		say("", style.Yellow, "Not installed: "+h.Name)
	}
	if err != nil {
		say("", style.Yellow, "yay failed: "+err.Error())
		return 1
	}
	return 0
}

// stdinIsTerminal reports whether somebody can answer a question.
func stdinIsTerminal() bool { return term.IsTerminal(os.Stdin.Fd()) }

package extrasmgr

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/term"
	"github.com/just-os/jos/internal/sync"
)

// Manager is the real backend. Paths are fields so tests can point them at
// temporary directories.
type Manager struct {
	Home, Data, State, Share string
	Installed                func(pkg string) bool

	Out io.Writer
	In  *bufio.Reader

	DryRun bool
	Yes    bool   // skip the y/N question
	Commit string // "ask" (default), "yes" or "no"
	Pause  bool   // wait for Enter at the end (when run from the window)
}

// NewSys returns a Manager for this user and machine.
func NewSys() *Manager {
	home, _ := os.UserHomeDir()
	share := "/usr/share/just-os"
	if v := os.Getenv("JOS_SHARE"); v != "" {
		share = v
	}
	return &Manager{
		Home:      home,
		Data:      filepath.Join(home, ".local/share/jos-home"),
		State:     filepath.Join(home, ".local/state/just-os"),
		Share:     share,
		Installed: func(p string) bool { return exec.Command("pacman", "-Qq", p).Run() == nil },
		Out:       os.Stdout,
		In:        bufio.NewReader(os.Stdin),
		Commit:    "ask",
	}
}

func (m *Manager) say(format string, a ...any) { fmt.Fprintf(m.Out, format+"\n", a...) }

func read(path string) string {
	b, _ := os.ReadFile(path)
	return string(b)
}

func (m *Manager) extrasFile() string { return filepath.Join(m.Data, "extras") }
func (m *Manager) statePath() string  { return filepath.Join(m.State, "extras") }

// layerDirs lists the checked-out shared layers (one level).
func (m *Manager) layerDirs() []string {
	ents, _ := os.ReadDir(filepath.Join(m.Data, "layers"))
	var out []string
	for _, e := range ents {
		if e.IsDir() {
			out = append(out, filepath.Join(m.Data, "layers", e.Name()))
		}
	}
	return out
}

func (m *Manager) available() []string {
	ents, _ := os.ReadDir(filepath.Join(m.Share, "extras"))
	var out []string
	for _, e := range ents {
		if e.IsDir() {
			out = append(out, e.Name())
		}
	}
	sort.Strings(out)
	return out
}

func (m *Manager) extraDir(n string) string { return filepath.Join(m.Share, "extras", n) }

func firstLine(s string) string {
	for _, l := range strings.Split(s, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			return l
		}
	}
	return ""
}

// Extras lists every available extra with its status.
func (m *Manager) Extras() ([]Extra, error) {
	inFile := sync.ParsePackages(read(m.extrasFile()))
	applied := strings.Fields(read(m.statePath()))
	layers := map[string]string{}
	for _, d := range m.layerDirs() {
		for _, n := range sync.ParsePackages(read(filepath.Join(d, "extras"))) {
			layers[n] = filepath.Base(d)
		}
	}
	var out []Extra
	for _, n := range m.available() {
		e := Extra{Name: n, Desc: firstLine(read(filepath.Join(m.extraDir(n), "README")))}
		switch l, viaLayer := layers[n]; {
		case slices.Contains(inFile, n) && slices.Contains(applied, n):
			e.Status = On
		case slices.Contains(inFile, n):
			e.Status = Pending
		case viaLayer:
			e.Status, e.Layer = Layer, l
		case slices.Contains(applied, n):
			e.Status = On
		}
		out = append(out, e)
	}
	return out, nil
}

// protectedPkgs maps packages that must stay to the reason, for removing the
// extras in gone. Defaults come first, then your own lists, then other extras.
func (m *Manager) protectedPkgs(gone []string) map[string]string {
	prot := map[string]string{}
	set := func(why string, files ...string) {
		for _, f := range files {
			for _, p := range sync.ParsePackages(read(f)) {
				if _, ok := prot[p]; !ok {
					prot[p] = why
				}
			}
		}
	}
	for _, d := range []string{m.Share, filepath.Join(m.Share, "config")} {
		set("a just-os default", filepath.Join(d, "packages"), filepath.Join(d, "packages-aur"))
	}
	own := []string{filepath.Join(m.Data, "packages")}
	for _, d := range m.layerDirs() {
		own = append(own, filepath.Join(d, "packages"))
	}
	set("in your packages file", own...)

	on := sync.ParsePackages(read(m.extrasFile()))
	on = append(on, strings.Fields(read(m.statePath()))...)
	for _, d := range m.layerDirs() {
		on = append(on, sync.ParsePackages(read(filepath.Join(d, "extras")))...)
	}
	for _, n := range on {
		if !slices.Contains(gone, n) && !strings.ContainsAny(n, "/.") {
			set("used by extra "+n, filepath.Join(m.extraDir(n), "packages"))
		}
	}
	return prot
}

var scriptName = regexp.MustCompile(`^\d\d-.*\.sh$`)

func (m *Manager) uninstallScripts(n string) []string {
	ents, _ := os.ReadDir(filepath.Join(m.extraDir(n), "uninstall"))
	var out []string
	for _, e := range ents {
		if !e.IsDir() && scriptName.MatchString(e.Name()) {
			out = append(out, e.Name())
		}
	}
	sort.Strings(out)
	return out
}

// PlanRemove works out what uninstalling each of names does.
func (m *Manager) PlanRemove(names []string) ([]Plan, error) {
	prot := m.protectedPkgs(names)
	var plans []Plan
	for _, n := range names {
		p := Plan{Name: n, Scripts: m.uninstallScripts(n)}
		pkgs := sync.ParsePackages(read(filepath.Join(m.extraDir(n), "packages")))
		recPath := sync.RecordPath(m.State, n)
		_, statErr := os.Stat(recPath)
		p.Remove, p.Keep, p.Fallback = RemovalSet(pkgs, sync.ParsePackages(read(recPath)), statErr == nil, prot, m.Installed)
		if len(p.Remove) > 0 {
			// ask pacman what it would take out (it needs no root for this)
			var keep []Keep
			p.Remove, keep, p.Also, p.Err = Settle(p.Remove, func(set []string) (string, bool) {
				out, err := exec.Command("pacman", append([]string{"-Rs", "-p", "--print-format", "%n"}, set...)...).CombinedOutput()
				return string(out), err == nil
			})
			p.Keep = append(p.Keep, keep...)
		}
		plans = append(plans, p)
	}
	return plans, nil
}

func pacmanError(out string) string {
	var msg []string
	for _, l := range strings.Split(out, "\n") {
		if l = strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(l, "error:"), "::")); l != "" && !strings.HasPrefix(l, "failed to prepare") {
			msg = append(msg, l)
		}
	}
	if len(msg) == 0 {
		return "pacman refuses to remove them"
	}
	return strings.Join(msg, "; ")
}

// ApplyCmd runs `jos extras _apply` in the terminal (the window suspends).
func (m *Manager) ApplyCmd(add, remove []string) tea.Cmd {
	self, err := os.Executable()
	if err != nil {
		return func() tea.Msg { return opMsg{err: err} }
	}
	args := []string{"extras", "_apply", "--yes", "--pause"}
	for _, n := range add {
		args = append(args, "add:"+n)
	}
	for _, n := range remove {
		args = append(args, "remove:"+n)
	}
	return tea.ExecProcess(exec.Command(self, args...), func(err error) tea.Msg {
		if err != nil {
			return opMsg{err: fmt.Errorf("not finished, see the output above")}
		}
		return opMsg{text: "Done"}
	})
}

// ---- command line path ----

func (m *Manager) ask(q string) bool {
	if m.Yes {
		return true
	}
	fmt.Fprintf(m.Out, "%s [y/N] ", q)
	l, _ := m.In.ReadString('\n')
	l = strings.ToLower(strings.TrimSpace(l))
	return l == "y" || l == "yes"
}

func (m *Manager) run(dir string, name string, args ...string) error {
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "HOME="+m.Home)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stderr, os.Stderr
	return cmd.Run()
}

// PrintPlan writes a plan as plain lines.
func (m *Manager) PrintPlan(p Plan) {
	m.say("Uninstall %s", p.Name)
	for _, s := range p.Scripts {
		m.say("  runs      %s", s)
	}
	if len(p.Remove) == 0 {
		m.say("  removes   no packages")
	} else {
		m.say("  removes   %s", strings.Join(p.Remove, " "))
	}
	if len(p.Also) > 0 {
		m.say("  and       %s (no longer needed)", strings.Join(p.Also, " "))
	}
	for _, k := range p.Keep {
		m.say("  keeps     %s (%s)", k.Pkg, k.Why)
	}
	if p.Fallback {
		m.say("  note      no record of what %s installed; its package list is used", p.Name)
	}
	if p.Err != "" {
		m.say("  problem   %s", p.Err)
	}
}

func (m *Manager) writeExtras(add, remove []string) error {
	if err := os.MkdirAll(m.Data, 0o755); err != nil {
		return err
	}
	cur := read(m.extrasFile())
	next := EditList(cur, add, remove)
	if next == cur {
		return nil
	}
	return os.WriteFile(m.extrasFile(), []byte(next), 0o644)
}

// Apply switches the add names on and uninstalls the remove names, as the
// window and `jos extras add|remove` both do. It returns the exit code.
func (m *Manager) Apply(add, remove []string) int {
	code := m.apply(add, remove)
	if m.Pause {
		fmt.Fprint(m.Out, "\nPress Enter to close ")
		m.In.ReadString('\n')
	}
	return code
}

func (m *Manager) apply(add, remove []string) int {
	if _, err := os.Stat(filepath.Join(m.Data, ".git")); err != nil {
		m.say("jos extras: no personal repo yet: run `jos sync <url-or-path>` first")
		return 1
	}
	list, _ := m.Extras()
	by := map[string]Extra{}
	for _, e := range list {
		by[e.Name] = e
	}
	for _, n := range add {
		if _, ok := by[n]; !ok {
			m.say("jos extras: no extra named %q (see: jos extras list)", n)
			return 2
		}
	}
	for _, n := range remove {
		e, ok := by[n]
		switch {
		case !ok:
			m.say("jos extras: no extra named %q (see: jos extras list)", n)
			return 2
		case e.Status == Layer:
			m.say("jos extras: %s is switched on by the layer %s; remove it there", n, e.Layer)
			return 2
		}
	}

	// Pull before the extras file is edited: jos sync does not pull a checkout
	// with local changes. A failed pull is reported and does not stop us.
	if !m.DryRun {
		sync.PullPersonal(m.Data, m.Out)
	}

	var plans []Plan
	if len(remove) > 0 {
		plans, _ = m.PlanRemove(remove)
		for _, p := range plans {
			m.PrintPlan(p)
			if p.Err != "" {
				m.say("jos extras: nothing changed")
				return 1
			}
		}
	}
	if m.DryRun {
		for _, n := range add {
			m.say("Switch on %s: would add it to the extras file and run jos sync", n)
		}
		m.say("dry run, nothing changed")
		return 0
	}
	if len(remove) > 0 && !m.ask("Go ahead?") {
		m.say("Cancelled, nothing changed")
		return 1
	}

	for _, p := range plans {
		if err := m.uninstall(p); err != nil {
			m.say("jos extras: %s: %v (the extras file is unchanged)", p.Name, err)
			return 1
		}
	}
	if err := m.writeExtras(add, remove); err != nil {
		m.say("jos extras: %v", err)
		return 1
	}
	code := 0
	if len(add) > 0 {
		m.say("Running jos sync")
		if c := sync.Run([]string{"--no-pull"}, time.Now()); c != 0 {
			m.say("jos sync reported problems; run jos sync again after fixing them")
			code = 1
		}
	} else {
		m.dropFromState(remove)
	}
	m.offerCommit(add, remove)
	return code
}

// uninstall runs the extra's uninstall scripts, removes its packages and
// forgets its setup and record, so switching it on again starts clean.
func (m *Manager) uninstall(p Plan) error {
	for _, s := range p.Scripts {
		m.say("Running %s", s)
		if err := m.run(m.Home, "bash", filepath.Join(m.extraDir(p.Name), "uninstall", s)); err != nil {
			return fmt.Errorf("uninstall script %s: %w", s, err)
		}
	}
	if len(p.Remove) > 0 {
		m.say("Removing %s", strings.Join(p.Remove, " "))
		args := append([]string{"pacman", "-Rns", "--noconfirm"}, p.Remove...)
		if err := m.run(m.Home, "sudo", args...); err != nil {
			return fmt.Errorf("pacman: %w", err)
		}
	}
	os.Remove(sync.RecordPath(m.State, p.Name))
	done := filepath.Join(m.State, "setup-done")
	var keep []string
	for _, l := range strings.Fields(read(done)) {
		if !strings.HasPrefix(l, "extras/"+p.Name+"/") {
			keep = append(keep, l)
		}
	}
	if len(keep) > 0 {
		keep = append(keep, "")
	}
	if _, err := os.Stat(done); err == nil {
		os.WriteFile(done, []byte(strings.Join(keep, "\n")), 0o644)
	}
	return nil
}

// dropFromState takes names out of the applied list (jos sync would do the
// same, but it also pulls and runs everything else).
func (m *Manager) dropFromState(names []string) {
	var keep []string
	for _, n := range strings.Fields(read(m.statePath())) {
		if !slices.Contains(names, n) {
			keep = append(keep, n)
		}
	}
	out := strings.Join(keep, "\n")
	if out != "" {
		out += "\n"
	}
	os.WriteFile(m.statePath(), []byte(out), 0o644)
}

func commitMessage(add, remove []string) string {
	var parts []string
	if len(add) > 0 {
		parts = append(parts, "add "+strings.Join(add, ", "))
	}
	if len(remove) > 0 {
		parts = append(parts, "remove "+strings.Join(remove, ", "))
	}
	return "Extras: " + strings.Join(parts, ", ")
}

func isTerminal(f *os.File) bool { return term.IsTerminal(f.Fd()) }

// offerCommit commits the extras file in the personal repo (never pushes).
func (m *Manager) offerCommit(add, remove []string) {
	git := func(args ...string) (string, error) {
		out, err := exec.Command("git", append([]string{"-C", m.Data}, args...)...).CombinedOutput()
		return strings.TrimSpace(string(out)), err
	}
	if st, _ := git("status", "--porcelain", "--", "extras"); st == "" {
		return
	}
	msg := commitMessage(add, remove)
	switch m.Commit {
	case "no":
		m.say("Not committed: the extras file in %s has the change", m.Data)
		return
	case "ask":
		if !isTerminal(os.Stdin) {
			m.say("Not committed (not a terminal); use --commit to commit")
			return
		}
		saved := m.Yes
		m.Yes = false
		ok := m.ask(fmt.Sprintf("Commit \"%s\" in your personal repo?", msg))
		m.Yes = saved
		if !ok {
			m.say("Not committed")
			return
		}
	}
	if out, err := git("add", "--", "extras"); err != nil {
		m.say("git add: %s", out)
		return
	}
	if out, err := git("commit", "-q", "-m", msg, "--", "extras"); err != nil {
		m.say("git commit: %s", out)
		return
	}
	m.say("Committed: %s (not pushed)", msg)
}

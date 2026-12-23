// Package sync is `jos sync`: it applies a personal repo (and its shared
// layers) to this machine: config repos, packages, linked files, setup scripts.
package sync

import (
	"bytes"
	"context"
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

	"github.com/just-os/jos/internal/update"
)

// Syncer holds the paths and counters of one run.
type Syncer struct {
	Home   string // ~
	Data   string // ~/.local/share/jos-home
	State  string // ~/.local/state/just-os
	Share  string // /usr/share/just-os (extras/<name>/ lives here)
	DryRun bool
	NoPull bool // the personal repo was just pulled (jos extras does it before editing)
	Out    io.Writer
	Now    func() time.Time
	// Reload reloads Hyprland and returns its config errors. Nil means the
	// real thing (hyprctl); tests replace it.
	Reload func() (string, error)
	// InstallAUR checks and installs AUR packages and returns the skipped ones.
	// Nil means the real thing; tests replace it.
	InstallAUR func(names []string) ([]update.Held, error)

	ctx                            context.Context // set: the pull can be stopped
	waiting                        []string        // AUR packages skipped in this run
	hyprChanged                    bool
	changed, ok, skipped, problems int
}

// step is one layer or the personal repo, in apply order.
type step struct {
	Name string
	Dir  string
}

func (s *Syncer) date() string { return s.Now().Format("2006-01-02") }

func (s *Syncer) say(word, format string, a ...any) {
	fmt.Fprintf(s.Out, "%-8s %s\n", word, fmt.Sprintf(format, a...))
	switch word {
	case "ok":
		s.ok++
	case "skip":
		s.skipped++
	case "fail":
		s.problems++
	default:
		s.changed++
	}
}

func (s *Syncer) short(p string) string {
	if r, err := filepath.Rel(s.Home, p); err == nil && !strings.HasPrefix(r, "..") {
		return "~/" + r
	}
	return p
}

func git(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	err := cmd.Run()
	if err != nil {
		msg := strings.TrimSpace(errb.String())
		if msg == "" {
			msg = err.Error()
		}
		return "", fmt.Errorf("%s", firstLine(msg))
	}
	return strings.TrimSpace(out.String()), nil
}

func firstLine(s string) string {
	if i := strings.Index(s, "\n"); i >= 0 {
		return s[:i]
	}
	return s
}

// Run starts `jos sync`. It returns the process exit code.
func Run(args []string, t0 time.Time) int {
	home, err := os.UserHomeDir()
	if err != nil {
		fmt.Fprintln(os.Stderr, "jos sync:", err)
		return 1
	}
	s := &Syncer{
		Home:  home,
		Data:  filepath.Join(home, ".local/share/jos-home"),
		State: filepath.Join(home, ".local/state/just-os"),
		Share: "/usr/share/just-os",
		Out:   os.Stdout,
		Now:   time.Now,
	}
	var url string
	for _, a := range args {
		switch {
		case a == "--dry-run" || a == "-n":
			s.DryRun = true
		case a == "--no-pull":
			s.NoPull = true
		case a == "-h" || a == "--help":
			fmt.Fprintln(os.Stderr, "usage: jos sync [--dry-run] [url-or-path]\n\nFirst time give the personal repo (URL or path); later no argument pulls and applies again.\nThe extras file there switches on optional parts from /usr/share/just-os/extras.")
			return 0
		case strings.HasPrefix(a, "-"):
			fmt.Fprintf(os.Stderr, "jos sync: unknown flag %q\n", a)
			return 2
		case url == "":
			url = a
		default:
			fmt.Fprintln(os.Stderr, "jos sync: only one repo argument")
			return 2
		}
	}
	if err := s.Sync(url); err != nil {
		fmt.Fprintln(os.Stderr, "jos sync:", err)
		return 1
	}
	if s.problems > 0 {
		return 1
	}
	return 0
}

// PullPersonal fast-forwards the personal repo in data, as jos sync does first
// (and says what it did, or why it did not, on out).
func PullPersonal(data string, out io.Writer) {
	s := &Syncer{Data: data, Out: out, Now: time.Now}
	s.pull("jos-home", data)
}

// Sync does the whole job. url may be empty when the checkout exists.
func (s *Syncer) Sync(url string) error {
	if v := os.Getenv("JOS_SHARE"); v != "" && s.Share == "/usr/share/just-os" {
		s.Share = v
	}
	if fi, err := os.Stat(url); url != "" && err == nil && fi.IsDir() {
		url, _ = filepath.Abs(url)
	}
	_, gitErr := os.Stat(filepath.Join(s.Data, ".git"))
	have := gitErr == nil
	switch {
	case !have && url == "":
		return fmt.Errorf("no personal repo yet: run `jos sync <url-or-path>`")
	case !have:
		if s.DryRun {
			s.say("clone", "%s -> %s (would; the rest needs the clone)", url, s.short(s.Data))
			s.summary()
			return nil
		}
		if err := os.MkdirAll(filepath.Dir(s.Data), 0o755); err != nil {
			return err
		}
		if _, err := git("", "clone", "--quiet", url, s.Data); err != nil {
			return fmt.Errorf("clone %s: %w", url, err)
		}
		s.say("clone", "%s -> %s", url, s.short(s.Data))
	default:
		origin, _ := git(s.Data, "remote", "get-url", "origin")
		if url != "" && !SameRemote(url, origin) {
			return fmt.Errorf("%s is already synced from %s; remove it to switch", s.short(s.Data), origin)
		}
		if !s.NoPull {
			s.pull("jos-home", s.Data)
		}
	}

	var steps []step
	seen := map[string]bool{}
	if err := s.gather(s.Data, "jos-home", &steps, seen, 0); err != nil {
		return err
	}
	// extras come first, so personal setup scripts can use their tools
	all := append(s.applyExtras(steps), steps...)
	s.applyRepos(steps)
	s.applyPackages(all)
	s.applyHome(steps)
	s.applySetup(all)
	s.applyUpdate(all)
	s.reloadHypr()
	s.summary()
	return nil
}

// touchesHypr reports whether a path relative to ~ is one Hyprland reads.
func touchesHypr(rel string) bool {
	return strings.HasPrefix(filepath.ToSlash(rel), ".config/hypr/")
}

// hyprRunning reports whether a Hyprland session can be reached from here.
func hyprRunning() bool {
	if os.Getenv("HYPRLAND_INSTANCE_SIGNATURE") != "" {
		return true
	}
	m, _ := filepath.Glob(filepath.Join(os.Getenv("XDG_RUNTIME_DIR"), "hypr", "*"))
	return os.Getenv("XDG_RUNTIME_DIR") != "" && len(m) > 0
}

func hyprctlReload() (string, error) {
	if out, err := exec.Command("hyprctl", "reload").CombinedOutput(); err != nil {
		return "", fmt.Errorf("hyprctl reload: %s", firstLine(strings.TrimSpace(string(out))))
	}
	out, err := exec.Command("hyprctl", "configerrors").Output()
	return strings.TrimSpace(string(out)), err
}

// reloadHypr reloads Hyprland once, when this run changed a file it reads.
func (s *Syncer) reloadHypr() {
	if !s.hyprChanged || s.DryRun {
		return
	}
	reload := s.Reload
	if reload == nil {
		if !hyprRunning() {
			return
		}
		reload = hyprctlReload
	}
	errs, err := reload()
	switch {
	case err != nil:
		s.say("fail", "hyprland reload: %v", err)
	case errs != "" && !strings.HasPrefix(errs, "no errors"):
		for _, l := range strings.Split(errs, "\n") {
			if l = strings.TrimSpace(l); l != "" {
				s.say("fail", "hyprland config: %s", l)
			}
		}
	default:
		s.say("reload", "hyprland")
	}
}

func (s *Syncer) summary() {
	verb := "changed"
	if s.DryRun {
		verb = "would change"
	}
	fmt.Fprintf(s.Out, "%d %s, %d ok, %d skipped, %d problems\n", s.changed, verb, s.ok, s.skipped, s.problems)
}

// gather clones or pulls the layers of dir (depth first) and appends the steps
// in apply order: layers, then dir itself.
func (s *Syncer) gather(dir, name string, steps *[]step, seen map[string]bool, depth int) error {
	if depth > 4 {
		return fmt.Errorf("layers nested too deep at %s", name)
	}
	txt, err := readOpt(filepath.Join(dir, "repos"))
	if err != nil {
		return err
	}
	lines, err := ParseRepos(txt)
	if err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	for _, l := range lines {
		if !l.Layer || seen[l.Name()] {
			continue
		}
		seen[l.Name()] = true
		target := filepath.Join(s.Data, "layers", l.Name())
		if !s.ensureRepo("layer "+l.Name(), l.URL, target) {
			continue
		}
		if err := s.gather(target, l.Name(), steps, seen, depth+1); err != nil {
			return err
		}
	}
	*steps = append(*steps, step{name, dir})
	return nil
}

// pull fast-forwards a checkout unless it has local changes.
func (s *Syncer) pull(label, dir string) {
	status := []string{"status", "--porcelain"}
	if dir == s.Data {
		// the layers live inside the checkout but are not part of it
		status = append(status, "--", ".", ":(exclude)layers")
	}
	if out, _ := git(dir, status...); out != "" {
		locks, other := splitLockFiles(out)
		if other {
			s.say("skip", "%s: local changes, not pulled", label)
			return
		}
		// Only plugin lock files changed (rewritten when an editor installs
		// plugins): drop them, so the pulled lock file decides the versions.
		if !s.DryRun {
			args := append([]string{"checkout", "--"}, locks...)
			if _, err := git(dir, args...); err != nil {
				s.say("fail", "%s: reset %s: %v", label, strings.Join(locks, ", "), err)
				return
			}
		}
		s.say("reset", "%s: %s (local plugin versions dropped)", label, strings.Join(locks, ", "))
	}
	before, _ := git(dir, "rev-parse", "HEAD")
	if s.DryRun {
		s.say("ok", "%s (would pull --ff-only)", label)
		return
	}
	if err := s.fastForward(dir); err != nil {
		s.say("fail", "%s: pull: %v", label, err)
		return
	}
	if after, _ := git(dir, "rev-parse", "HEAD"); after != before {
		s.say("pull", "%s", label)
		// files already linked into ~ change with the pull itself
		files, _ := git(dir, "diff", "--name-only", before, after)
		for _, f := range strings.Split(files, "\n") {
			if rel, ok := strings.CutPrefix(f, "home/"); ok && touchesHypr(rel) {
				s.hyprChanged = true
			}
		}
	} else {
		s.say("ok", "%s", label)
	}
}

// lockFiles are plugin lock files an editor rewrites on its own; local
// changes to them alone don't stop a pull.
var lockFiles = map[string]bool{"lazy-lock.json": true}

// splitLockFiles reads `git status --porcelain` output and returns the
// modified lock files, and whether anything else changed.
func splitLockFiles(status string) (locks []string, other bool) {
	for _, line := range strings.Split(status, "\n") {
		f := strings.Fields(line)
		if len(f) != 2 || f[0] == "??" || !lockFiles[filepath.Base(f[1])] {
			return nil, true
		}
		locks = append(locks, f[1])
	}
	return locks, false
}

// ensureRepo clones url to target, pulls it if it is already that repo, or
// moves a different thing away first. It reports whether target is usable.
func (s *Syncer) ensureRepo(label, url, target string) bool {
	fi, err := os.Lstat(target)
	if err == nil {
		if fi.IsDir() {
			if origin, e := git(target, "remote", "get-url", "origin"); e == nil && SameRemote(origin, url) {
				s.pull(label, target)
				return true
			}
		}
		bak := backupPath(target, s.date())
		s.say("backup", "%s -> %s", s.short(target), s.short(bak))
		if !s.DryRun {
			if err := os.Rename(target, bak); err != nil {
				s.say("fail", "%s: %v", label, err)
				return false
			}
		}
	}
	s.say("clone", "%s: %s -> %s", label, url, s.short(target))
	if s.DryRun {
		return false
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		s.say("fail", "%s: %v", label, err)
		return false
	}
	if _, err := git("", "clone", "--quiet", url, target); err != nil {
		s.say("fail", "%s: clone: %v", label, err)
		return false
	}
	return true
}

func (s *Syncer) applyRepos(steps []step) {
	targets := map[string]RepoLine{} // later steps win
	var order []string
	for _, st := range steps {
		txt, _ := readOpt(filepath.Join(st.Dir, "repos"))
		lines, _ := ParseRepos(txt)
		for _, l := range lines {
			if l.Layer {
				continue
			}
			t := ExpandHome(l.Target, s.Home)
			if _, ok := targets[t]; !ok {
				order = append(order, t)
			}
			targets[t] = l
		}
	}
	for _, t := range order {
		before, _ := git(t, "rev-parse", "HEAD")
		s.ensureRepo(s.short(t), targets[t].URL, t)
		if rel, err := filepath.Rel(s.Home, t); err == nil && touchesHypr(rel+"/") {
			if after, _ := git(t, "rev-parse", "HEAD"); after != before {
				s.hyprChanged = true
			}
		}
	}
}

func (s *Syncer) applyPackages(steps []step) {
	var all []string
	for _, st := range steps {
		txt, _ := readOpt(filepath.Join(st.Dir, "packages"))
		for _, p := range ParsePackages(txt) {
			if !slices.Contains(all, p) {
				all = append(all, p)
			}
		}
	}
	if len(all) == 0 {
		return
	}
	var missing []string
	for _, p := range all {
		if exec.Command("pacman", "-Qq", p).Run() != nil {
			missing = append(missing, p)
		}
	}
	if len(missing) == 0 {
		s.say("ok", "packages: %d installed", len(all))
		return
	}
	var repo, aur []string
	for _, p := range missing {
		// -Sp also finds a group or a name that an official package provides
		if exec.Command("pacman", "-Si", p).Run() == nil || exec.Command("pacman", "-Spdd", "--noconfirm", p).Run() == nil {
			repo = append(repo, p)
		} else {
			aur = append(aur, p)
		}
	}
	if s.DryRun {
		s.say("install", "would install: %s", strings.Join(missing, " "))
		return
	}
	run := func(name string, args ...string) bool {
		cmd := exec.Command(name, args...)
		cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stderr, os.Stderr
		return cmd.Run() == nil
	}
	if len(repo) > 0 {
		if run("sudo", append([]string{"pacman", "-S", "--needed"}, repo...)...) {
			s.say("install", "%s", strings.Join(repo, " "))
		} else {
			s.say("fail", "pacman could not install: %s", strings.Join(repo, " "))
		}
	}
	if len(aur) > 0 {
		if _, err := exec.LookPath("yay"); err != nil {
			s.say("fail", "not in the repos and no yay: %s", strings.Join(aur, " "))
		} else {
			s.installAUR(aur)
		}
	}
}

// installAUR installs AUR packages after the safety check of jos update. A
// package that is skipped is still missing, so the next jos sync tries again.
func (s *Syncer) installAUR(names []string) {
	install := s.InstallAUR
	if install == nil {
		install = update.InstallNew
	}
	skipped, err := install(names)
	for _, h := range skipped {
		s.waiting = append(s.waiting, h.Name)
		s.say("skip", "%s (AUR) not installed: %s. A later jos sync tries again.", h.Name, h.Why)
		names = slices.DeleteFunc(names, func(n string) bool { return n == h.Name })
	}
	switch {
	case err != nil:
		s.say("fail", "yay could not install: %s", strings.Join(names, " "))
	case len(names) > 0:
		s.say("install", "%s (AUR)", strings.Join(names, " "))
	}
}

func (s *Syncer) applyHome(steps []step) {
	var lists [][]HomeFile
	for _, st := range steps {
		l, err := ListHome(st.Dir)
		if err != nil {
			s.say("fail", "%s/home: %v", st.Name, err)
			continue
		}
		lists = append(lists, l)
	}
	ours := s.Data
	for _, f := range MergeHome(lists...) {
		res, detail := LinkFile(s.Home, f.Rel, f.Src, ours, s.DryRun, s.date())
		dst := "~/" + f.Rel
		switch res {
		case LinkOK:
			s.say("ok", "%s", dst)
		case LinkBackup:
			s.say("backup", "%s -> %s", dst, s.short(detail))
		case LinkSkip:
			s.say("skip", "%s: %s", dst, detail)
		case LinkFail:
			s.say("fail", "%s: %s", dst, detail)
		default:
			s.say(res, "%s", dst)
		}
		if res != LinkOK && res != LinkSkip && res != LinkFail && touchesHypr(f.Rel) {
			s.hyprChanged = true
		}
	}
}

var setupName = regexp.MustCompile(`^\d\d-.*\.sh$`)

// waitsFor returns the skipped AUR package that an extra needs, or "". Its
// setup would fail, or count as done without having done anything.
func (s *Syncer) waitsFor(st step) string {
	if !strings.HasPrefix(st.Name, "extras/") {
		return ""
	}
	txt, _ := readOpt(filepath.Join(st.Dir, "packages"))
	for _, p := range ParsePackages(txt) {
		if slices.Contains(s.waiting, p) {
			return p
		}
	}
	return ""
}

func (s *Syncer) applySetup(steps []step) {
	donePath := filepath.Join(s.State, "setup-done")
	txt, _ := readOpt(donePath)
	done := map[string]bool{}
	for _, l := range strings.Fields(txt) {
		done[l] = true
	}
	for _, st := range steps {
		ents, _ := os.ReadDir(filepath.Join(st.Dir, "setup"))
		var names []string
		for _, e := range ents {
			if !e.IsDir() && setupName.MatchString(e.Name()) {
				names = append(names, e.Name())
			}
		}
		sort.Strings(names)
		wait := s.waitsFor(st)
		for _, n := range names {
			key := st.Name + "/" + n
			if done[key] {
				s.say("ok", "setup %s", key)
				continue
			}
			if wait != "" {
				s.say("skip", "setup %s: runs once %s is installed", key, wait)
				continue
			}
			if s.DryRun {
				s.say("run", "setup %s (would)", key)
				continue
			}
			cmd := exec.Command("bash", filepath.Join(st.Dir, "setup", n))
			cmd.Dir = s.Home
			cmd.Env = append(os.Environ(), "HOME="+s.Home)
			cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stderr, os.Stderr
			if err := cmd.Run(); err != nil {
				s.say("fail", "setup %s: %v (later scripts not run)", key, err)
				return
			}
			os.MkdirAll(s.State, 0o755)
			f, err := os.OpenFile(donePath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
			if err == nil {
				fmt.Fprintln(f, key)
				f.Close()
			}
			s.say("run", "setup %s", key)
		}
	}
}

// applyUpdate runs every update/NN-*.sh of each extra and layer on every sync, in order.
// They must be quick when there is nothing to do (e.g. rebuild only when a
// source repo has new commits). A failing script is reported; the others run.
func (s *Syncer) applyUpdate(steps []step) {
	for _, st := range steps {
		ents, _ := os.ReadDir(filepath.Join(st.Dir, "update"))
		var names []string
		for _, e := range ents {
			if !e.IsDir() && setupName.MatchString(e.Name()) {
				names = append(names, e.Name())
			}
		}
		sort.Strings(names)
		for _, n := range names {
			key := st.Name + "/" + n
			if s.DryRun {
				s.say("ok", "update %s (would run)", key)
				continue
			}
			cmd := exec.Command("bash", filepath.Join(st.Dir, "update", n))
			cmd.Dir = s.Home
			cmd.Env = append(os.Environ(), "HOME="+s.Home)
			cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stderr, os.Stderr
			if err := cmd.Run(); err != nil {
				s.say("fail", "update %s: %v", key, err)
				continue
			}
			s.say("ok", "update %s", key)
		}
	}
}

// applyExtras reads the `extras` files of all layers, writes the enabled list
// to the state file and returns one step per extra (its packages and setup
// scripts, from /usr/share/just-os/extras/<name>/).
func (s *Syncer) applyExtras(steps []step) []step {
	var names []string
	for _, st := range steps {
		txt, _ := readOpt(filepath.Join(st.Dir, "extras"))
		for _, n := range ParsePackages(txt) {
			if !slices.Contains(names, n) {
				names = append(names, n)
			}
		}
	}
	var out []step
	var ok []string
	for _, n := range names {
		dir := filepath.Join(s.Share, "extras", n)
		if fi, err := os.Stat(dir); err != nil || !fi.IsDir() || strings.ContainsAny(n, "/.") {
			s.say("fail", "extra %s: not in %s", n, s.short(filepath.Join(s.Share, "extras")))
			continue
		}
		out = append(out, step{"extras/" + n, dir})
		ok = append(ok, n)
	}
	sort.Strings(ok)
	path := filepath.Join(s.State, "extras")
	cur, _ := readOpt(path)
	s.recordExtras(ok, strings.Fields(cur))
	want := strings.Join(ok, "\n")
	if want != "" {
		want += "\n"
	}
	if cur == want {
		if len(ok) > 0 {
			s.say("ok", "extras: %s", strings.Join(ok, " "))
		}
		return out
	}
	list := strings.Join(ok, " ")
	if list == "" {
		list = "none"
	}
	if s.DryRun {
		s.say("extras", "%s (would write %s)", list, s.short(path))
		return out
	}
	os.MkdirAll(s.State, 0o755)
	if err := os.WriteFile(path, []byte(want), 0o644); err != nil {
		s.say("fail", "extras: %v", err)
		return out
	}
	s.say("extras", "%s", list)
	return out
}

// RecordPath is the file that lists the packages an extra brought in:
// those that were not installed before it was switched on.
func RecordPath(state, name string) string {
	return filepath.Join(state, "extras.d", name+".pkgs")
}

// recordExtras notes, per extra, which of its packages are not installed yet,
// so that `jos extras remove` can take out exactly those. A newly enabled
// extra (not in prev, the old state file) gets a new record; an extra that
// already has one gains packages that a later update added. An extra that was
// on before this record existed gets none: it is not known what it brought.
func (s *Syncer) recordExtras(names, prev []string) {
	if s.DryRun {
		return
	}
	for _, n := range names {
		path := RecordPath(s.State, n)
		old, err := readOpt(path)
		have := err == nil && fileExists(path)
		fresh := !slices.Contains(prev, n)
		if !fresh && !have {
			continue
		}
		txt, _ := readOpt(filepath.Join(s.Share, "extras", n, "packages"))
		var rec []string
		if !fresh {
			rec = ParsePackages(old)
		}
		for _, p := range ParsePackages(txt) {
			if !slices.Contains(rec, p) && exec.Command("pacman", "-Qq", p).Run() != nil {
				rec = append(rec, p)
			}
		}
		out := strings.Join(rec, "\n")
		if out != "" {
			out += "\n"
		}
		if have && out == old {
			continue
		}
		os.MkdirAll(filepath.Dir(path), 0o755)
		os.WriteFile(path, []byte(out), 0o644)
	}
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

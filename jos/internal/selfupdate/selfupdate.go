// Package selfupdate is `jos self-update`: it brings this machine to the
// newest just-os. It pulls the just-os checkout (~/.local/share/just-os),
// builds and installs the jos binary when jos/ changed, puts the files in
// place again (install/00-files.sh, with sudo) and then runs `jos sync`.
package selfupdate

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Remote is where the checkout comes from. HTTPS, so the gh login
// (`gh auth setup-git`) supplies the credentials while the repo is private.
const Remote = "https://github.com/klemengit/just-os"

// LoginHint is the one line printed when git cannot sign in to GitHub.
const LoginHint = "Cannot reach the just-os repo: run `gh auth login`, then `gh auth setup-git`, and try again."

// Updater holds the paths of one run.
type Updater struct {
	Src    string // the checkout
	State  string // ~/.local/state/just-os
	Bin    string // where the jos binary goes
	Home   string
	User   string
	Remote string
	DryRun bool
	Out    io.Writer
	// Apply replaces the steps after the pull (build, files, sync); tests use it.
	Apply func() error
}

func git(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(errb.String())
		if msg == "" {
			msg = err.Error()
		}
		return "", fmt.Errorf("%s", msg)
	}
	return strings.TrimSpace(out.String()), nil
}

// AuthFailure reports whether a git error message means GitHub refused or
// could not ask for credentials (a private repo shows as "not found").
func AuthFailure(msg string) bool {
	m := strings.ToLower(msg)
	for _, s := range []string{"could not read username", "authentication failed", "terminal prompts disabled",
		"repository not found", "invalid username or password", "permission denied", "could not read password"} {
		if strings.Contains(m, s) {
			return true
		}
	}
	return false
}

func (u *Updater) say(format string, a ...any) { fmt.Fprintf(u.Out, format+"\n", a...) }

func (u *Updater) live(env []string, name string, args ...string) error {
	u.say("$ %s", strings.Join(append([]string{name}, args...), " "))
	if u.DryRun {
		return nil
	}
	cmd := exec.Command(name, args...)
	cmd.Env = append(os.Environ(), env...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	return cmd.Run()
}

func (u *Updater) gitFail(what string, err error) error {
	if AuthFailure(err.Error()) {
		return fmt.Errorf("%s", LoginHint)
	}
	return fmt.Errorf("%s: %s", what, firstLine(err.Error()))
}

func firstLine(s string) string {
	if i := strings.Index(s, "\n"); i >= 0 {
		return s[:i]
	}
	return s
}

// Update does the whole job.
func (u *Updater) Update() error {
	var before string
	if _, err := os.Stat(filepath.Join(u.Src, ".git")); err != nil {
		if entries, _ := os.ReadDir(u.Src); len(entries) > 0 {
			return fmt.Errorf("%s exists but is not a git checkout; move it away", u.Src)
		}
		u.say("clone  %s -> %s", u.Remote, u.Src)
		if u.DryRun {
			return nil
		}
		if err := os.MkdirAll(filepath.Dir(u.Src), 0o755); err != nil {
			return err
		}
		if _, err := git("", "clone", "--quiet", u.Remote, u.Src); err != nil {
			return u.gitFail("clone", err)
		}
	} else {
		if st, _ := git(u.Src, "status", "--porcelain", "--untracked-files=no"); st != "" {
			return fmt.Errorf("%s has local changes; commit or undo them first", u.Src)
		}
		before, _ = git(u.Src, "rev-parse", "HEAD")
		u.say("pull   %s", u.Src)
		if !u.DryRun {
			if _, err := git(u.Src, "pull", "--ff-only", "--quiet"); err != nil {
				return u.gitFail("pull", err)
			}
		}
	}
	after, _ := git(u.Src, "rev-parse", "HEAD")
	if before == after && before != "" {
		u.say("ok     just-os is at %s already", short(after))
	} else if after != "" {
		u.say("ok     just-os %s", short(after))
	}

	if u.Apply != nil {
		return u.Apply()
	}
	if err := u.build(); err != nil {
		return err
	}

	// the idempotent file step: defaults, scripts, system files
	if err := u.live(nil, "sudo", "env", "JOS_USER="+u.User, "sh", filepath.Join(u.Src, "install/00-files.sh")); err != nil {
		return fmt.Errorf("install/00-files.sh: %w", err)
	}
	if before != "" && before != after {
		files, _ := git(u.Src, "diff", "--name-only", before, after)
		for _, c := range reloads(files) {
			// not running (a console, ssh): the next login reads the new files
			if err := u.live(nil, c[0], c[1:]...); err != nil {
				u.say("note   %s did not reload; the new settings come with the next login", c[0])
			}
		}
	}

	if _, err := os.Stat(filepath.Join(u.Home, ".local/share/jos-home/.git")); err != nil {
		u.say("skip   jos sync: no jos-home yet (jos sync URL)")
		return nil
	}
	if err := u.live(nil, u.Bin, "sync"); err != nil {
		return fmt.Errorf("jos sync had problems")
	}
	return nil
}

// reloads lists the commands that make running programs read their new
// defaults, for the files an update changed (one path per line).
func reloads(files string) [][]string {
	var hypr, bar, mako bool
	for _, f := range strings.Split(files, "\n") {
		hypr = hypr || strings.HasPrefix(f, "config/hypr/")
		bar = bar || strings.HasPrefix(f, "config/waybar/")
		mako = mako || strings.HasPrefix(f, "config/mako/") ||
			strings.HasPrefix(f, "config/themes/") && strings.HasSuffix(f, "/mako")
	}
	var out [][]string
	if hypr {
		out = append(out, []string{"hyprctl", "reload", "config-only"}) // leaves the monitors alone
	}
	if bar {
		out = append(out, []string{"pkill", "-USR2", "-x", "waybar"})
	}
	if mako {
		out = append(out, []string{"makoctl", "reload"})
	}
	return out
}

func short(h string) string {
	if len(h) > 9 {
		return h[:9]
	}
	return h
}

// build installs a new jos binary when the jos/ tree is not the one built last.
func (u *Updater) build() error {
	tree, _ := git(u.Src, "rev-parse", "HEAD:jos")
	rec := filepath.Join(u.State, "jos-built")
	if b, _ := os.ReadFile(rec); tree != "" && strings.TrimSpace(string(b)) == tree {
		if _, err := os.Stat(u.Bin); err == nil {
			u.say("ok     jos binary")
			return nil
		}
	}
	if u.DryRun {
		u.say("build  jos (would)")
		return nil
	}
	u.say("build  jos")
	tmp, err := os.MkdirTemp("", "jos-build")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	hadGo := true
	if _, err := exec.LookPath("go"); err != nil {
		hadGo = false
		if err := u.live(nil, "sudo", "pacman", "-S", "--needed", "--noconfirm", "--asdeps", "go"); err != nil {
			return fmt.Errorf("could not install go: %w", err)
		}
	}
	out := filepath.Join(tmp, "jos")
	cmd := exec.Command("go", "build", "-trimpath", "-ldflags=-s -w", "-o", out, ".")
	cmd.Dir = filepath.Join(u.Src, "jos")
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0", "GOPATH="+filepath.Join(tmp, "go"), "GOCACHE="+filepath.Join(tmp, "cache"), "GOFLAGS=-modcacherw")
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	buildErr := cmd.Run()
	if !hadGo {
		u.live(nil, "sudo", "pacman", "-Rns", "--noconfirm", "go")
	}
	if buildErr != nil {
		return fmt.Errorf("go build: %w", buildErr)
	}
	if err := u.live(nil, "sudo", "install", "-m", "755", out, u.Bin); err != nil {
		return fmt.Errorf("install jos: %w", err)
	}
	if err := os.MkdirAll(u.State, 0o755); err == nil && tree != "" {
		os.WriteFile(rec, []byte(tree+"\n"), 0o644)
	}
	return nil
}

// Run starts `jos self-update`. Flags: --dry-run, --wait (wait for Enter at
// the end, for the launcher).
func Run(args []string, _ time.Time) int {
	home, err := os.UserHomeDir()
	if err != nil {
		fmt.Fprintln(os.Stderr, "jos self-update:", err)
		return 1
	}
	u := &Updater{
		Src:    filepath.Join(home, ".local/share/just-os"),
		State:  filepath.Join(home, ".local/state/just-os"),
		Bin:    "/usr/local/bin/jos",
		Home:   home,
		User:   os.Getenv("USER"),
		Remote: Remote,
		DryRun: slices.Contains(args, "--dry-run") || slices.Contains(args, "-n"),
		Out:    os.Stdout,
	}
	if v := os.Getenv("JOS_SRC"); v != "" {
		u.Src = v
	}
	for _, a := range args {
		if !slices.Contains([]string{"--dry-run", "-n", "--wait"}, a) {
			fmt.Fprintln(os.Stderr, "usage: jos self-update [--dry-run] [--wait]\n\nPulls the just-os checkout in ~/.local/share/just-os (cloned from "+Remote+" when missing),\nrebuilds jos if it changed, puts the files in place (sudo) and runs jos sync.")
			if a == "-h" || a == "--help" {
				return 0
			}
			return 2
		}
	}
	code := 0
	if err := u.Update(); err != nil {
		fmt.Fprintln(os.Stderr, "jos self-update:", err)
		code = 1
	}
	if slices.Contains(args, "--wait") {
		fmt.Print("\nPress Enter to close.")
		bufio.NewReader(os.Stdin).ReadString('\n')
	}
	return code
}

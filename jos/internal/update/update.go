// Package update is `jos update`: Arch news, then all questions (AUR choice,
// firmware), then pacman and AUR updates without prompts (snap-pac takes the
// snapshots), then reboot check, firmware and a notification.
package update

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/just-os/jos/internal/style"
)

func say(icon string, c interface{ RGBA() (r, g, b, a uint32) }, msg string) {
	fmt.Println(style.Text(icon, c, nil, true) + "  " + msg)
}

func muted(s string) string { return style.Text(s, style.Muted, nil, false) }

func heading(s string) {
	fmt.Println()
	fmt.Println(style.Text(s, style.Blue, nil, true))
}

func have(cmd string) bool {
	_, err := exec.LookPath(cmd)
	return err == nil
}

// run runs a command on the terminal (or only prints it in a dry run).
func run(dry bool, name string, args ...string) error {
	line := strings.Join(append([]string{name}, args...), " ")
	fmt.Println(muted("$ " + line))
	if dry {
		fmt.Println(muted("  (dry run, not run)"))
		return nil
	}
	cmd := exec.Command(name, args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	return cmd.Run()
}

func ask(q string) bool {
	fmt.Print(style.Text(q+" [Y/n] ", style.Fg, nil, true))
	line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
	a := strings.ToLower(strings.TrimSpace(line))
	return a == "" || a == "y" || a == "yes"
}

// Run starts `jos update`. Flags: --dry-run (show the steps, run only the
// checks), --news (only the news), --wait (wait for Enter at the end, for the launcher),
// --ask (first ask whether to update at all, for the bar icon).
func Run(args []string, _ time.Time) int {
	dry := slices.Contains(args, "--dry-run")
	newsOnly := slices.Contains(args, "--news")
	code := 0
	if !slices.Contains(args, "--ask") || ask("Update the system now?") {
		code = update(dry, newsOnly)
	} else if slices.Contains(args, "--wait") {
		return 0 // declined: close at once
	}
	if slices.Contains(args, "--wait") {
		fmt.Print("\n" + muted("Press Enter to close."))
		bufio.NewReader(os.Stdin).ReadString('\n')
	}
	return code
}

func update(dry, newsOnly bool) int {
	// 1. News since the last update
	heading("Arch news")
	now := time.Now()
	seen, known := lastSeen(now)
	items, err := fetchNews()
	fresh := since(items, seen)
	switch {
	case err != nil:
		say("", style.Yellow, "Could not fetch the news: "+err.Error())
		fmt.Println(muted("   Check https://archlinux.org/news/ before updating."))
	case len(fresh) == 0 && known:
		say("", style.Green, "Nothing new since "+seen.Local().Format("2 Jan 2006")+".")
	case len(fresh) == 0:
		say("", style.Green, "Nothing in the last 30 days.")
	default:
		fmt.Println("Read these first, some need manual steps:")
		for _, it := range fresh {
			fmt.Println("  " + style.Text(it.Date.Local().Format("2006-01-02"), style.Yellow, nil, false) +
				"  " + style.Text(it.Title, style.Fg, nil, true))
			fmt.Println("              " + muted(it.Link))
		}
	}
	if newsOnly {
		return 0
	}
	// 2. Gather what is pending, and ask every question, before anything runs.
	heading("Pending updates")
	repo, repoErr := checkRepo()
	switch {
	case repoErr != nil:
		say("", style.Yellow, "Could not list the repo updates ("+repoErr.Error()+"); pacman will check itself.")
	case len(repo) == 0:
		say("", style.Green, "No repo updates.")
	default:
		say("", style.Yellow, fmt.Sprintf("%d repo updates:", len(repo)))
		for _, l := range repo {
			fmt.Println("   " + l)
		}
	}
	var plan aurPlan
	chosen := []string(nil)
	if have("yay") {
		var ok bool
		if plan, ok = newChecker().gatherAUR(dry); ok && len(plan.ps) > 0 {
			chosen = chooseAUR(plan, dry)
		}
	}
	fw := firmwarePending()
	doFirmware := false
	if len(fw) > 0 {
		say("", style.Yellow, "Firmware updates:")
		for _, l := range fw {
			fmt.Println("   " + l)
		}
		// Some updates (e.g. the BIOS) reboot the machine and need AC power.
		doFirmware = !dry && ask("Install firmware at the end? It may need a restart; plug in power first.")
	}

	repoNone := repoErr == nil && len(repo) == 0
	if repoNone && len(chosen) == 0 && !doFirmware {
		fmt.Println()
		say("", style.Green, "Nothing to update.")
		if len(fw) > 0 {
			fmt.Println(muted("Firmware later: jos update again, or fwupdmgr update."))
		}
		return 0
	}
	fmt.Println()
	if !dry && !ask("Update now?") {
		return 0
	}

	// sudo asks for the password once; a background loop keeps it valid.
	if !dry {
		cmd := exec.Command("sudo", "-v") // asks for the password, once
		cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
		if err := cmd.Run(); err != nil {
			say("", style.Red, "sudo failed: "+err.Error())
			notify("Update failed", "Step: sudo password", true)
			return 1
		}
		stop := keepSudo()
		defer stop()
	}
	fmt.Println(muted("From here on nothing more is asked."))

	// 3. Packages. snap-pac snapshots the system before and after pacman runs.
	heading("Packages")
	if hooks, _ := filepath.Glob("/usr/share/libalpm/hooks/*snap-pac*"); len(hooks) > 0 {
		fmt.Println(muted("A snapshot is taken before and after (snap-pac); an older one can be booted from the boot menu."))
	} else {
		say("", style.Yellow, "No snapshots: snap-pac is not installed.")
	}
	pa := pacmanArgs()
	if err := run(dry, pa[0], pa[1:]...); err != nil {
		say("", style.Red, "pacman failed: "+err.Error())
		notify("Update failed", "Step: pacman", true)
		return 1
	}
	aurFailed := false
	if len(chosen) > 0 {
		heading("AUR")
		ya := yayArgs(chosen)
		// by name, so nothing else that became pending meanwhile comes along
		if err := run(dry, ya[0], ya[1:]...); err != nil {
			say("", style.Yellow, "AUR update failed: "+err.Error())
			aurFailed = true
		}
		if !dry {
			recordInstalled(plan.l.info, notChosen(plan.ps, chosen, plan.held))
		}
	}
	if !dry && len(items) > 0 {
		_ = saveSeen(items[0].Date) // news up to this one has been shown
	}

	// 4. Reboot check, firmware (if chosen)
	heading("After the update")
	reboot := rebootCheck()
	fwFailed := false
	if doFirmware {
		if err := run(dry, "fwupdmgr", "update", "--assume-yes", "--no-reboot-check"); err != nil {
			say("", style.Yellow, "Firmware update failed: "+err.Error())
			fwFailed = true
		}
	}
	if !dry {
		_ = exec.Command("pkill", "-RTMIN+14", "-x", "waybar").Run() // refresh the bar's updates icon
	}

	// 5. Tell the user, who may have walked away.
	switch {
	case aurFailed || fwFailed:
		step := "AUR"
		if !aurFailed {
			step = "firmware"
		}
		if !dry {
			notify("Update failed", "Step: "+step+" (the rest was done)", true)
		}
		return 1
	}
	if !dry {
		notify("Update done", summary(len(repo), len(chosen), doFirmware, reboot), false)
	}
	return 0
}

// summary is the short text of the final notification.
func summary(repo, aur int, fw, reboot bool) string {
	parts := []string{fmt.Sprintf("%d repo, %d AUR", repo, aur)}
	if fw {
		parts = append(parts, "firmware (restart to finish it)")
	}
	if reboot && !fw {
		parts = append(parts, "restart needed")
	}
	return strings.Join(parts, ", ")
}

// notify shows a desktop notification; a missing notify-send is ignored.
func notify(title, body string, critical bool) {
	if !have("notify-send") {
		return
	}
	args := []string{"-a", "jos update", "-t", "0"} // stays until clicked: the user may be away
	if critical {
		args = []string{"-a", "jos update", "-u", "critical"}
	}
	_ = exec.Command("notify-send", append(args, title, body)...).Run()
}

// keepSudo renews the sudo timestamp every minute until the returned func is called.
func keepSudo() (stop func()) {
	done := make(chan struct{})
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		t := time.NewTicker(sudoEvery)
		defer t.Stop()
		for {
			select {
			case <-done:
				return
			case <-t.C:
				_ = exec.Command("sudo", "-n", "-v").Run()
			}
		}
	}()
	return func() { close(done); <-finished }
}

var sudoEvery = 60 * time.Second

// checkRepo lists the repo updates ("name old -> new") without sudo.
func checkRepo() ([]string, error) {
	if !have("checkupdates") {
		return nil, fmt.Errorf("checkupdates missing, install pacman-contrib")
	}
	out, err := exec.Command("checkupdates").Output()
	var ee *exec.ExitError
	if errors.As(err, &ee) && ee.ExitCode() == 2 {
		return nil, nil // none
	}
	if err != nil {
		return nil, err
	}
	return strings.Split(strings.TrimSpace(string(out)), "\n"), nil
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// rebootCheck: pacman removes the modules of the replaced kernel, so a missing
// /usr/lib/modules/<running> means a new kernel waits for a reboot.
func rebootCheck() bool {
	out, err := exec.Command("uname", "-r").Output()
	if err != nil {
		return false
	}
	running := strings.TrimSpace(string(out))
	if fileExists(filepath.Join("/usr/lib/modules", running)) {
		say("", style.Green, "No reboot needed (kernel "+running+").")
		return false
	}
	var inst []string
	if es, err := os.ReadDir("/usr/lib/modules"); err == nil {
		for _, e := range es {
			if fileExists(filepath.Join("/usr/lib/modules", e.Name(), "vmlinuz")) {
				inst = append(inst, e.Name())
			}
		}
	}
	say("", style.Yellow, "Reboot needed: running kernel "+running+", installed "+strings.Join(inst, ", ")+".")
	return true
}

// firmwarePending lists firmware updates from fwupd ("name old → new"). It
// installs nothing. Failures only print a note.
func firmwarePending() []string {
	if !have("fwupdmgr") {
		return nil
	}
	if !firmwareListLoaded() {
		say("", style.Yellow, "Firmware list not downloaded yet; fwupd-refresh.timer gets it daily, or run: fwupdmgr refresh")
		return nil
	}
	out, err := exec.Command("fwupdmgr", "get-updates", "--json", "--no-unreported-check", "--no-metadata-check").Output()
	var r struct {
		Devices []struct {
			Name     string
			Version  string
			Releases []struct{ Version string }
		}
	}
	if jerr := json.Unmarshal(out, &r); jerr != nil {
		if err != nil {
			fmt.Println(muted("Firmware: no check possible (" + err.Error() + ")."))
		}
		return nil
	}
	var lines []string
	for _, d := range r.Devices {
		if len(d.Releases) > 0 {
			lines = append(lines, fmt.Sprintf("%s  %s → %s", d.Name, d.Version, d.Releases[0].Version))
		}
	}
	if len(lines) == 0 {
		say("", style.Green, "Firmware is up to date.")
	}
	return lines
}

// firmwareListLoaded reports whether the LVFS list was downloaded at least once.
func firmwareListLoaded() bool {
	out, err := exec.Command("fwupdmgr", "get-remotes", "--json").Output()
	var r struct {
		Remotes []struct {
			Id      string
			Enabled bool
			Mtime   int64
		}
	}
	if err != nil || json.Unmarshal(out, &r) != nil {
		return true // unknown: let get-updates speak
	}
	for _, rm := range r.Remotes {
		if rm.Id == "lvfs" && rm.Enabled {
			return rm.Mtime > 0
		}
	}
	return true
}

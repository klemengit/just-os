// Package update is `jos update`: Arch news, then pacman and AUR updates
// (snap-pac takes the snapshots), then reboot and firmware checks.
package update

import (
	"bufio"
	"encoding/json"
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
// checks), --news (only the news), --wait (wait for Enter at the end, for the launcher).
func Run(args []string, _ time.Time) int {
	dry := slices.Contains(args, "--dry-run")
	newsOnly := slices.Contains(args, "--news")
	code := update(dry, newsOnly)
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
	fmt.Println()
	if !ask("Update now?") {
		return 0
	}

	// 2. Packages. snap-pac snapshots the system before and after pacman runs.
	heading("Packages")
	if hooks, _ := filepath.Glob("/usr/share/libalpm/hooks/*snap-pac*"); len(hooks) > 0 {
		fmt.Println(muted("A snapshot is taken before and after (snap-pac); an older one can be booted from the boot menu."))
	} else {
		say("", style.Yellow, "No snapshots: snap-pac is not installed.")
	}
	if err := run(dry, "sudo", "pacman", "-Syu"); err != nil {
		say("", style.Red, "pacman failed: "+err.Error())
		return 1
	}
	if have("yay") {
		heading("AUR")
		if err := run(dry, "yay", "-Sua"); err != nil {
			say("", style.Yellow, "AUR update failed: "+err.Error())
		}
	}
	if !dry && len(items) > 0 {
		_ = saveSeen(items[0].Date) // news up to this one has been shown
	}

	// 3. Reboot and firmware checks
	heading("After the update")
	rebootCheck()
	firmwareCheck(dry)
	if !dry {
		_ = exec.Command("pkill", "-RTMIN+14", "-x", "waybar").Run() // refresh the bar's updates icon
	}
	return 0
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// rebootCheck: pacman removes the modules of the replaced kernel, so a missing
// /usr/lib/modules/<running> means a new kernel waits for a reboot.
func rebootCheck() {
	out, err := exec.Command("uname", "-r").Output()
	if err != nil {
		return
	}
	running := strings.TrimSpace(string(out))
	if fileExists(filepath.Join("/usr/lib/modules", running)) {
		say("", style.Green, "No reboot needed (kernel "+running+").")
		return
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
}

// firmwareCheck lists firmware updates from fwupd and offers to install them.
// Failures only print a note.
func firmwareCheck(dry bool) {
	if !have("fwupdmgr") {
		return
	}
	if !firmwareListLoaded() {
		say("", style.Yellow, "Firmware list not downloaded yet; fwupd-refresh.timer gets it daily, or run: fwupdmgr refresh")
		return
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
		return
	}
	var lines []string
	for _, d := range r.Devices {
		if len(d.Releases) > 0 {
			lines = append(lines, fmt.Sprintf("%s  %s → %s", d.Name, d.Version, d.Releases[0].Version))
		}
	}
	if len(lines) == 0 {
		say("", style.Green, "Firmware is up to date.")
		return
	}
	say("", style.Yellow, "Firmware updates:")
	for _, l := range lines {
		fmt.Println("   " + l)
	}
	// Some updates (e.g. the BIOS) reboot the machine and need AC power.
	if !ask("Install firmware now? It may reboot; plug in power first.") {
		fmt.Println(muted("Later: jos update again, or fwupdmgr update."))
		return
	}
	if err := run(dry, "fwupdmgr", "update"); err != nil {
		say("", style.Yellow, "Firmware update failed: "+err.Error())
	}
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

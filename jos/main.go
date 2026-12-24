// jos is the just-os toolbox: one binary, one subcommand per small TUI.
package main

import (
	"fmt"
	"os"
	"time"

	"github.com/just-os/jos/internal/agents"
	"github.com/just-os/jos/internal/audio"
	"github.com/just-os/jos/internal/bar"
	"github.com/just-os/jos/internal/calendar"
	"github.com/just-os/jos/internal/display"
	"github.com/just-os/jos/internal/drives"
	"github.com/just-os/jos/internal/extrasmgr"
	"github.com/just-os/jos/internal/install"
	"github.com/just-os/jos/internal/power"
	"github.com/just-os/jos/internal/record"
	"github.com/just-os/jos/internal/selfupdate"
	"github.com/just-os/jos/internal/sync"
	"github.com/just-os/jos/internal/top"
	"github.com/just-os/jos/internal/update"
	"github.com/just-os/jos/internal/vpnhub"
	"github.com/just-os/jos/internal/wifi"
)

func main() {
	t0 := time.Now()
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	switch os.Args[1] {
	case "wifi":
		os.Exit(wifi.Run(os.Args[2:], t0))
	case "display":
		os.Exit(display.Run(os.Args[2:], t0))
	case "audio":
		os.Exit(audio.Run(os.Args[2:], t0))
	case "power":
		os.Exit(power.Run(os.Args[2:], t0))
	case "bar":
		os.Exit(bar.Run(os.Args[2:], t0))
	case "calendar":
		os.Exit(calendar.Run(os.Args[2:], t0))
	case "agents":
		os.Exit(agents.Run(os.Args[2:], t0))
	case "top":
		os.Exit(top.Run(os.Args[2:], t0))
	case "drives":
		os.Exit(drives.Run(os.Args[2:], t0))
	case "record":
		os.Exit(record.Run(os.Args[2:], t0))
	case "update":
		os.Exit(update.Run(os.Args[2:], t0))
	case "aur-install": // hidden, for jos-menu
		os.Exit(update.RunInstall(os.Args[2:]))
	case "self-update":
		os.Exit(selfupdate.Run(os.Args[2:], t0))
	case "sync":
		os.Exit(sync.Run(os.Args[2:], t0))
	case "extras":
		os.Exit(extrasmgr.Run(os.Args[2:], t0))
	case "install":
		os.Exit(install.Run(os.Args[2:], t0))
	case "tailscale":
		os.Exit(vpnhub.Run(os.Args[2:], t0, true))
	case "vpn":
		os.Exit(vpnhub.Run(os.Args[2:], t0, false))
	case "-h", "--help", "help":
		usage()
	default:
		fmt.Fprintf(os.Stderr, "jos: unknown command %q\n", os.Args[1])
		usage()
		os.Exit(2)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, "usage: jos <command>\n\ncommands:\n  wifi    Wi-Fi networks (NetworkManager)\n  display monitor layout, resolution, size, brightness (Hyprland)\n  power   battery and power profile\n  audio   volume, mute and default output and input (PipeWire)\n  bar     waybar layout: where the icons are\n  calendar  month calendar with ISO week numbers\n  agents  Claude account usage and switching (claude-swap)\n  top     memory, CPU, GPU and the biggest programs: close one or ask an agent\n  vpn     GlobalProtect VPN (gpconnect) and Tailscale, two tabs (extras vpn, tailscale)\n  drives  USB drives: mount, unmount, eject (udisks)\n  record  options popup before a screen recording (jos-record does the recording)\n  update  Arch news, then pacman and AUR updates, reboot and firmware check (--dry-run, --news, --ask)\n  self-update  get the newest just-os: pull the checkout, rebuild jos, put files in place, jos sync (--dry-run)\n  sync    apply your personal repo: jos sync <url> once, then jos sync (--dry-run)\n  extras  see, switch on and uninstall just-os extras (list, add NAME, remove NAME, --dry-run)\n  install install just-os from the live USB: questions, then install/jos-install (--repo, --dry-run)\n  tailscale  same window, opens on Tailscale (extra tailscale)\n\nflags: --demo (fake backend, touches nothing), --once (print one frame), --timing")
}

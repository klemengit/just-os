# just-os

A plain Arch Linux + Hyprland desktop: lightweight, keyboard driven, quick to
install. The essentials are set up for you: disk encryption, firewall,
snapshots you can boot into, a backup kernel and safe updates. Small terminal
tools (TUIs) handle Wi-Fi, audio, displays, power and more.

Your personal setup lives in a git repo of your own (a "jos-home"). On a new
machine you give just-os its URL and it applies your setup.

> **Early days.** just-os is young and so far tested on one laptop (ThinkPad
> X1 Carbon 6th gen) and in a VM. Expect rough edges, and keep backups.

just-os owes a lot to [Omarchy](https://github.com/omacom/omarchy) by DHH and
its contributors: the idea of an opinionated, keyboard-driven Arch + Hyprland
setup that installs in one go, and several of its practices and scripts.

**Why not just use Omarchy?** Omarchy is a great setup, but it is one
person's taste, and its updates change your desktop under you: new aliases
and key bindings, changed defaults, and your own edits to re-apply afterwards.
just-os is a working base layer: still a bit opinionated, but less so, and
meant for anyone to layer their own setup on:

- **Updates never touch your config.** Every config is just-os defaults plus
  your own file, loaded last, that no update writes to.
- **Your setup is yours.** It lives in your own git repo (jos-home), and
  `jos sync` applies it on any machine.
- **Less on top.** Fewer themes and tools by default; the rest are extras
  you switch on.

![Launcher](docs/screens/launcher.jpg)
![Power](docs/screens/power.jpg)

## Install

1. On an Arch machine with this repo (and Go, git, archiso), make the
   ready-made files and the install ISO:

       sh install/make-dist
       sudo sh install/make-iso

   The ISO is `out/just-os-YYYY.MM.DD-x86_64.iso`.
2. Write it to a USB stick. Any ISO writer works, or `dd`. This erases
   everything on the stick, so check its name with `lsblk` first and replace
   `/dev/sdX`:

       sudo dd if=out/just-os-YYYY.MM.DD-x86_64.iso of=/dev/sdX bs=4M oflag=sync status=progress

3. Boot the stick in UEFI mode. The installer starts by itself. The first
   screen is the network: with a cable it goes on by itself, else pick your
   Wi-Fi network and type its password.
4. Answer the screens, then reboot. If you leave the installer, `jos install`
   starts it again.

The wizard asks for the disk, user name, password, time zone, keyboard layout
and an optional jos-home URL and git name and email (so commits work from the first day). It changes nothing until you type the disk name
back. You can install in four ways:

- **Whole disk:** erases the disk.
- **One partition:** keeps the other partitions and adds just-os next to the
  boot loaders already on the disk. If that boot partition is full or holds
  another system's kernels, the wizard can erase it instead (it lists what is
  on it and asks you to type its name; this removes other systems' boot
  loaders, Windows too).
- **cfdisk:** edit the partitions first.
- **Reinstall:** reinstalls just-os and keeps `/home`.

One password unlocks both the disk and your user. For the details, see
`install/README`.

**Without the ISO:** boot the official Arch ISO, connect (`iwctl` for Wi-Fi),
put this repo with `dist/` on it (`git clone`, or copy it from a second USB
stick) and run `just-os/dist/jos install`. Without `dist/`, run
`bash just-os/install/jos-install` (plain questions).

**Offline (for example eduroam only).** `sh install/make-dist` and then
`sudo sh install/make-iso --offline` make `out/just-os-offline-*.iso` (about
3.7 GB). It holds every package, so the install needs no network: the network
screen is optional and goes on without one. Join eduroam afterwards with
`jos wifi`, and run `jos update` once, because the packages are the versions of
the day the ISO was made. jos-home is applied at the first login, once online.
The ISO contains the Brave binary: keep it for yourself and do not publish it.
It does not contain Claude Code: the install downloads it when online (offline,
run Anthropic's installer later; the install prints the command).

**First login and GitHub.** just-os and your jos-home can be private GitHub
repos, and the installer runs before you are logged in to GitHub. If its clone
of just-os or its `jos sync` failed for that reason, it leaves a note, and the
first time you log in a terminal asks "Log in to GitHub now? [Y/n]". Yes runs
`jos-github-login`: `gh auth login` (a browser opens; come back and press Enter
if it waits), `gh auth setup-git`, then `jos self-update` and `jos sync URL` for
what failed. No keeps the question away for good; run it later from the
launcher ("GitHub login") or as `jos-github-login`. It is safe to run again.

## Your own setup (jos-home)

    jos sync https://github.com/you/jos-home    # first time
    jos sync                                    # later, to update

A jos-home holds packages, files for `~`, config repos, extras to switch on and
setup scripts.

**Updates never touch your config.** Each config has two layers. just-os
defaults live in `/usr/share/just-os`, and updates may replace them. Your file
(for example `~/.config/hypr/user.lua` or `~/.config/bash/user.sh`) is loaded
last, and no update ever writes to it. Your top-level files (`~/.bashrc`,
`~/.config/hypr/hyprland.lua`) contain only the line that loads the defaults.
Hyprland settings for one theme only go in `~/.config/hypr/user-dark.lua` or
`user-light.lua`, loaded after `user.lua`.

## Daily use

| Key | Action |
|---|---|
| Super Space | Launcher: apps and actions, each with its key |
| Super Alt K | List of all keys (searchable) |
| Super Alt Space | System menu |
| Super Return | Terminal |
| Super W / Q | Close window |
| Super 1-9, 0 | Go to workspace (Shift: move the window there) |
| Super H/J/K/L | Move window to the screen in that direction |
| Super Ctrl N / B / A | Wi-Fi / Bluetooth / Audio |
| Super Ctrl D / P / U | Displays / Power and charge limit / USB drives |
| Super Ctrl L | Lock |
| Super , / Super Shift , | Dismiss the newest notification / all of them |
| Super Shift S | Screenshot of an area |
| Alt Print | Record the screen, or audio only (options first) |

Rare actions have no key; find them in the launcher (for example "Record audio": microphone and system sound as two tracks in one `.mka` file in `~/Videos`).

A few things run by themselves: a notification warns at 20 % and 10 % battery
(`jos-battery`, it only warns and never suspends), another one before memory
runs out (`jos-memory`: when under 40 % of swap is free, and again when it is
almost full; it names the biggest Claude Code sessions; click it, or choose
"Free memory" in the launcher, to pick what to close), and the volume, microphone
and brightness keys show a small bar (`jos-osd`, a mako notification that
replaces the last one). Mako settings go in `~/.config/mako/config`, below its
`include` line.

To keep a laptop running with the lid closed (as a home server, or for a long
job), choose "Disable sleep" in the launcher, or run `jos-nosleep on` (also over
ssh). A red icon in the bar shows it, and it stays on over a restart until you
switch it off. Closing the lid then only locks the laptop and turns its screen off.
On a long power cut it shuts down cleanly at 5 % battery. The coffee cup in the
bar ("Screen stays on") only stops the screen lock; it does not stop sleep.
With an external monitor connected, closing the lid turns the laptop screen off
and moves its windows to the other screens; opening it brings the screen back.

Files open in the default app of their kind: images in imv, video and audio in
mpv, PDF in the browser, text in nvim (in a terminal), folders in `fe` if you
have it, else a terminal in the folder, archives are extracted next to the file
into a folder of their own (`jos-extract`). "Default apps" in the launcher
(`jos-default-apps`) changes the app per kind; it writes
`~/.config/mimeapps.list`, a plain file you can edit instead.

Extras `fingerprint` and `security-key` let a finger or a security key replace
the password for sudo, admin windows and (fingerprint) the lock screen. They add
only `auth sufficient` lines, so the password always works, and removing the
extra takes the lines out again. Both are untried on real hardware so far.

Claude Code knows just-os: a `just-os` skill is installed for it (a link to `/usr/share/just-os/claude/skills/just-os`, refreshed by updates).

The `jos` command contains the TUIs: `jos wifi`, `display`, `audio`, `power`,
`drives`, `record`, `vpn`, `agents`, `top`, `bar`, `calendar` (click the clock in the bar; it also shows a world clock, see below), plus:

- `jos calendar`: a month calendar with a world clock beside it. The clocks
  are the local zone, London, New York, San Francisco and Tokyo; to change
  them, write `~/.config/just-os/clocks`, one city per line, `Name = Area/City`
  or just `Area/City` (`#` starts a comment). The file replaces the list, in
  the order you write it. A zone unknown to the system shows "unknown zone".
- `jos top` (Super Ctrl S or Super Shift T): where the memory goes, CPU, GPU and the biggest
  programs. `c` closes the selected one (it asks first), `a` starts a Claude
  Code agent in an hc terminal to find the cause. btop stays in the launcher.
- `jos update`: shows the Arch news, asks all questions (AUR choice, firmware) first, then updates pacman and AUR packages without waiting, and
  checks for firmware updates and needed reboots.
- `jos extras`: lists the optional software and installs or removes it (`/` to
  search). Removal keeps packages that something else still needs.
- `jos self-update`: gets the newest just-os (see below).
- `jos sync`: applies your jos-home. It also reloads Hyprland when it changed
  a file Hyprland reads, and shows config errors.

### Updating just-os itself

`jos update` updates Arch packages only. `jos self-update` updates just-os:

1. It pulls the checkout in `~/.local/share/just-os` (`git pull --ff-only`;
   it clones `https://github.com/klemengit/just-os` first if the checkout is
   missing, for example when the installer was offline).
2. It installs a new `jos` when `jos/` changed. It downloads the binary that
   GitHub built; if there is none yet, it builds it (it installs Go only for
   the build and removes it again).
3. It runs `sudo sh install/00-files.sh`, which puts the defaults, scripts and
   system files in place again.
4. It runs `jos sync` (when you have a jos-home).

The launcher has it as "Update just-os". The repo is private for now, so log
in once with `jos-github-login` (launcher: "GitHub login"). Without it, `jos self-update`
says so in one line. It stops when the checkout has local changes. The other
`install/NN-*.sh` steps (packages, system services) are not run again; run one
by hand with `sudo sh ~/.local/share/just-os/install/NN-name.sh` when a change
needs it.

## Safety net

- **Snapshots:** snapper takes a snapshot before every package change. You can
  boot any snapshot from the Limine boot menu.
- **Backup kernel:** the boot menu also has the LTS kernel (the long-term
  support version), in case the main kernel breaks.
- **Firewall:** ufw blocks incoming connections; extras such as `ssh` open only what they need.
- **Encryption:** the disk is encrypted with LUKS.
- **NVIDIA:** on a machine with an NVIDIA card from 2018 or newer, NVIDIA's own
  driver is installed; a second chip in a laptop switches off while unused.
- **Memory:** zram (compressed swap in memory) and systemd-oomd (stops a
  runaway program before the system freezes); a notification warns before that.

## Repo layout

| Path | Contents |
|---|---|
| `install/` | Install steps (`NN-name.sh`, run as root, safe to run again) and `jos-install` |
| `config/` | Defaults copied to `/usr/share/just-os`, and the package lists |
| `bin/` | Scripts copied to `/usr/local/bin` |
| `home/` | Starter files for a new user's home (only the import lines) |
| `extras/` | Optional software: `packages`, `setup/`, `uninstall/`, `README` |
| `jos/` | The `jos` command (Go, one static binary) |
| `docs/` | Screenshots |

To get changes from this repo onto an installed machine, run `jos self-update`
(it does a `git pull` in `~/.local/share/just-os` and `sudo sh install/00-files.sh`
for you). To apply all steps again, run each `install/NN-*.sh` with `sudo sh`.

## License

MIT, see `LICENSE`. Files copied from other projects, with their licenses,
are listed in `NOTICE`.

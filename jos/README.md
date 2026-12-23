# jos

Small keyboard-driven TUIs for just-os, in one static binary. Charm libraries
(Bubble Tea v2, Lip Gloss v2), Tokyo Night colours from `internal/style`.

    jos wifi     Wi-Fi via NetworkManager (D-Bus, no nmcli)
    jos display  Monitor info, brightness, nightlight (Hyprland)
    jos power    Battery and power profile (sysfs, power-profiles-daemon)
    jos audio    Volume, mute, default output and input (PipeWire)
    jos agents   Claude account usage and switching (claude-swap), OpenRouter credit
    jos top      Memory, CPU, GPU and the biggest programs; close one or ask an agent
    jos bar      Waybar layout: move and hide icons
    jos drives   USB drives: mount, unmount, eject (lsblk, udisksctl)
    jos extras   See, switch on and uninstall just-os extras (vpn, tailscale, langs)
    jos record   Options popup before a screen or audio recording (jos-record records)
    jos update   Arch news, pacman and AUR update, reboot and firmware check
    jos self-update  Newest just-os: pull checkout, new jos, files, jos sync
    jos install  Install just-os from the live USB (questions, then install/jos-install)

## Build and install

    go build -trimpath -ldflags="-s -w" -o ~/.local/bin/jos .

## jos wifi

Flags: `--demo` (fake in-memory backend, touches nothing; also `JOS_DEMO=1`),
`--once` (print one frame and exit), `--timing`.

| Key | Action |
|---|---|
| j / k, arrows | move |
| Enter | connect (saved: activate; new secured: password field; open: direct) |
| Tab | show or hide the password |
| Tab, Ctrl S in the 802.1X form | next field, show or hide the password |
| d | disconnect |
| f | forget saved network (then y to confirm) |
| r | rescan |
| w | Wi-Fi radio on/off |
| q, Esc | quit |

802.1X networks (eduroam, company Wi-Fi) ask for a username and password, the
method (PEAP with MSCHAPv2 by default) and how to check the server: a CA file
and the server name in its certificate. With only a server name the system CAs
are used; with neither, it warns before connecting, because any network with
that name could then collect the login. A university's CA and server name are on
<https://cat.eduroam.org>. The form keeps its content after a failed login.

## jos display

Monitor layout and settings on one screen: the monitors drawn to scale, and
for the selected one its resolution (with refresh rate), size (scale as a
percentage, only values Hyprland takes as given), brightness and on/off.
Arrows put the selected monitor left of, right of, above or below the others,
always edge to edge; a layout with overlapping or detached monitors is never
produced and is refused on apply. Enter saves the layout for exactly this set
of connected monitors ("desk") in `~/.config/hypr/monitor-layout.lua`,
reloads Hyprland and undoes it unless kept within 10 s. Brightness applies at
once: `brightnessctl` for the laptop, `ddcutil` for external monitors (read in
the background; "not supported" when the monitor does not answer DDC/CI).
The rows stay where they are whatever the state (header, canvas, one row for
monitors that are off or mirroring, settings, status, help; the keys overlay
covers the rows below the canvas), and the canvas keeps its scale and place
while the layout still fits; it refits when the monitors plugged in or the
window change, or when the layout no longer fits or becomes far too small.
Flags: `--demo`, `--once` (`--size=WxH`, default 72x22), `--timing`.

| Key | Action |
|---|---|
| tab / shift+tab | select monitor |
| ← → ↑ ↓ | place it left of / right of / above / below the others |
| j / k | setting row |
| h / l (H / L) | change value (small steps) |
| Enter | apply, save for this desk; y keeps, n or 10 s undoes |
| m | mirror the laptop on the external monitors (jos-mirror, wl-mirror), for now, not saved; also stops a mirror set in advanced |
| o | laptop screen off / on, for now (not saved; 10 s undo when off) |
| a | advanced: rotation, mirror a monitor, edge offset, exact x / y, default workspace |
| r | read the monitors from Hyprland again |
| ? | keys |
| Esc, q | discard changes / back / quit |

## jos power

Battery (percent, state, time to empty or full, draw in W, health =
energy_full / energy_full_design, cycles) from `/sys/class/power_supply`,
refreshed every 2 s; fields the battery does not report are hidden. A charge
limit (`charge_control_end_threshold`) is changed with h/l on its row
(no confirmation; kept across reboots by a udev rule, see install/75-charge-limit.sh). The power profile
(power-saver, balanced, performance) is read and set through
power-profiles-daemon on D-Bus (UPower name first, `net.hadess` as fallback);
without the daemon one dim line says so. Flags: `--demo`, `--once`, `--timing`.

| Key | Action |
|---|---|
| j / k, arrows | select profile |
| Enter | set the selected profile |
| q, Esc | quit |

## jos bar

Arranges the icons of the bar (it does not add or edit them; that is done in the
config by hand), in three columns: Middle (icons left and right of the
clock), Right side (Left side with the workspaces on the right) and Hidden.
The clock is always in the middle: the file gets `"modules-center": ["clock"]`
and one `custom/fill` on each side; `expand-left`, `expand-right`,
`expand-center`, `fixed-center` and `no-center` are put right if the user file
sets them otherwise. So many icons that one side needs more than half the bar
still push the clock. Icons in the old layout (beside the clock in the center,
with `custom/pad`) keep their side of the clock; icons between the workspaces
and `custom/fill` move to the left of the clock.

Labels: none = in the default bar, `optional` = just-os has it but not in the
bar, `custom` = only in your file, `new` = came with an update since the last
time (`~/.local/state/just-os/bar-seen`).

`◦` marks a just-os icon that the bar does not always show (updates, sleep
disabled, recording, drives, tray); the line under the columns says when the
selected one shows. A new default module with an `exec` needs an entry in
`visibility` (`internal/bar/layout.go`), or the tests fail.

`s` writes only the three lists and those keys in
`~/.config/waybar/config.jsonc` (comments and the rest stay; a symlink stays a
symlink). It backs the file up to `~/.local/state/just-os/bar-backup/`, restarts
the bar, and puts the old file back if waybar is not running after 1 s. A file
it cannot read is never written.

When the file is a link into jos-home, `s` does what `jos extras` does: it pulls
jos-home first (a skipped or failed pull is shown and saving goes on; if the
config changed since it was loaded, it is reloaded and not written), and after
the bar runs it asks `Commit "Bar: change layout" in your personal repo? [y/N]`.
y commits only that file; it never pushes. The pull stops after 10 s; q, Esc or
Ctrl+C during it quit without saving.

A file linked from a layer is not written to: the new one goes to
`home/.config/waybar/config.jsonc` of jos-home, which wins over the layer, and
the link there. Flags: `--demo`, `--once`, `--timing`.

| Key | Action |
|---|---|
| h / l, left / right | column |
| j / k, up / down | move the cursor |
| J / K | move the icon down / up (in Middle also across the clock) |
| H / L | move the icon to the column left / right |
| w | workspaces left or right |
| r | default lists, workspaces back on the left (not saved until s) |
| s | save |
| q, Esc | quit (asks when not saved) |

## jos drives

Removable drives (lsblk: hotplug or removable disks with media), each with its
filesystems, label, size and mount point; refreshed every 2 s. Acts through
udisksctl, so no root is needed. On a drive row the keys act on all its
filesystems. `--status` prints the bar module's JSON (an icon only while a
drive is plugged in). Flags: `--demo` (includes an encrypted drive, passphrase
`demo`), `--once`, `--status`.

An encrypted (LUKS) partition shows as "encrypted". Enter or m on it asks for
the passphrase (hidden; Tab shows it, Ctrl+U clears it, Esc cancels), unlocks it
with udisksctl and mounts it. The passphrase goes to udisksctl on its standard
input, never in a command line, a file or a log. After a wrong passphrase the
prompt stays for another try. Long error messages wrap in the window.

| Key | Action |
|---|---|
| j / k, arrows | select |
| Enter, m | mount |
| u | unmount |
| e | eject: unmount all, lock encrypted partitions, then power the drive off |
| o | open the mount point in a terminal file manager (shown only if yazi, lf, nnn, ranger or mc is installed) |
| r | refresh |
| q, Esc | quit |

## jos update

Not a TUI: a short flow in the terminal. All questions come first, then the
update runs to the end without waiting, and a desktop notification says "Update
done" (counts, "restart needed") or "Update failed" (the step).

1. Arch news published since the last update (`~/.local/state/just-os/news-seen`;
   first run: last 30 days).
2. Pending updates, found without sudo: repo packages (`checkupdates`, listed
   only), AUR packages (`yay -Qua`, with the AUR check: changed at least 3 days
   ago, same maintainer, also for new AUR packages they need; questions about
   risky ones, default No) and firmware (fwupd).
3. A numbered list of the AUR packages, each `[x]` or `[ ]` (held-back ones start
   unmarked). Enter takes it as marked, numbers (`1 3`) toggle and show the list
   again, `n` takes none. Unchosen packages wait for the next update.
4. If firmware is pending: "Install firmware at the end?" (it never restarts the laptop by itself; a restart finishes it).
5. "Update now?", then `sudo -v` once (the password), kept alive every 60 s.
   Then `sudo pacman -Syu --noconfirm` (snap-pac snapshots before and after) and
   `yay -S` for the chosen AUR packages by name, with no prompts; then the reboot
   check (running kernel's modules gone from `/usr/lib/modules`), the firmware
   update if chosen, and the notification.

Without a terminal the AUR check asks nothing (risky packages are held back) and
the AUR list stays as marked. Flags: `--dry-run` (print the update commands, run
only the checks, ask nothing that changes anything), `--news`, `--wait` (wait
for Enter at the end; the launcher uses it).

## jos self-update

Not a TUI. Updates just-os itself (`jos update` does the Arch packages). The
installer clones `https://github.com/klemengit/just-os` to
`~/.local/share/just-os` (when online; the repo is private for now, so the
clone may fail until `jos-github-login`, which runs `gh auth login` and `gh auth setup-git`). `jos
self-update` then: clones it if missing, stops if it has local changes, runs
`git pull --ff-only`, installs `jos` with sudo when the
`jos/` tree differs from the last install (`~/.local/state/just-os/jos-built`):
it downloads the binary that GitHub built for that tree (checked against the
checksum committed in `.github/jos.sums`), or, if there is none or the check
fails, builds it with Go (installed for the build and removed again), runs `sudo sh
install/00-files.sh`, and runs `jos sync` when `~/.local/share/jos-home`
exists. Git sign-in failures print one line: run `gh auth login`, then `gh auth
setup-git`. Flags: `--dry-run`, `--wait` (the launcher uses it). `JOS_SRC`
overrides the checkout path. Other `install/NN-*.sh` steps are not rerun.

Before every commit that changes `jos/`, run `git add jos &&
.github/jos-release && git add .github/jos.sums`. It builds the staged `jos/`
and writes the checksums; GitHub must get the same bytes, else it publishes
nothing. Without this step the update still works, but each machine builds
`jos` itself.

## jos-github-login

A script in `bin/`, not a `jos` subcommand. Runs `gh auth login` (web flow,
`BROWSER=jos-open`), `gh auth setup-git`, then finishes what the installer could
not: `jos self-update` when `~/.local/share/just-os` is missing, and
`jos sync URL` (or `jos sync`) when `~/.local/state/just-os/pending-github`
holds `home=URL`. The installer writes that file (lines `just-os=missing`,
`home=URL`) when the clone or the sync failed. On login Hyprland runs
`jos-github-login --first`: when the file exists and the question was not
answered with No (`~/.local/state/just-os/github-asked`), a terminal asks
"Log in to GitHub now? [Y/n]". Success removes both files. Already logged in:
it says so and only does the finishing steps. Launcher: "GitHub login".

## jos install

For the Arch live USB, as root. Six steps (Enter or Tab next, Esc or Shift+Tab
back): disk and layout, computer and user name, time zone and keyboard,
password, jos-home URL (optional), summary. The summary lists what is erased
and what is kept; the install starts only when you type the disk (or
partition) path. Disk choices: erase the whole disk; install into one
partition of at least 20 GiB and keep the others (reuses the existing boot
partition without formatting it, if it has 1 GiB free and no other Arch
kernels); edit partitions first with cfdisk; for an encrypted partition,
"Reinstall, keep my files" (asks for the current disk password, keeps `@home`).
In both partition choices a boot partition screen follows: keep it (default), or
erase it. Erasing lists what is on it (the folders under `EFI/`, any kernels),
needs only a partition of 1 GiB or more (not free space), asks to type the
partition path, and removes the boot loaders of every other system on it
(Windows too); the summary shows it as ERASED. Without a boot partition that
can be kept, erasing is the only way on.

The window only asks. `install/jos-install` of the repo does the work: it gets
the answers as `JOS_*` environment variables (`JOS_MODE` = `disk`, `part` or
`reinstall`, `JOS_DISK`, `JOS_PART`, `JOS_ESP`, `JOS_CLEAR_ESP` (`1` formats the boot partition; `0` in part and
reinstall), `JOS_HOSTNAME`, `JOS_USER`,
`JOS_PASSWORD`, `JOS_LUKS_PASSWORD`, `JOS_TIMEZONE`, `JOS_XKB_LAYOUT`,
`JOS_HOME_URL`, `JOS_GIT_NAME` and `JOS_GIT_EMAIL` (optional, written as the user's
global git config), `JOS_CONFIRM`). Its `==> ` lines become the progress list; other
output is shown on failure. Flags: `--repo DIR` (default: the parent of the
binary's directory, the current directory, `/root/just-os`), `--dry-run`
(print the answers, passwords as `***`, and exit), `--demo` (fake disks and a
fake install; a computer name `fail` shows a failed install; the demo disk
password is `demo`), `--once`.

## jos audio

Replaces wiremix as the audio popup. Output (sinks) and input (microphones,
not monitors) each show the volume and muted state of the default device and a
list of devices with friendly names; the default one is marked `● active`.
Both blocks sit on one screen when they fit, otherwise two tabs (1 Output /
2 Input). Reads `pw-dump` (JSON) every second, so Bluetooth devices appear and
vanish live; acts with `wpctl set-volume`, `set-mute`, `set-default`.
Volume and mute apply to the section's default device (the bar shown), capped
at 100 %. Flags: `--demo`, `--once`, `--timing`.

| Key | Action |
|---|---|
| j / k, arrows | select device in the section |
| h / l, left / right | volume -5% / +5% |
| m | mute / unmute |
| Enter | make the selected device the default |
| Tab, 1, 2 | switch section |
| q, Esc | quit |

## jos agents

Usage of every Claude account from `cswap list --json`: per account the slot
number, alias or email, `● active`, 5h and 7d bars (green < 70 %, amber < 90 %,
red above) with "resets in ...", and dimmer per-model weekly lines. The popup
opens at once with a loading line; usage loads in the background, refreshes
every 3 min and on `r`. Switching runs `cswap switch <n> --json`; the result or
error shows in a status line. `p` cycles a "pace" mark `┃` on the 7d bars: off, 7 days
(even use over the 7 days) or week-days (Mon-Fri add 20 % each, the weekend adds
nothing). Compare your real 7d % with it. The mode is kept in
`~/.local/state/just-os/pace`; the Waybar tooltip then shows `7d 34% (pace 40%)`.
Without `cswap` one dim line says so. Flags:
`--demo` (fake accounts and fake OpenRouter data, nothing real changes), `--once`, `--timing`.

With an OpenRouter management key, an "OpenRouter" block below the accounts
shows the credit left (credits bought minus used) and spending: today (the
current UTC day), and the last 7 and 30 completed UTC days (they end yesterday,
because OpenRouter's activity data has no partial day), plus up to three top
models of the last 7 days. Only what the API returns is shown. It loads in the
background on its own, with a 10 s limit, so an OpenRouter error never hides or
delays the accounts; it works without `cswap`. Without a key the window is
unchanged, apart from the `o` hint.

The key must be a management key (an ordinary API key is refused). It is read
from `$OPENROUTER_MANAGEMENT_KEY`, then `~/.config/just-os/openrouter_key`, then a
line `OPENROUTER_MANAGEMENT_KEY=...` in `~/.config/secrets/api.env` (read as text,
never sourced). `o` opens a masked field (paste works); Enter checks the key with
one call to openrouter.ai and saves it to the just-os file (folder 700, file 600),
Esc cancels. With a saved key `o` offers replace or remove. `o` manages only that
file and says so when the key in use comes from elsewhere. The key is sent only
to openrouter.ai (redirects are not followed) and is never printed or logged.

`jos agents --status` prints one line of Waybar JSON: `text` is a robot icon,
`class` is `ok`, `warn` (>= 70 %), `crit` (>= 90 %) from the active account's
larger of 5h and 7d, or `none` on any error; `tooltip` has one line per
account, plus one line with the OpenRouter credit left when a key exists and the
call answers in time. It gives up after 10 s.

| Key | Action |
|---|---|
| j / k, arrows | select account |
| Enter | switch to the selected account |
| b | switch to the best account (`--strategy best`) |
| r | refresh |
| o | add, replace or remove the OpenRouter key |
| q, Esc | quit |

## jos top

One screen, refreshed every 2 s. CPU (total, load), temperatures (CPU package,
SSD, Wi-Fi, board, NVIDIA when awake; yellow from 80 °C and red from 90 °C, SSD
from 65 and 75; missing sensors are left out), GPU
(Intel clock against its maximum as a "busy" sign; NVIDIA is read with
`nvidia-smi` only while sysfs says it is awake, at most every 15 s, else
"asleep"), RAM by what holds it (programs, files in RAM folders, compressed
swap, kernel, other, disk cache, free) with swap used, and the 8 biggest
programs with memory (own plus swap) and CPU (share of the whole processor).

Programs are grouped as in `jos-memory` (an hc terminal, a user service or a
program with its children; desktop parts and anything under 100 MB are left
out), and `c` closes them the same way, after `y`. `a` starts Claude Code in a
new hc terminal in `$HOME` with the numbers on screen (no window titles) and
the task to find the cause without changing anything unasked. Flags: `--demo`,
`--once`, `--timing`.

| Key | Action |
|---|---|
| j / k, arrows | select program |
| c | close it (y confirms, any other key cancels) |
| a | ask an agent |
| q, Esc | quit |

## jos vpn

One window for the GlobalProtect VPN (through gpconnect) and Tailscale, as two tabs. It opens on the one in use (VPN if connected or connecting, else Tailscale if connected, else VPN). `jos tailscale` is the same window opened on the Tailscale tab.

Both are extras (`vpn`, `tailscale`, switched on by `jos sync`): a tab shows only when its extra is on, `--status` prints empty text (no bar icon) when neither is, and the command prints "Not enabled: ..." instead of opening.

Keys everywhere: Tab / Shift-Tab or 1 / 2 switch tab, q / Esc quit. While the VPN password or portal field has focus, every key goes to that field (Esc cancels it).

- VPN tab: status with timer, portal, address, ESP or HTTPS, session expiry, idle timeout, warnings. Enter/c connect or disconnect, e edit portal, r refresh. The root password is asked in the window (masked) and handed to sudo through a 0600 FIFO; it is never logged or stored.
- Tailscale tab: up/down and exit-node switches, an exit-node picker and a dim peers list (refreshes every 5 s). j/k move, Enter toggle or pick, r refresh. Needs `sudo tailscale set --operator=$USER` once.

Flags: `--demo`, `--once`, `--timing`, `--status` (one Waybar JSON line for both, read in parallel, 3 s limit). Class: `error` (VPN failed or needs the password), `connecting` (VPN coming up, text shows the timer), `on` (VPN connected or a Tailscale exit node is active), `ts` (only Tailscale connected), `off`. The tooltip has one line per service.

## jos extras

Window: every extra in `/usr/share/just-os/extras` with its status (off, on,
pending, or on from a shared layer). Space marks a change, Enter applies. Flags:
`--demo`, `--once` (`--once --mark vpn,langs` draws the confirm screen).

Command line, same code path as the window:

    jos extras list
    jos extras add NAME...       add to the extras file in jos-home, then jos sync
    jos extras remove NAME...    uninstall (asks y/N; --yes skips; --dry-run shows only)

Uninstall runs `uninstall/NN-*.sh` of the extra, then `pacman -Rns` on the
packages it brought: those recorded in `~/.local/state/just-os/extras.d/NAME.pkgs`
by `jos sync` when the extra was switched on (packages that were not installed
then). Without a record (extras set up before this existed) the extra's package
list is used, and the confirm screen says so. A package stays when it is a
default package, is in a `packages` file of jos-home or a layer, or belongs to
another enabled extra. A package that a package outside the set needs (found
with `pacman -Rs -p`) also stays, shown as "needed by udiskie". Only if pacman
still refuses, nothing is changed. Then the name leaves the extras file and the state file,
and its entries leave `setup-done`, so switching it on again runs setup again.
`add` and `remove` first pull jos-home (jos sync skips a pull when the extras
file has local changes), then edit the file, then apply. Packages that are not
in the repos are installed from the AUR with yay by `jos sync`, as for any
`packages` file. Afterwards it offers `git commit` of the extras file in jos-home (`--commit`,
`--no-commit`; never pushes).

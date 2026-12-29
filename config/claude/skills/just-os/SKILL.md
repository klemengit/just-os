---
name: just-os
description: >
  Use on a just-os machine (plain Arch + Hyprland setup with the `jos` command) for anything about the
  desktop or system: editing ANY file in ~/.config/ (hypr, waybar, foot, fuzzel, bash), Hyprland, key
  bindings, keybindings, launcher actions, monitors and displays, wifi, audio, power and charge limit,
  USB drives, screen recording, VPN, background, light/dark theme, lock screen and idle, snapshots, boot
  menu, firewall (ufw), system updates, `jos` commands (update, sync, extras, wifi, display, audio,
  power, drives, record, vpn, agents, install), extras (optional software), installing packages, and the
  personal repo "jos-home". Not for developing just-os itself, except for the safety rules below.
---

# just-os skill

just-os is a plain Arch Linux + Hyprland desktop: keyboard driven, small terminal tools (TUIs), updates
that never touch the user's config. Its source repo is the one the user cloned it from (README.md there).
Read freely in `/usr/share/just-os`; never write there.

## Safety rules

- **Never edit `/usr/share/just-os` or `/usr/local/bin` by hand.** `install/00-files.sh` of the
  just-os repo rewrites them (updates too). If the user develops just-os, change the repo, then run
  `sudo sh install/00-files.sh` from it. For the user's own taste, use the files in the next section.
- Ask before `sudo`, before a reboot or log out, and before `git push` (never push without a clear yes).
- Hyprland, waybar and the lock screen are live: a broken config can leave the user without a desktop.
  Make small edits, reload, check for errors (see "Apply a change").
- Do not edit the top-level stub files (`~/.bashrc`, `~/.config/hypr/hyprland.lua`, ...). They hold only
  the line that loads the defaults.

## Two layers: defaults and your file

Every config is just-os defaults (in `/usr/share/just-os`, replaced by updates) plus the user's own
file, loaded last, so it wins. No update writes the user's file.

| Config | Top-level file (import only) | Where the user's own settings go |
|---|---|---|
| Hyprland | `~/.config/hypr/hyprland.lua` (`dofile` of the default) | `~/.config/hypr/user.lua`, then `user-dark.lua` or `user-light.lua` (per theme) |
| bash | `~/.bashrc`, `~/.bash_profile` | `~/.config/bash/user.sh` |
| Idle (hypridle) | `~/.config/hypr/hypridle.conf` (`source` line) | below the `source` line, same file |
| Lock screen | `~/.config/hypr/hyprlock.conf` (`source` line) | below the `source` line |
| Terminal (foot) | `~/.config/foot/foot.ini` (`include=` line) | below the `include=` line |
| Launcher look (fuzzel) | `~/.config/fuzzel/fuzzel.ini` (`include=` line) | below the `include=` line |
| Bar (waybar) | `~/.config/waybar/config.jsonc` (`include`) | keys in the same file; `style.css` has an `@import`, rules go below it |
| Launcher actions | `/usr/share/just-os/launcher/actions.tsv` | `~/.config/just-os/actions.tsv` |
| Notifications (mako) | `~/.config/mako/config` (`include` line) | below the `include` line |

- Bar layout: the launcher action "Edit bar layout" (`jos bar`) moves and hides icons, keeps the
  clock in the middle and restarts the bar on save. `jos-bar-edit` copies the default module lists
  into `~/.config/waybar/config.jsonc`, opens nvim, restarts the bar on close. To add an icon see
  "Bar icons".
- `jos display` writes the monitor layout to `~/.config/hypr/monitor-layout.lua` (state, never replaced).
  Do not hand-edit it; use `jos display` (Super Ctrl D).
- An error in `user.lua`, `user-dark.lua` or `user-light.lua` is reported by a notification and the defaults stay active.
- Defaults to read before overriding: `/usr/share/just-os/hypr/hyprland.lua`, `hypr/jos-binds.lua`,
  `hypr/monitors.lua`, `hypr/hypridle.conf`, `foot/foot.ini`, `waybar/config.jsonc`, `bash/*`.
- If a user file is a symlink into `~/.local/share/jos-home/home/...`, it belongs to jos-home (next
  section). `readlink -f FILE` tells.

## jos-home: the personal repo

The user keeps their setup in a git repo of their own. `jos sync URL` the first time, then `jos sync`
(pull, then apply). The checkout is `~/.local/share/jos-home`. `jos sync --dry-run` shows what would
change. Applying twice changes nothing.

| In the repo | Effect of `jos sync` |
|---|---|
| `repos` | `URL  target` clones a config repo (e.g. nvim to `~/.config/nvim`); `URL  (layer)` adds a shared repo with this same layout, applied before the personal one. `#` comments. |
| `packages` | One package per line, pacman or AUR (built with yay after the same check as `jos update`; without a terminal a risky one is skipped, and the next `jos sync` tries again). |
| `extras` | One just-os extra per line (see Extras). |
| `home/` | Files mirroring `~`, linked in as symlinks. Editing `~/.config/x` then edits the repo. An existing real file is moved to `NAME.jos-bak-DATE`. |
| `setup/NN-name.sh` | Run once as the user (bash, cwd `~`), recorded in `~/.local/state/just-os/setup-done`. |
| `update/NN-name.sh` | Run on every sync after setup; must be quick when nothing changed. |

`home/` cannot replace these just-os stubs (they are skipped): `.bashrc`, `.bash_profile`,
`.config/hypr/{hyprland.lua,hypridle.conf,hyprlock.conf}`, `.config/fuzzel/fuzzel.ini`. The user's own
files (`user.lua`, `user.sh`, `foot.ini`, `.config/waybar/{config.jsonc,style.css}`,
`.config/just-os/actions.tsv`, anything else) can be in `home/`.

**Where a change goes.** Wanted on every machine (a key bind, a shell alias, a package, an extra, a
launcher action) goes in jos-home. Only for this machine (a monitor quirk, a one-off test) stays a local
edit of a file that is not a jos-home symlink. If unsure, ask in one line.

**Changing jos-home:** edit in the checkout (or through the symlink), `git -C ~/.local/share/jos-home
add` the files and commit, ask the user before `git push`, then `jos sync`. Never write secrets (SSH
keys, tokens) into the repo. `jos sync` skips the pull when the checkout has uncommitted changes.

## Bar modules: one style for all

A new waybar module (custom or user) looks and acts like the default ones:

- **Icon only**, one JetBrainsMono Nerd Font glyph; no text or counts in the bar. Numbers and details go in
  the `tooltip`. The script prints JSON (`"return-type": "json"`: `text`, `tooltip`, `class`).
- **State by colour**, through `class` and the bar palette: idle/off `#565f89`, normal `#c0caf5` (no rule),
  on/good `#9ece6a`, attention `#e0af68`, error `#f7768e`. One rule per class, `#custom-NAME { padding: 0 10px; }`.
- **Click opens the module's TUI** with `jos-popup CMD` (the same click again closes it).
- **Refresh:** `interval` for polling (minutes, not seconds) and a `signal` so the tool can refresh it at once
  (`pkill -RTMIN+N -x waybar`). Taken: 9 nightlight, 10 recording, 11 idle, 12 drives, 13 nosleep, 14 updates (see
  `"signal"` in `/usr/share/just-os/waybar/config.jsonc`), 20 jd (todo tasks). Pick a free number.

## jos commands

| Command | What | Key (Super = logo key) |
|---|---|---|
| `jos wifi` | Wi-Fi networks (NetworkManager) | Super Ctrl N |
| `bluetui` | Bluetooth (not a jos command) | Super Ctrl B |
| `jos audio` | Volume, mute, default output and input | Super Ctrl A |
| `jos display` | Monitor layout, resolution, scale, brightness; Enter saves for this set of monitors, y keeps | Super Ctrl D |
| `jos power` | Battery, power profile; charge limit: row 0, h / l change it | Super Ctrl P |
| `jos drives` | USB drives: mount (asks the passphrase of encrypted ones), unmount, eject | Super Ctrl U |
| `jos bar` | Bar layout: move and hide icons, workspaces left or right; s saves and restarts the bar (a config in jos-home: pulls first, then asks to commit, never pushes) (`--demo`, `--once`) | launcher: Edit bar layout |
| `jos calendar` | Month calendar: Monday first, ISO week numbers; h/j/k/l day, n/p month, N/P year, t today; world clock beside it, cities in `~/.config/just-os/clocks` (one per line, `Name = Area/City`, `#` comments; the file replaces the defaults London, New York, San Francisco, Tokyo) (`--demo`, `--once`) | click the clock; launcher: Calendar |
| `jos agents` | Claude accounts usage and switching | Super Ctrl X |
| `jos top` | Memory, CPU, GPU and the biggest programs; c closes one, a asks an agent | Super Ctrl S or Super Shift T; launcher: System monitor |
| `jos record` | Options before a screen recording; What: area, full screen or audio only (`jos-record` records; `jos-record audio` = mic + system sound, two Opus tracks in one `.mka` in `~/Videos`) | Alt Print |
| `jos vpn`, `jos tailscale` | VPN and Tailscale (only with those extras on) | Super Ctrl V |
| `jos extras` | Optional software | launcher: Extras |
| `jos update` | Arch news, pacman and AUR update (AUR updates changed under 3 days ago, with a changed maintainer, or needing such an AUR package are held back; it asks per package, default no), reboot and firmware check | launcher: Update system; bar icon `custom/updates` (`jos-updates`, hourly) shows when a kernel update waits or the last full update is a week old, click runs it |
| `jos self-update` | Update just-os itself: pull ~/.local/share/just-os, new jos (ready-made from GitHub, else built), `00-files.sh` (also installs newly added default packages), `jos sync` | launcher: Update just-os |
| `jos-github-login` | `gh auth login` + `gh auth setup-git`, then finish a failed install clone/sync (`~/.local/state/just-os/pending-github`); offered once at first login | launcher: GitHub login |
| `jos sync` | Apply jos-home | none |
| `jos install` | Installer on the live USB only | none |

Popups come from `jos-popup CMD` (floating window; the same key again closes it).
A new popup replaces the open one, unless that one was moved into the grid (Super T). The charge limit is
saved in `/etc/just-os/charge-limit` and put back at boot. `jos update --dry-run` prints the commands
only. Most TUIs take `--demo` (fake data, changes nothing). Full key tables: `jos/README.md` of the repo.

## Extras

Optional software, off by default, in `/usr/share/just-os/extras/NAME/`.

- `jos extras list`; `jos extras add NAME...` (adds to the `extras` file in jos-home, then `jos sync`);
  `jos extras remove NAME... [--yes] [--dry-run]` (uninstall; keeps packages something else needs).
  `add` and `remove` offer a `git commit` of the extras file in jos-home and never push.
- Layout of an extra: `README` (its first line is the description shown in the list), `packages`
  (one per line; AUR names are fine), optional `setup/NN-*.sh` (run once as the user on switch-on),
  optional `update/NN-*.sh` (run on every sync), optional `uninstall/NN-*.sh`, optional `actions.tsv` (launcher lines shown only while it is on).
- Records: `~/.local/state/just-os/extras` (enabled list), `~/.local/state/just-os/extras.d/NAME.pkgs`
  (packages the extra brought in; used by remove), `~/.local/state/just-os/setup-done`.
- Extras that open firewall ports do it in their `setup/` with `sudo ufw allow ...` (comment `jos ssh`,
  `localsend`) and remove them in `uninstall/`. The docker extra closes
  published ports to other machines (`ufw-docker`); open one with `sudo ufw-docker allow CONTAINER PORT`.

- Extras `fingerprint` (fprintd) and `security-key` (pam-u2f), both untried on real hardware: their `setup/`
  adds one marked `auth sufficient` line at the top of `/etc/pam.d/sudo` and `polkit-1` with
  `sudo jos-pam-auth add NAME SERVICE 'LINE'` (checked, backed up in `/etc/just-os/pam-backup/`; `remove`
  takes out exactly that line). The password keeps working. Fingerprint also adds a marked `auth { fingerprint }`
  block to the user's `~/.config/hypr/hyprlock.conf`. Launcher: "Enroll fingerprint", "Register security key".
  Never edit those PAM files by hand; use `jos-pam-auth`.

## Key bindings and the launcher

Hyprland uses the Lua config (`hl.bind(...)`), not the old `bind =` lines. `mainMod` is SUPER.

- Add a key in `~/.config/hypr/user.lua`:
  `hl.bind("SUPER + F12", hl.dsp.exec_cmd("notify-send hello"))`. Other dispatchers: `hl.dsp.window.close()`,
  `hl.dsp.focus({ direction = "left" })`, `hl.dsp.window.move({ workspace = "3" })`. See the defaults in
  `/usr/share/just-os/hypr/hyprland.lua` for more.
- `jos-binds.lua` (loaded by the defaults before any bind) sets each bind's description to the command
  it runs, because `hyprctl binds` cannot say. `jos-keybindings` (Super Alt K) and the launcher read it.
  A bind in `user.lua` gets this automatically. Pass your own `{ description = "..." }` to override.
- Keys: Super Space launcher, Super Alt Space system menu, Super Return terminal, Super W or Q close,
  Alt Tab / Alt Shift Tab next/previous window on this workspace, Super T floating or in the grid,
  Super left/right drag move/resize a window, Super 1-9 and 0 workspace (Shift moves the window), Super H/J/K/L move window to that screen,
  Super Ctrl L lock, Super Shift S screenshot of an area, Super Alt V clipboard history,
  Super Ctrl T light/dark, Super Ctrl Shift N nightlight, Super B browser (Brave Origin),
  Super Ctrl S or Super Shift T system monitor (`jos top`) popup, Super Shift M exit Hyprland.
- Focus follows clicks only, not the mouse (`follow_mouse = 2`, `float_switch_override_focus = 0`).
- Launcher actions: lines `name<TAB>icon<TAB>command<TAB>category` merged in this order: default
  `/usr/share/just-os/launcher/actions.tsv`, then enabled extras' `actions.tsv`, then
  `~/.config/just-os/actions.tsv`. The same name replaces the earlier line. Real tabs, `#` comments.
  `jos-actions` prints the merged list. The launcher shows the key next to an action when a Hyprland bind
  runs exactly the same command.
- **Rule: keys only for common actions; rare ones get a launcher entry (actions.tsv), no key.**

## Bar icons

The two bar files may be links into jos-home (`readlink -f FILE` tells). The steps below then change the
repo: edit the link's target, never replace the link (`cp` writes through it; `mv`, `rm` and `sed -i`
do not), and commit there afterwards (see "jos-home").

To add an icon (a button) to the bar, `NAME` being a new module name in lower case:

1. Back up: `cp ~/.config/waybar/config.jsonc{,.bak}; cp ~/.config/waybar/style.css{,.bak}`.
2. In `config.jsonc`, inside the outer `{ }`, add the definition (mind the comma between keys, also
   after the `"include"` line):

   ```jsonc
   "custom/NAME": {
     "format": "󰎞",
     "tooltip-format": "Notes",
     "on-click": "foot -e nvim ~/notes.md"
   }
   ```

   A status icon instead has `"exec": "SCRIPT"`, `"return-type": "json"` and `"interval": 60`
   (seconds), no `"format"`; the script prints `{"text": "󰎞", "tooltip": "..."}`, or nothing to hide the icon.
3. In `style.css`, below the `@import` line: `#custom-NAME { padding: 0 10px; }`
4. Put `"custom/NAME"` in `modules-left` or `modules-right`, or in no list: it then shows under Hidden
   in `jos bar`, where the user can place it. If `config.jsonc` has no lists yet, they are the default
   ones and a list set here replaces its default, so first copy all three lines:
   `grep -E '^ *"modules-(left|center|right)"' /usr/share/just-os/waybar/config.jsonc`
   Keep `modules-center` as `["clock"]` only, and one `"custom/fill"` in each side list.
5. Check: `jos bar --once` must list the icon, label `custom`. "The bar config cannot be read" means a
   mistake in the file. In a long column it can be below the last row shown (`↓` in the column title).
6. Restart: `jos-bar; sleep 1; pgrep -x waybar`. No process: put both `.bak` files back with `cp`,
   run `jos-bar` again, then look at `journalctl --user -u jos-bar`.

To remove one: back up, delete its name from the lists, its definition and its `#custom-NAME` rules,
then check and restart as above. To only hide it, take the name out of the lists (or use `jos bar`).

## Useful facts

| Topic | Fact |
|---|---|
| Background | `jos-bg` (launcher: Background; `jos-bg next`). Own pictures in `~/.local/share/backgrounds`. Choice: symlink `~/.local/state/just-os/background`. |
| Theme | `jos-theme [light\|dark]`, no argument toggles (Super Ctrl T). Choice: symlink `~/.local/state/just-os/theme`; foot, bar, borders and GTK switch at once. |
| Lock and idle | hypridle: lock after 5 min, screen off at 5.5 min. `jos-idle` pauses or resumes it. Lock = `loginctl lock-session` (hyprlock). Suspend: `jos-sleep` locks first, `jos-wake` redraws after resume. |
| Snapshots | snapper takes one before and after every pacman run (last 5 pairs kept). Boot any of them from the Limine boot menu. The menu also has the LTS (long-term support) kernel. |
| Firewall | ufw, incoming blocked. `sudo ufw status numbered` to look. Open ports only for a reason, ask first. |
| Updates | `jos update` (read the news it shows first). Reboot when it says so. |
| Links | `BROWSER=jos-open` opens links detached from the terminal. |
| Default apps | Defaults in `/etc/xdg/mimeapps.list` (images imv, video and audio mpv, PDF browser, text nvim in foot, folders `fe.desktop` if installed else a terminal in the folder, archives `jos-extract`). Launcher: Default apps (`jos-default-apps`: kind, then app). It writes `~/.config/mimeapps.list` (wins), which can also be edited: `image/png=imv.desktop;`. Browser: `xdg-settings set default-web-browser NAME.desktop`. Extra .desktop files for these: `/usr/local/share/applications/jos-*.desktop`. |
| NVIDIA card | `install/35-nvidia.sh` installs `nvidia-open` (and `-lts`) at install when a card from 2018 or newer is present. Installed system: `jos update`, then `sudo sh ~/.local/share/just-os/install/35-nvidia.sh`, reboot. |
| Volume and brightness bar | The XF86 keys run `jos-osd volume up\|down\|mute`, `jos-osd mic mute`, `jos-osd brightness up\|down`: change the value (5 % steps), then show it as a mako notification (app name `jos-osd`, replaced each time, not kept in history). Mako: defaults `/usr/share/just-os/mako/config`, user file `~/.config/mako/config` (`include` line first; `makoctl reload` after editing). |
| Lid with a monitor | Lid closed while another monitor is connected: `monitors.lua` disables the laptop screen at every config load; the lid switch binding runs `hyprctl reload` (then `jos-nosleep --lid`). Opening the lid reloads and the screen comes back. |
| Screen stays on | `jos-idle` (coffee cup in the bar, launcher "Screen stays on"): runs hypridle with `hypridle-lock.conf` only, so no automatic lock or screen-off. Super+Ctrl+L and sleep still lock. It does not stop sleep on lid close (that is "Disable sleep"). |
| Disable sleep | `jos-nosleep [on\|off]` (launcher: "Disable sleep"): enables the user service `jos-nosleep.service`, which blocks sleep and the lid switch (`systemd-inhibit`), also after a restart; red bar icon `custom/nosleep`. Lid close then locks and turns the screen off (unless another screen is on). At 5 % on battery it shuts down cleanly. |
| Low battery | `jos-battery` (started by Hyprland) notifies at 20 % and, critical, at 10 % while discharging. It only warns, never suspends. |
| Low memory | `jos-memory` (started by Hyprland) shows an urgent notification when under 40 % of swap is free, and another when under 20 % of RAM and of swap is free (or under 8 % of RAM); it names the biggest Claude Code sessions (`/exit`, then `claude --resume` frees their memory). A click opens `jos-memory pick` (launcher: "Free memory"): what uses the most, biggest first, Enter closes one after a question. `jos-memory list` prints it. If memory pressure stays above 60 % for 30 s, systemd-oomd stops one app; hc terminals are picked last. |
| Night light | `jos-nightlight` (hyprsunset, 4000 K). Another warm temperature: a line `temperature=5000` (1000 to 5999) in `~/.config/just-os/nightlight`. |
| SSH agent | Arch's `ssh-agent.socket` runs for every user (`SSH_AUTH_SOCK` is set at login unless already set); keys are added on first use (`AddKeysToAgent yes` in `/etc/ssh/ssh_config.d/50-just-os.conf`; `~/.ssh/config` wins). |
| Install logs | `/var/log/jos-install.log` (the installer's full output). Others: `journalctl -b`, `journalctl --user -b`. |
| State | `~/.local/state/just-os/` holds choices and records; safe to read, do not edit by hand. |

## Apply a change

| Changed | Do |
|---|---|
| `user.lua` or other Hyprland file | `hyprctl reload`, then `hyprctl configerrors` (must be empty); also watch for the "error in your Hyprland config" notification |
| Bar config or style | `systemctl --user restart jos-bar` (or `jos-bar` if it is not running). The bar is the user service `jos-bar`: it comes back by itself when it stops; messages in `journalctl --user -u jos-bar` |
| foot | New terminals only |
| bash | `source ~/.bashrc` or a new shell |
| Idle or lock | Restart hypridle (`pkill -x hypridle; setsid hypridle >/dev/null 2>&1 &`); lock settings apply at the next lock |
| jos-home | Commit, ask before push, `jos sync` |

If Hyprland reports an error after your edit, undo the edit first, then investigate.

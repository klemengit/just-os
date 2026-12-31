#!/bin/sh
# Put the just-os files in place from this repo: defaults to /usr/share/just-os,
# scripts to /usr/local/bin, the few system files to /etc, and the user's
# starter files (home/) into the desktop user's home when they are missing.
# On an update it also installs packages that are new in the default lists and
# runs the install steps that changed (changed-steps.sh).
# The jos binary is installed by jos-install (from dist/ or built with Go).
set -eu
. "$(dirname "$0")/lib.sh"
src=$(cd "$(dirname "$0")/.." && pwd)
share=${JOS_SHARE:-/usr/share/just-os}
# an update, not an install: the files are there already (checked before the copies)
update=
[ ! -d "$share" ] || update=1

# Packages added to the defaults since the last update. After a failure the old
# list stays in place, so the next update tries again.
failed=
for l in packages packages-aur; do
    sh "$src/install/new-packages.sh" "$l" && continue
    failed="$failed ./$l"
    echo "Could not install the new packages in config/$l; the next update tries again (run jos update first)."
done

# Video drivers for this machine's graphics chips that it does not have yet.
# Each is offered once (/etc/just-os/gpu-packages), so one the user removed
# stays removed. Not during an install: pacstrap has put them in already.
if [ -d "$share" ]; then
    rec=/etc/just-os/gpu-packages
    new=
    for p in $(gpu_packages); do
        grep -qxF "$p" "$rec" 2>/dev/null && continue
        pacman -Qq "$p" >/dev/null 2>&1 || new="$new $p"
    done
    # shellcheck disable=SC2086
    if [ -z "$new" ] || pacman -S --needed --noconfirm $new; then
        mkdir -p "${rec%/*}"
        touch "$rec"
        gpu_packages | sort -u - "$rec" > "$rec.tmp" && mv "$rec.tmp" "$rec"
    else
        echo "Could not install the video drivers$new; the next update tries again (run jos update first)."
    fi
fi

# config/<app>/ -> /usr/share/just-os/<app>/ (dconf, initcpio and xdg go to /etc below, applications to /usr/local/share/applications, systemd to /etc/systemd/user)
(cd "$src/config" && find . -type f ! -path './dconf/*' ! -path './initcpio/*' ! -path './xdg/*' ! -path './applications/*' ! -path './systemd/*') |
    while read -r f; do
        case " $failed " in *" $f "*) continue ;; esac
        copy "$src/config/$f" "$share/${f#./}"
    done
(cd "$src" && find extras -type f) | while read -r f; do
    if [ -x "$src/$f" ]; then copy "$src/$f" "$share/$f" 755; else copy "$src/$f" "$share/$f"; fi
done
for f in "$src"/bin/*; do copy "$f" "/usr/local/bin/${f##*/}" 755; done

# bash for every user (lazy completion); Arch's file is kept once as .orig
[ -f /etc/bash.bashrc.orig ] || cp /etc/bash.bashrc /etc/bash.bashrc.orig
copy "$src/config/bash/system.bashrc" /etc/bash.bashrc

# SSH agent for every user: Arch's user unit ssh-agent.socket starts ssh-agent on
# first use (bash/profile sets SSH_AUTH_SOCK to it), and keys are added to it the
# first time they are used. ssh reads ~/.ssh/config before this drop-in, so the
# user's own setting wins.
if ! systemctl --global is-enabled -q ssh-agent.socket 2>/dev/null; then
    if systemctl --global enable ssh-agent.socket >/dev/null 2>&1; then
        echo "enabled ssh-agent.socket for all users"
    else
        echo "could not enable ssh-agent.socket" >&2
    fi
fi
put /etc/ssh/ssh_config.d/50-just-os.conf <<'CONF'
# just-os: add a key to the ssh agent the first time it is used (the passphrase is asked once)
AddKeysToAgent yes
CONF

# User services can start at boot, before any login shell adds ~/.local/bin to
# the PATH; without this they do not find the programs there.
# Power button (also a dock's): a short press opens the System menu (Hyprland
# binds XF86PowerOff), holding it powers off. Default was: off at once.
put /etc/systemd/logind.conf.d/50-just-os-power.conf <<'CONF' && pkill -HUP -x systemd-logind 2>/dev/null || true
# just-os: power button opens the System menu (Hyprland); hold to power off
[Login]
HandlePowerKey=ignore
HandlePowerKeyLongPress=poweroff
CONF

# Autologin on tty1 starts at once. getty's default (Type=idle) waits until
# every boot job is done, here up to 5 s for network-online.
put /etc/systemd/system/getty@tty1.service.d/50-just-os-noidle.conf <<'CONF'
# just-os: log in without waiting for the last boot jobs
[Service]
Type=simple
CONF

# Boot menu: 1 s instead of 3 s (a key press still stops it). Only the
# installer's old value is changed, never one the user set.
if [ -f /boot/limine.conf ] && grep -q '^timeout: 3$' /boot/limine.conf; then
    sed -i 's/^timeout: 3$/timeout: 1/' /boot/limine.conf
    echo "wrote /boot/limine.conf (timeout 1 s)"
fi

# A program that does not stop gets 10 s at shutdown, not 90 s.
for f in system user; do
    put /etc/systemd/$f.conf.d/50-just-os-timeout.conf <<'CONF'
# just-os: 10 s for a program to stop (default 90 s)
[Manager]
DefaultTimeoutStopSec=10s
CONF
done

# Environment of programs systemd starts. Without the session type, Chromium runs
# through XWayland there (blurry on scaled screens). Without the desktop name, a
# portal that a login service wakes before Hyprland ignores hyprland-portals.conf.
# Claude Code's scratch files go to the disk, not /tmp (RAM); 32-claude-tmp.sh cleans them.
put /etc/environment.d/50-just-os.conf <<'CONF'
PATH=$PATH:$HOME/.local/bin
XDG_SESSION_TYPE=wayland
XDG_CURRENT_DESKTOP=Hyprland
CLAUDE_CODE_TMPDIR=$HOME/.cache/claude-tmp
CONF

# Dark scheme as the system dconf default
out=$(copy "$src/config/dconf/profile-user" /etc/dconf/profile/user
      copy "$src/config/dconf/00-just-os" /etc/dconf/db/local.d/00-just-os)
if [ -n "$out" ]; then
    echo "$out"
    if command -v dconf >/dev/null; then dconf update; fi
fi

# User services that a just-os command switches on and off (jos-nosleep)
for f in "$src"/config/systemd/*.service; do copy "$f" "/etc/systemd/user/${f##*/}"; done

# Default apps (browser, images, video, PDF, text, folders, archives), and the
# few .desktop files they need that no package ships. /usr/local/share is the
# place for files that are not from a package.
copy "$src/config/xdg/mimeapps.list" /etc/xdg/mimeapps.list
apps=$(for f in "$src"/config/applications/*.desktop; do copy "$f" "/usr/local/share/applications/${f##*/}"; done)
if [ -n "$apps" ]; then
    echo "$apps"
    if command -v update-desktop-database >/dev/null; then update-desktop-database /usr/local/share/applications; fi
fi

# initramfs hook to boot read-only snapshots (config/initcpio/README)
copy "$src/config/initcpio/sd-btrfs-overlayfs" /etc/initcpio/install/sd-btrfs-overlayfs
copy "$src/config/initcpio/overlayfs-setup" /usr/lib/limine/overlayfs-setup 755
copy "$src/config/initcpio/overlayfs-setup.service" /etc/systemd/system/overlayfs-setup.service
copy "$src/config/initcpio/remount-fs-overlay.conf" /etc/systemd/system/systemd-remount-fs.service.d/just-os-overlay.conf

# Install steps that changed since they last ran here. Not during an install:
# jos-install runs them all itself.
[ -z "$update" ] || sh "$src/install/changed-steps.sh"

# Starter files for the user: only those not there yet, never overwritten.
user=$(desktop_user)
[ -n "$user" ] || exit 0
home=$(getent passwd "$user" | cut -d: -f6)
(cd "$src/home" && find . -type f) | while read -r f; do
    dest=$home/${f#./}
    [ -e "$dest" ] || [ -L "$dest" ] && continue
    runuser -u "$user" -- mkdir -p "$(dirname "$dest")"
    install -o "$user" -g "$(id -gn "$user")" -m 644 "$src/home/$f" "$dest"
    echo "wrote $dest"
done

# Claude Code skill: a link to the copy in /usr/share/just-os, so updates refresh it.
# Skipped when the user already has a skill of that name.
skills=$home/.claude/skills
if [ ! -e "$skills/just-os" ] && [ ! -L "$skills/just-os" ]; then
    runuser -u "$user" -- mkdir -p "$skills"
    runuser -u "$user" -- ln -s "$share/claude/skills/just-os" "$skills/just-os"
    echo "wrote $skills/just-os"
fi

# DNS through systemd-resolved on machines installed before it was a step
systemd-detect-virt -q --chroot || sh "$src/install/16-dns.sh"

# charge limit re-applied after sleep on machines installed before it was a step
systemd-detect-virt -q --chroot || sh "$src/install/75-charge-limit.sh"

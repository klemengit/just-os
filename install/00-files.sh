#!/bin/sh
# Put the just-os files in place from this repo: defaults to /usr/share/just-os,
# scripts to /usr/local/bin, the few system files to /etc, and the user's
# starter files (home/) into the desktop user's home when they are missing.
# The jos binary is installed by jos-install (from dist/ or built with Go).
set -eu
. "$(dirname "$0")/lib.sh"
src=$(cd "$(dirname "$0")/.." && pwd)
share=${JOS_SHARE:-/usr/share/just-os}

# config/<app>/ -> /usr/share/just-os/<app>/ (dconf and initcpio go to /etc below)
(cd "$src/config" && find . -type f ! -path './dconf/*' ! -path './initcpio/*') |
    while read -r f; do copy "$src/config/$f" "$share/${f#./}"; done
(cd "$src" && find extras -type f) | while read -r f; do
    if [ -x "$src/$f" ]; then copy "$src/$f" "$share/$f" 755; else copy "$src/$f" "$share/$f"; fi
done
for f in "$src"/bin/*; do copy "$f" "/usr/local/bin/${f##*/}" 755; done

# bash for every user (lazy completion); Arch's file is kept once as .orig
[ -f /etc/bash.bashrc.orig ] || cp /etc/bash.bashrc /etc/bash.bashrc.orig
copy "$src/config/bash/system.bashrc" /etc/bash.bashrc

# Dark scheme as the system dconf default
out=$(copy "$src/config/dconf/profile-user" /etc/dconf/profile/user
      copy "$src/config/dconf/00-just-os" /etc/dconf/db/local.d/00-just-os)
if [ -n "$out" ]; then
    echo "$out"
    if command -v dconf >/dev/null; then dconf update; fi
fi

# initramfs hook to boot read-only snapshots (config/initcpio/README)
copy "$src/config/initcpio/sd-btrfs-overlayfs" /etc/initcpio/install/sd-btrfs-overlayfs
copy "$src/config/initcpio/overlayfs-setup" /usr/lib/limine/overlayfs-setup 755
copy "$src/config/initcpio/overlayfs-setup.service" /etc/systemd/system/overlayfs-setup.service
copy "$src/config/initcpio/remount-fs-overlay.conf" /etc/systemd/system/systemd-remount-fs.service.d/just-os-overlay.conf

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

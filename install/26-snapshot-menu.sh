#!/bin/sh
# Snapshots in the Limine boot menu: installs the ready-made limine-snapper-sync
# package from dist/ (made by install/make-dist), adds the snapshot block to
# /boot/limine.conf and enables the service that keeps it up to date after
# every pacman run. Without the package in dist/ it only says how to add it later.
set -eu
. "$(dirname "$0")/lib.sh"
if ! pkg=$(dist_file limine-snapper-sync); then
    echo "26-snapshot-menu: no limine-snapper-sync package in dist/, so no snapshots in the boot menu."
    echo "  Later: run install/make-dist on a dev machine, copy the repo's dist/ next to this"
    echo "  script's install/ directory, then: sudo sh install/26-snapshot-menu.sh"
    exit 0
fi
conf=/boot/limine.conf
[ -f "$conf" ] || { echo "26-snapshot-menu: no $conf, nothing to add the menu to"; exit 0; }
# inotify-tools lets the service notice new snapshots; the other dependencies come from the repos
pacman -S --needed --noconfirm --asdeps inotify-tools
pacman -Qq limine-snapper-sync >/dev/null 2>&1 || pacman -U --noconfirm "$pkg"
# The package is not rebuilt by `jos update` (yay -Sua would need gradle and
# 9 GB RAM); it is updated by running make-dist and pacman -U.
grep -q '^IgnorePkg.*limine-snapper-sync' /etc/pacman.conf ||
    sed -i '/^\[options\]/a IgnorePkg = limine-snapper-sync' /etc/pacman.conf
put /etc/default/limine <<'CONF'
ESP_PATH=/boot
CONF
# a fresh install has no machine id until first boot; the menu block is tied to it
[ -s /etc/machine-id ] || systemd-machine-id-setup
if ! grep -q '^/+Arch Linux snapshots$' "$conf"; then
    cmdline=$(sed -n 's/^[[:space:]]*cmdline: //p' "$conf" | head -n 1)
    cat >> "$conf" <<CONF

# Snapshot menu, managed by limine-snapper-sync (it only edits this block).
/+Arch Linux snapshots
comment: machine-id=$(cat /etc/machine-id)

  //Linux
  protocol: linux
  kernel_path: boot():/vmlinuz-linux
  kernel_cmdline: $cmdline
  module_path: boot():/initramfs-linux.img

  //Snapshots
CONF
    echo "added the snapshot menu to $conf"
fi
systemctl enable --now limine-snapper-sync.service
# fill the menu now; the service does it after every pacman run
limine-snapper-sync || echo "26-snapshot-menu: first sync failed, the service retries after the next pacman run"

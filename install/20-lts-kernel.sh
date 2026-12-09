#!/bin/sh
# Backup kernel: linux-lts (long-term support, changes slowly) as a second
# boot menu entry, for when a new kernel breaks something. Copies the main
# "/Arch Linux" entry of /boot/limine.conf with the LTS kernel and initramfs.
set -eu
pacman -S --needed --noconfirm linux-lts
conf=/boot/limine.conf
[ -f "$conf" ] || { echo "20-lts-kernel: no $conf, add a boot entry by hand"; exit 0; }
grep -q '^/Arch Linux LTS$' "$conf" && exit 0
# limine-snapper-sync rewrites the file after each pacman run: wait until it is done
i=0
while [ $i -lt 60 ] && systemctl is-active -q limine-snapper-sync.service 2>/dev/null; do sleep 1; i=$((i+1)); done
sleep 2
cp "$conf" "$conf.bak-lts"
# the main entry: from "/Arch Linux" up to the next blank line
entry=$(awk '/^\/Arch Linux$/{on=1} on&&/^[[:space:]]*$/{exit} on' "$conf" |
    sed -e 's|^/Arch Linux$|/Arch Linux LTS|' -e 's|vmlinuz-linux$|vmlinuz-linux-lts|' \
        -e 's|initramfs-linux\.img$|initramfs-linux-lts.img|')
[ -n "$entry" ] || { echo "20-lts-kernel: no /Arch Linux entry in $conf"; exit 1; }
# insert it right after the main entry
awk -v e="$entry" '{print} /^\/Arch Linux$/{on=1} on&&/^[[:space:]]*$/{print e; print ""; on=0}' "$conf" > "$conf.new"
mv "$conf.new" "$conf"
echo "added /Arch Linux LTS to $conf"

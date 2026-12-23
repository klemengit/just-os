#!/bin/sh
# Boot screen: Plymouth with the just-os theme (config/plymouth), so the disk
# password is typed into a clean full-screen box instead of the text prompt.
# Adds the plymouth hook to the initramfs (after systemd, before sd-encrypt)
# and "splash" to every kernel command line in /boot/limine.conf (main, LTS
# and the snapshot entries). On a running machine: sudo sh install/27-boot-splash.sh
set -eu
. "$(dirname "$0")/lib.sh"
src=$(cd "$(dirname "$0")/.." && pwd)
pacman -S --needed --noconfirm plymouth

# pending stays on disk until the initramfs is rebuilt, so a run that failed or
# was interrupted rebuilds next time although the files already match
pending=/etc/just-os/boot-splash-rebuild
rebuild=
[ ! -f "$pending" ] || rebuild=1
mkdir -p "${pending%/*}"
touch "$pending"
theme=/usr/share/plymouth/themes/just-os
for f in just-os.plymouth just-os.script entry.png bullet.png; do
    out=$(copy "$src/config/plymouth/$f" "$theme/$f")
    [ -z "$out" ] || { echo "$out"; rebuild=1; }
done
out=$(printf '[Daemon]\nTheme=just-os\nShowDelay=0\n' | put /etc/plymouth/plymouthd.conf)
[ -z "$out" ] || { echo "$out"; rebuild=1; }

f=/etc/mkinitcpio.conf
if ! grep -Eq '^HOOKS=.*[( ]plymouth[ )]' "$f"; then
    sed -i -E '/^HOOKS=/ s/([( ])systemd([ )])/\1systemd plymouth\2/' "$f"
    grep -Eq '^HOOKS=.*[( ]plymouth[ )]' "$f" || { echo "27-boot-splash: no systemd hook in $f, add plymouth by hand"; exit 1; }
    echo "wrote $f"
    rebuild=1
fi
[ -z "$rebuild" ] || mkinitcpio -P
rm -f "$pending"

conf=/boot/limine.conf
[ -f "$conf" ] || { echo "27-boot-splash: no $conf, add splash to the kernel command line by hand"; exit 0; }
if grep -Eq '^[[:space:]]*(kernel_)?cmdline:' "$conf" &&
    grep -E '^[[:space:]]*(kernel_)?cmdline:' "$conf" | grep -Eqv '[[:space:]]splash([[:space:]]|$)'; then
    # limine-snapper-sync rewrites the file after each pacman run: wait until it is done
    i=0
    while [ $i -lt 60 ] && systemctl is-active -q limine-snapper-sync.service 2>/dev/null; do sleep 1; i=$((i+1)); done
    cp "$conf" "$conf.bak-splash"
    sed -i -E '/^[[:space:]]*(kernel_)?cmdline:/ { /[[:space:]]splash([[:space:]]|$)/! s/$/ splash/ }' "$conf"
    echo "added splash to the kernel command lines in $conf"
fi

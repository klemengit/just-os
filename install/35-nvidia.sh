#!/bin/sh
# NVIDIA graphics: NVIDIA's own driver (open kernel modules) instead of nouveau,
# only on a machine that has such a card. Cards from 2018 on (Turing: GTX 16,
# RTX, T500 and newer) work with it; older ones keep nouveau.
# The package blocks nouveau, rebuilds the initramfs and keeps the video memory
# over sleep by itself. Safe to run again; on an installed system: jos update,
# then sudo sh install/35-nvidia.sh, then reboot.
set -eu
. "$(dirname "$0")/lib.sh"
pci=${JOS_PCI:-/sys/bus/pci/devices}
etc=${JOS_ETC:-/etc}

new='' old='' second=''
for d in "$pci"/*; do
    [ "$(cat "$d/vendor" 2>/dev/null)" = 0x10de ] || continue
    class=$(cat "$d/class")
    case $class in 0x03*) ;; *) continue ;; esac
    if [ $(($(cat "$d/device"))) -ge $((0x1e00)) ]; then
        new=1
        # "3D controller": a second chip with no screen outputs, as in many laptops
        case $class in 0x0302*) second=1 ;; esac
    else
        old=1
    fi
done
if [ -z "$new" ]; then
    [ -z "$old" ] || echo "35-nvidia: this NVIDIA card is too old for the current driver; it keeps nouveau"
    exit 0
fi
[ -z "$old" ] || { echo "35-nvidia: an old NVIDIA card next to a new one; not changing the driver"; exit 0; }

# The modules are built for one exact kernel version: the installed kernels must
# be the ones of the package list.
pkgs=
for k in linux linux-lts; do
    have=$(pacman -Q "$k" 2>/dev/null) || continue
    [ "$have" = "$(pacman -Sp --print-format '%n %v' "$k" | tail -n 1)" ] ||
        { echo "35-nvidia: $k is not up to date; run jos update first, then this again" >&2; exit 0; }
    case $k in linux) pkgs="$pkgs nvidia-open" ;; *) pkgs="$pkgs nvidia-open-lts" ;; esac
done
[ -n "$pkgs" ] || { echo "35-nvidia: no linux or linux-lts kernel" >&2; exit 1; }

# Written before the packages, so their initramfs rebuild includes it.
if [ -n "$second" ]; then
    put "$etc/modprobe.d/50-just-os-nvidia.conf" <<'CONF'
# just-os: switch the second graphics chip off while nothing uses it
options nvidia NVreg_DynamicPowerManagement=0x02
CONF
    put "$etc/udev/rules.d/80-just-os-nvidia.rules" <<'CONF'
# just-os: let the second graphics chip sleep while nothing uses it
ACTION=="add|bind", SUBSYSTEM=="pci", ATTR{vendor}=="0x10de", ATTR{class}=="0x03[0-9]*", TEST=="power/control", ATTR{power/control}="auto"
CONF
fi

# (the names are in a variable, so the live USB does not carry 350 MB for everyone;
# the offline ISO does carry them: it has to serve every machine)
# jos-offline-packages: nvidia-open nvidia-open-lts
# shellcheck disable=SC2086
if ! pacman -S --needed --noconfirm $pkgs; then
    # the machine works with nouveau too, so this does not stop an install
    echo "35-nvidia: could not install the driver; run this step again later (online: jos update, then sudo sh install/35-nvidia.sh)" >&2
    exit 0
fi
echo "35-nvidia: driver installed ($(echo $pkgs)); it is used after a reboot"

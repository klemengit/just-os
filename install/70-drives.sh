#!/bin/sh
# USB drives: tell the bar when a drive is plugged in or removed, so its drive
# icon (jos drives --status, signal 12) appears and disappears at once.
set -eu
. "$(dirname "$0")/lib.sh"

put /etc/udev/rules.d/90-just-os-drives.rules <<'CONF'
# just-os: refresh the bar's drive icon
ACTION=="add|remove|change", SUBSYSTEM=="block", ENV{DEVTYPE}=="disk", RUN+="/usr/bin/pkill -RTMIN+12 -x waybar"
CONF
# no udev to reload inside the installer's chroot
systemd-detect-virt -qr || udevadm control --reload

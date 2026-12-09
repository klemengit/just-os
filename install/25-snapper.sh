#!/bin/sh
# Snapshots of / with snapper: snap-pac takes one before and after every pacman
# run; the last 5 pairs are kept (snapper-cleanup.timer), no timed snapshots.
# Needs / on btrfs with the @snapshots subvolume mounted at /.snapshots
# (as jos-install sets it up).
set -eu
. "$(dirname "$0")/lib.sh"
if [ "$(findmnt -no FSTYPE /)" != btrfs ] || ! mountpoint -q /.snapshots; then
    echo "25-snapper: / is not btrfs with /.snapshots mounted, no snapshots set up"
    exit 0
fi
# The config file as `snapper create-config` writes it, without the nested
# .snapshots subvolume it would make (the @snapshots subvolume is used instead).
put /etc/snapper/configs/root <<'CONF'
SUBVOLUME="/"
FSTYPE="btrfs"
NUMBER_CLEANUP="yes"
NUMBER_MIN_AGE="0"
NUMBER_LIMIT="5"
NUMBER_LIMIT_IMPORTANT="5"
TIMELINE_CREATE="no"
CONF
if ! grep -q '^SNAPPER_CONFIGS="root"$' /etc/conf.d/snapper; then
    sed -i 's/^SNAPPER_CONFIGS=.*/SNAPPER_CONFIGS="root"/' /etc/conf.d/snapper
    echo "wrote /etc/conf.d/snapper"
fi
chmod 750 /.snapshots
systemctl enable --now snapper-cleanup.timer

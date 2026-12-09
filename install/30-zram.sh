#!/bin/sh
# Compressed swap in RAM (zram): under memory pressure the machine slows down
# instead of freezing, and systemd-oomd (31-oomd.sh) gets time to act.
set -eu
. "$(dirname "$0")/lib.sh"

put /etc/systemd/zram-generator.conf <<'CONF'
# just-os: zram swap of half the RAM, at most 8 GiB.
[zram0]
zram-size = min(ram / 2, 8192)
compression-algorithm = zstd
# Free swapped pages at runtime, without the slow discard of the whole device at boot.
options = discard=pages
CONF

put /etc/sysctl.d/90-just-os-zram.conf <<'CONF'
# just-os: zram is cheap to swap to, so swap early and read one page at a time (Arch wiki, zram).
vm.swappiness = 180
vm.page-cluster = 0
CONF
sysctl -q -p /etc/sysctl.d/90-just-os-zram.conf

systemctl daemon-reload
# Start it now if no zram swap runs yet; a changed size applies at the next boot.
grep -q '^/dev/zram0 ' /proc/swaps || systemctl start dev-zram0.swap

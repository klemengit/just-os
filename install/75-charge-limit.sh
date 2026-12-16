#!/bin/sh
# Battery charge limit: let group wheel set it (jos power) without sudo, and
# put the saved limit back at boot, whenever the battery appears and after sleep.
set -eu
. "$(dirname "$0")/lib.sh"

# udev runs this as root with the battery's DEVPATH
put /usr/local/lib/just-os/charge-limit-apply <<'CONF'
#!/bin/sh
# charge-limit-apply DEVPATH [force]: wheel may write the thresholds; re-apply the saved limit
# (force: write the end threshold even when sysfs already shows it; after sleep the EC may have forgotten it)
d=/sys$1
for f in "$d"/charge_control_*_threshold; do
	[ -e "$f" ] || continue
	chgrp wheel "$f"
	chmod 664 "$f"
done
[ -f "$d/charge_control_end_threshold" ] || exit 0
end=$(cat /etc/just-os/charge-limit 2>/dev/null) || exit 0
case $end in '' | *[!0-9]*) exit 0 ;; esac
[ "$end" -ge 20 ] && [ "$end" -le 100 ] || exit 0
# ThinkPad: start must stay below end, so lower start first (end-5, or less)
s=$d/charge_control_start_threshold
if [ -f "$s" ]; then
	cur=$(cat "$s")
	new=$((end - 5))
	[ "$new" -ge 0 ] || new=0
	[ "$cur" -lt "$new" ] && new=$cur
	[ "$new" = "$cur" ] || echo "$new" > "$s"
fi
[ "${2:-}" = force ] || [ "$(cat "$d/charge_control_end_threshold")" != "$end" ] || exit 0
echo "$end" > "$d/charge_control_end_threshold"
CONF
chmod 755 /usr/local/lib/just-os/charge-limit-apply

put /etc/udev/rules.d/90-just-os-charge-limit.rules <<'CONF'
# just-os: wheel can write the charge limit; the saved one is re-applied
ACTION=="add|change", SUBSYSTEM=="power_supply", KERNEL=="BAT*", RUN+="/usr/local/lib/just-os/charge-limit-apply %p"
CONF

# the firmware forgets the limit in sleep: put it back after every resume
# (suspend, hibernate, hybrid); never fails the resume
put /usr/lib/systemd/system-sleep/just-os-charge-limit <<'CONF'
#!/bin/sh
# systemd-sleep hook: after resume re-apply the saved charge limit to each battery
[ "$1" = post ] || exit 0
for b in /sys/class/power_supply/BAT*; do
	[ -f "$b/charge_control_end_threshold" ] || continue
	/usr/local/lib/just-os/charge-limit-apply "${b#/sys}" force || true
done
exit 0
CONF
chmod 755 /usr/lib/systemd/system-sleep/just-os-charge-limit

# the saved limit: one number, writable by wheel; starts as the current limit
if [ ! -f /etc/just-os/charge-limit ]; then
	cur=$(cat /sys/class/power_supply/BAT*/charge_control_end_threshold 2>/dev/null | head -n 1 || true)
	mkdir -p /etc/just-os
	echo "${cur:-100}" > /etc/just-os/charge-limit
	echo "wrote /etc/just-os/charge-limit"
fi
chgrp wheel /etc/just-os/charge-limit
chmod 664 /etc/just-os/charge-limit

# no udev to reload inside the installer's chroot
systemd-detect-virt -qr || { udevadm control --reload; udevadm trigger -s power_supply; }

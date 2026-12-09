#!/bin/sh
# System services and small system settings, as on the X1: network, Bluetooth,
# power profiles, clock sync; Wi-Fi power saving off (it made Wi-Fi replies
# slow, up to 360 ms); 10 wrong passwords lock sudo for 2 min (Arch: 3 for 10 min);
# the keyboard layout for Hyprland (XKBLAYOUT in /etc/vconsole.conf) when only
# the console keymap is set.
set -eu
. "$(dirname "$0")/lib.sh"

put /etc/NetworkManager/conf.d/wifi-powersave-off.conf <<'CONF'
# just-os: Wi-Fi power saving off (slow replies, slow wake)
[connection]
wifi.powersave = 2
CONF

f=/etc/security/faillock.conf
if ! grep -q '^deny = 10$' "$f" || ! grep -q '^unlock_time = 120$' "$f"; then
    sed -i -e 's/^#* *deny = .*/deny = 10/' -e 's/^#* *unlock_time = .*/unlock_time = 120/' "$f"
    echo "wrote $f"
fi

# Hyprland reads XKBLAYOUT; take it from the console keymap (systemd's table)
f=/etc/vconsole.conf
if [ -f "$f" ] && ! grep -q '^XKBLAYOUT=' "$f"; then
    km=$(sed -n 's/^KEYMAP=//p' "$f" | tr -d '"')
    xl=$(awk -v k="$km" '$1 == k {print $2; exit}' /usr/share/systemd/kbd-model-map 2>/dev/null || true)
    if [ -n "$xl" ]; then
        echo "XKBLAYOUT=$xl" >> "$f"
        echo "wrote $f"
    fi
fi

systemctl enable --now NetworkManager.service bluetooth.service \
    power-profiles-daemon.service systemd-timesyncd.service

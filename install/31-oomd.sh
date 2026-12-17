#!/bin/sh
# systemd-oomd: when memory runs out, stop the app that uses it instead of
# letting the whole machine freeze.
#
# Only app.slice of the user manager is a kill candidate. Apps started from the
# launcher and the app keys run there in their own scope (jos-run). Hyprland
# itself runs in the login session (session-N.scope), so it is never picked.
set -eu
. "$(dirname "$0")/lib.sh"

put /etc/systemd/user/app.slice.d/10-just-os-oomd.conf <<'CONF'
# just-os: systemd-oomd may kill one app scope under memory pressure
# (default limit 60 % for 30 s). Not for full swap: zram fills up while the
# machine still runs well, and jos-memory warns before it gets bad.
[Slice]
ManagedOOMMemoryPressure=kill
CONF

# All hc terminals live in one service, so killing it closes every session:
# only when nothing else is left to pick.
put /etc/systemd/user/hc-hold-.service.d/10-just-os-oomd.conf <<'CONF'
[Service]
ManagedOOMPreference=avoid
CONF

systemctl enable --now systemd-oomd.service
# Running user managers read the drop-in now (no-op during a fresh install).
for u in $(loginctl list-users --no-legend 2>/dev/null | awk '{ print $2 }'); do
    systemctl --user -M "$u@" daemon-reload 2>/dev/null || true
done

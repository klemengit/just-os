#!/bin/sh
# Firewall (ufw): nothing comes in, everything may go out. Rules added by
# earlier steps (60-printing.sh: mDNS) stay. Last step, so that in the
# installer's chroot those rules are only written, not loaded.
set -eu
grep -q '^ENABLED=yes' /etc/ufw/ufw.conf || {
    sed -i 's/^ENABLED=.*/ENABLED=yes/' /etc/ufw/ufw.conf
    echo "wrote /etc/ufw/ufw.conf"
}
systemctl enable ufw.service
# On a running system load the rules now (skipped in a chroot).
if ! systemd-detect-virt -qr && ! ufw status | grep -q '^Status: active'; then
    ufw --force enable >/dev/null
    echo "ufw enabled"
fi

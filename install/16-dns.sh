#!/bin/sh
# DNS through systemd-resolved (part of systemd, nothing to install).
# With a plain /etc/resolv.conf every program that sets DNS (NetworkManager,
# Tailscale, a VPN) overwrites the others: after a network change
# NetworkManager wins, Tailscale names resolve to public addresses and the
# tailnet services become unreachable. systemd-resolved keeps each one's DNS
# on its own link and asks the right one for each name.
#
# In the installer's chroot only the service is enabled; jos-install makes the
# resolv.conf link from outside, because arch-chroot mounts its own file there.
# On a running system (00-files.sh runs this on every update) it makes the link
# and restarts NetworkManager and tailscaled, which then hand their DNS to
# systemd-resolved; the network is gone for a few seconds.
set -eu

if systemd-detect-virt -q --chroot; then
    systemctl enable systemd-resolved.service
    exit 0
fi

systemctl is-enabled -q systemd-resolved.service || systemctl enable --now systemd-resolved.service
stub=/run/systemd/resolve/stub-resolv.conf
[ "$(readlink /etc/resolv.conf || true)" = "$stub" ] && exit 0

ln -sf "$stub" /etc/resolv.conf
echo "wrote /etc/resolv.conf (link to systemd-resolved)"
if systemctl is-active -q NetworkManager.service; then
    systemctl restart NetworkManager.service
    nm-online -q -t 30 || true
fi
systemctl is-active -q tailscaled.service && systemctl restart tailscaled.service
exit 0

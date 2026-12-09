#!/bin/bash
# Undo setup/20-firewall.sh.
set -e
command -v ufw >/dev/null || exit 0
for net in 192.168.0.0/16 10.0.0.0/8 172.16.0.0/12; do
    sudo ufw delete allow from "$net" to any port 22 proto tcp || true
done
sudo ufw delete allow in on tailscale0 to any port 22 proto tcp || true

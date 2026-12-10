#!/bin/bash
# Port 22 from private networks and Tailscale only (ufw skips rules that exist).
set -e
command -v ufw >/dev/null || { echo "ssh: ufw is not installed, port 22 not opened"; exit 0; }
for net in 192.168.0.0/16 10.0.0.0/8 172.16.0.0/12; do
    sudo ufw allow from "$net" to any port 22 proto tcp comment 'jos ssh'
done
sudo ufw allow in on tailscale0 to any port 22 proto tcp comment 'jos ssh'
echo "ssh: to log in with a key, run on the other machine: ssh-copy-id $USER@$(uname -n)"

#!/bin/bash
# Undo setup/10-firewall.sh: close port 53317.
set -e
command -v ufw >/dev/null || exit 0
sudo ufw delete allow 53317/tcp || true
sudo ufw delete allow 53317/udp || true

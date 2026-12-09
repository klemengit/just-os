#!/bin/bash
# Open LocalSend's port in ufw (the same rule Omarchy adds).
set -e
command -v ufw >/dev/null || { echo "localsend: ufw is not installed, port 53317 not opened"; exit 0; }
sudo ufw allow 53317/tcp comment localsend
sudo ufw allow 53317/udp comment localsend

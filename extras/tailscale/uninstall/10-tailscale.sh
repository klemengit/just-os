#!/bin/bash
# Stop and disable the tailscale daemon. This does not log out of the tailnet
# (the machine stays registered there; remove it in the admin console).
set -e
if systemctl is-enabled --quiet tailscaled 2>/dev/null || systemctl is-active --quiet tailscaled; then
    sudo systemctl disable --now tailscaled
fi

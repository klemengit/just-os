#!/bin/bash
# Enable the tailscale daemon. Sign-in stays manual.
set -e
systemctl is-enabled --quiet tailscaled || sudo systemctl enable --now tailscaled
echo "tailscale: sign in once with: sudo tailscale up"

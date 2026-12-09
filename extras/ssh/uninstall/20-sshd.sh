#!/bin/bash
# Undo setup/10-sshd.sh.
sudo systemctl disable --now sshd.service sshd.socket 2>/dev/null || true
sudo rm -f /etc/ssh/sshd_config.d/10-just-os.conf
exit 0

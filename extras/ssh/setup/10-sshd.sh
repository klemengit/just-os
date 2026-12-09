#!/bin/bash
# Light hardening drop-in, then start sshd.
set -e
sudo install -d /etc/ssh/sshd_config.d
printf '# just-os ssh extra\nPermitRootLogin no\n' | sudo tee /etc/ssh/sshd_config.d/10-just-os.conf >/dev/null
sudo sshd -t
sudo systemctl enable sshd.service
sudo systemctl restart sshd.service

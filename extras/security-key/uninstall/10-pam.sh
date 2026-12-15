#!/bin/bash
# Take out exactly what setup/ added. The registered keys stay in
# ~/.config/Yubico/u2f_keys (delete the file to forget them).
set -e
sudo jos-pam-auth remove security-key sudo
sudo jos-pam-auth remove security-key polkit-1
exit 0

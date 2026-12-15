#!/bin/bash
# Security key for sudo and polkit (PAM). Only "sufficient" lines are added: the
# password keeps working. The lock screen is left alone (see README).
set -e
line='auth sufficient pam_u2f.so cue'
sudo jos-pam-auth add security-key sudo "$line"
sudo jos-pam-auth add security-key polkit-1 "$line"
echo "security-key: now register a key: launcher > Register security key"

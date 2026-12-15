#!/bin/bash
# Fingerprint for sudo and polkit (PAM), and for the lock screen (hyprlock's own
# setting). Only "sufficient" lines are added: the password keeps working.
set -e
line='auth sufficient pam_fprintd.so max-tries=1 timeout=10'
sudo jos-pam-auth add fingerprint sudo "$line"
sudo jos-pam-auth add fingerprint polkit-1 "$line"

# Lock screen: a marked block below the "source" line of the user's hyprlock.conf.
conf=${XDG_CONFIG_HOME:-$HOME/.config}/hypr/hyprlock.conf
if [ ! -e "$conf" ]; then
    echo "fingerprint: no $conf; to use the finger on the lock screen add: auth { fingerprint { enabled = true } }"
elif ! grep -q '# just-os:fingerprint' "$conf"; then
    real=$(readlink -f "$conf")
    tmp=$(mktemp "$real.XXXXXX")
    { cat "$real"; printf '\n# just-os:fingerprint (removed with the extra)\nauth {\n    fingerprint {\n        enabled = true\n    }\n}\n# end just-os:fingerprint\n'; } > "$tmp"
    chmod --reference="$real" "$tmp"
    mv "$tmp" "$real"
    echo "fingerprint: lock screen setting added to $real"
fi
echo "fingerprint: now enrol a finger: launcher > Enroll fingerprint"

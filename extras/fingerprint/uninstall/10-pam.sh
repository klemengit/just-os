#!/bin/bash
# Take out exactly what setup/ added. Enrolled prints stay (fprintd-delete $USER).
set -e
sudo jos-pam-auth remove fingerprint sudo
sudo jos-pam-auth remove fingerprint polkit-1
conf=${XDG_CONFIG_HOME:-$HOME/.config}/hypr/hyprlock.conf
if [ -e "$conf" ] && grep -q '# just-os:fingerprint' "$conf"; then
    real=$(readlink -f "$conf")
    tmp=$(mktemp "$real.XXXXXX")
    # the blank line setup put in front of the block goes too
    awk '/# just-os:fingerprint \(/ { skip = 1 } !skip { if (blank) print ""; blank = 0; if ($0 == "") blank = 1; else print }
         /# end just-os:fingerprint/ { skip = 0 }' "$real" > "$tmp"
    chmod --reference="$real" "$tmp"
    mv "$tmp" "$real"
fi
exit 0

#!/bin/sh
# Claude Code's scratch files go to ~/.cache/claude-tmp (CLAUDE_CODE_TMPDIR, set
# in 00-files.sh and bash/shell), not /tmp: /tmp lives in RAM, and old downloads,
# renders and test files there filled the swap. Files untouched for 7 days are
# removed by the daily systemd-tmpfiles-clean.timer.
set -eu
. "$(dirname "$0")/lib.sh"
user=$(desktop_user)
[ -n "$user" ] || { echo "32-claude-tmp: no desktop user (set JOS_USER)"; exit 1; }
home=$(getent passwd "$user" | cut -d: -f6)
[ -n "$home" ] || home=/home/$user
# owned by the user: tmpfiles would make a missing parent as root
[ -d "$home/.cache" ] || install -d -o "$user" -g "$user" "$home/.cache"
put /etc/tmpfiles.d/just-os-claude-tmp.conf <<CONF
# just-os: Claude Code scratch files, removed after 7 days unused
d $home/.cache/claude-tmp 0700 $user $user 7d
CONF
systemd-tmpfiles --create /etc/tmpfiles.d/just-os-claude-tmp.conf

#!/bin/sh
# Install Claude Code with Anthropic's own installer, as the desktop user: it
# puts a link at ~/.local/bin/claude, and Claude Code then updates itself. Skipped
# when the user already has ~/.local/bin/claude or the claude-code package. With
# JOS_OFFLINE=1 (no network) nothing is downloaded. A failed download never
# stops the install; the line printed says how to do it later.
set -eu
. "$(dirname "$0")/lib.sh"
user=$(desktop_user)
[ -n "$user" ] || { echo "12-claude-code: no desktop user (set JOS_USER)"; exit 1; }
home=$(getent passwd "$user" | cut -d: -f6)
[ -n "$home" ] || home=/home/$user
later="Later, online, as your user: curl -fsSL https://claude.ai/install.sh | bash"
[ ! -e "$home/.local/bin/claude" ] || exit 0
! pacman -Qq claude-code >/dev/null 2>&1 || exit 0
if [ -n "${JOS_OFFLINE:-}" ]; then
    echo "12-claude-code: no network, Claude Code is not installed. $later"
    exit 0
fi
dir=$(mktemp -d)
trap 'rm -rf "$dir"' EXIT
chown "$user" "$dir"
if ! sudo -u "$user" curl -fsSL -o "$dir/install.sh" https://claude.ai/install.sh; then
    echo "12-claude-code: download failed, Claude Code is not installed. $later"
    exit 0
fi
# a login environment for the user; SUDO_* cleared, the installer refuses to run under sudo
if ! sudo -u "$user" env -u SUDO_USER -u SUDO_UID -u SUDO_GID -u SUDO_COMMAND \
        HOME="$home" USER="$user" LOGNAME="$user" PATH="$home/.local/bin:/usr/local/bin:/usr/bin" \
        bash "$dir/install.sh"; then
    echo "12-claude-code: the installer failed, Claude Code is not installed. $later"
fi
exit 0

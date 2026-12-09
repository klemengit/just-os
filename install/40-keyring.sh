#!/bin/sh
# Keyring (gnome-keyring): one place for app secrets (browser passwords, tokens).
#
# Login is automatic (tty1 autologin after the LUKS password), so PAM never sees
# a password that could unlock a keyring. As in Omarchy, the default keyring has
# no password: it is open whenever the user is logged in, and the disk itself
# is encrypted.
set -eu
. "$(dirname "$0")/lib.sh"

# Chromium-based browsers ask for the key through the Secret portal.
put /etc/xdg/xdg-desktop-portal/hyprland-portals.conf <<'CONF'
# just-os: as /usr/share/xdg-desktop-portal/hyprland-portals.conf, plus the keyring.
[preferred]
default=hyprland;gtk
org.freedesktop.impl.portal.Secret=gnome-keyring
CONF

user=$(desktop_user)
if [ -z "$user" ]; then
    echo "40-keyring: no user (set JOS_USER), default keyring not created" >&2
    exit 0
fi
home=$(getent passwd "$user" | cut -d: -f6)
# Written as the user; an existing default keyring is left alone.
runuser -u "$user" -- env HOME="$home" sh -eu -c '
    dir=$HOME/.local/share/keyrings
    [ -e "$dir/default" ] && exit 0
    mkdir -p "$dir"
    chmod 700 "$dir"
    if [ ! -e "$dir/Default_keyring.keyring" ]; then
        printf "[keyring]\ndisplay-name=Default keyring\nctime=%s\nmtime=0\nlock-on-idle=false\nlock-after=false\n" \
            "$(date +%s)" > "$dir/Default_keyring.keyring"
        chmod 600 "$dir/Default_keyring.keyring"
    fi
    echo Default_keyring > "$dir/default"
    echo "wrote $dir/Default_keyring.keyring"
'

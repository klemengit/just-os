#!/bin/sh
# new-packages.sh LIST: install the default packages added to just-os since
# the last update. LIST is packages or packages-aur. Run by 00-files.sh before
# it replaces /usr/share/just-os/LIST: what the repo's list has and that one
# does not is new. Defaults the user removed are in both, so they stay removed.
# Does nothing during an install (no list there yet; steps 10 and 11 do it).
set -eu
here=$(cd "$(dirname "$0")" && pwd)
old=${JOS_SHARE:-/usr/share/just-os}/$1
[ -f "$old" ] || exit 0
new=
for p in $(sed 's/#.*//' "$here/../config/$1"); do
    sed 's/#.*//' "$old" | tr -s ' \t' '\n' | grep -qxF -e "$p" && continue
    pacman -Qq "$p" >/dev/null 2>&1 || new="$new $p"
done
[ -n "$new" ] || exit 0
echo "New default packages:$new"
case $1 in
packages) pacman -S --needed --noconfirm $new ;;
packages-aur) sh "$here/11-aur.sh" $new ;;
esac

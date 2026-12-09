#!/bin/sh
# Download packages straight from Arch: its own worldwide mirrors (CDNs),
# no delayed or third-party mirror. The old list stays as mirrorlist.bak.
set -eu
. "$(dirname "$0")/lib.sh"
f=/etc/pacman.d/mirrorlist
[ -f "$f.bak" ] || cp "$f" "$f.bak"
put "$f" <<'LIST'
# just-os: Arch Linux's own worldwide mirrors (install/05-mirrors.sh).
Server = https://geo.mirror.pkgbuild.com/$repo/os/$arch
Server = https://fastly.mirror.pkgbuild.com/$repo/os/$arch
Server = https://mirror.rackspace.com/archlinux/$repo/os/$arch
LIST

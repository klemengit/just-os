#!/bin/sh
# Install the just-os packages from the official repos (installed ones are skipped).
set -eu
list=${JOS_SHARE:-/usr/share/just-os}/packages
grep -v -e '^[[:space:]]*#' -e '^[[:space:]]*$' "$list" | pacman -S --needed --noconfirm -

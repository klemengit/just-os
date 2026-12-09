#!/bin/bash
# Undo setup/10-gpconnect.sh: remove the link in ~/.local/bin and the checkout.
# A checkout with local changes is left alone.
set -e
src="$HOME/.local/share/gpconnect"
link="$HOME/.local/bin/gpconnect"
[ "$(readlink "$link" 2>/dev/null)" = "$src/bin/gpconnect" ] && rm -f "$link"
if [ -d "$src/.git" ]; then
    if [ -z "$(git -C "$src" status --porcelain)" ]; then
        rm -rf "$src"
    else
        echo "gpconnect: $src has local changes, left in place"
    fi
fi

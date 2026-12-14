#!/bin/bash
# Undo setup/10-gpconnect.sh: remove the link in ~/.local/bin and the checkout
# (gpconnect-src). A checkout with local changes is left alone. gpconnect's data
# folder ~/.local/share/gpconnect (login cookies) is never removed; an old
# checkout there (before the update script moved it) is left in place too.
set -e
old="$HOME/.local/share/gpconnect"
src="$HOME/.local/share/gpconnect-src"
link="$HOME/.local/bin/gpconnect"
case "$(readlink "$link" 2>/dev/null)" in
"$src/bin/gpconnect" | "$old/bin/gpconnect") rm -f "$link" ;;
esac
if [ -d "$src/.git" ]; then
    if [ -z "$(git -C "$src" status --porcelain)" ]; then
        rm -rf "$src"
    else
        echo "gpconnect: $src has local changes, left in place"
    fi
fi
if [ -d "$old/.git" ]; then
    echo "gpconnect: $old is an old checkout (it may hold login data), left in place"
fi

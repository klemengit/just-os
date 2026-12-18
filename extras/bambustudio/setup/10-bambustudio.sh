#!/bin/bash
# Make Bambu Studio usable: the package installs /opt/bambustudio-bin root-only,
# and the app runs on X11 (XWayland), so the menu entry starts it through
# jos-x11-scale to get a sharp picture on scaled monitors. Safe to run again.
set -e
opt=/opt/bambustudio-bin
if [ -d "$opt" ] && [ -n "$(find "$opt" -type d ! -perm -o=rx -print -quit)" ]; then
    sudo chmod -R a+rX "$opt"
fi

src=/usr/share/applications/BambuStudio.desktop
dst=$HOME/.local/share/applications/BambuStudio.desktop
marker='# written by the just-os extra bambustudio'
[ -f "$src" ] || exit 0
if [ -e "$dst" ] && ! grep -qxF "$marker" "$dst"; then
    echo "bambustudio: $dst is not ours, left as it is"
    exit 0
fi
mkdir -p "$(dirname "$dst")"
{
    echo "$marker"
    sed -E 's|^Exec=[^ ]*bambu-studio|Exec=jos-x11-scale /usr/bin/bambu-studio|' "$src"
} > "$dst"

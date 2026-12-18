#!/bin/bash
# Undo setup/: remove our menu entry. One you wrote yourself is left alone.
dst=$HOME/.local/share/applications/BambuStudio.desktop
grep -qxF '# written by the just-os extra bambustudio' "$dst" 2>/dev/null && rm -f "$dst"
exit 0

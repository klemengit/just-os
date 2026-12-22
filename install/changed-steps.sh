#!/bin/sh
# changed-steps.sh [record]: run the install steps whose script changed since it
# last ran on this machine (00-files.sh does this on every update), and record
# each one that succeeds. With "record" nothing runs: every step is recorded as
# done (jos-install, at the end of a fresh install). The records are sha256 sums
# in /etc/just-os/steps (JOS_STEPS replaces it).
set -eu
here=$(cd "$(dirname "$0")" && pwd)
state=${JOS_STEPS:-/etc/just-os/steps}
mkdir -p "$state"
for s in "$here"/[0-9][0-9]-*.sh; do
    name=${s##*/}
    case $name in
    00-files.sh) continue ;;                  # the caller
    10-packages.sh | 11-aur.sh) continue ;;   # would bring back removed defaults (new-packages.sh)
    12-claude-code.sh) continue ;;            # a download; would bring back a removed Claude Code
    esac
    sum=$(sha256sum < "$s")
    if [ "${1:-}" != record ]; then
        [ "$(cat "$state/$name.sha256" 2>/dev/null)" != "$sum" ] || continue
        echo "install step changed: $name, running it"
        if ! sh "$s"; then
            echo "Warning: install step $name failed; the next update tries it again." >&2
            continue
        fi
    fi
    echo "$sum" > "$state/$name.sha256"
done

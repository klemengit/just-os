#!/bin/bash
# Runs on every sync; silent and quick when there is nothing to do.
# Older setups cloned gpconnect into ~/.local/share/gpconnect, which is also
# gpconnect's data folder (login cookies, ...). Move that checkout to
# gpconnect-src, leave the data where it is, and point ~/.local/bin/gpconnect at
# the new place. A clone that never happened (the data folder was in the way)
# is made here. Safe to run again after an interruption.
set -e
old="$HOME/.local/share/gpconnect"
src="$HOME/.local/share/gpconnect-src"
link="$HOME/.local/bin/gpconnect"
state="${XDG_STATE_HOME:-$HOME/.local/state}/just-os"
marker="$state/gpconnect-migrating"

# 1. The old checkout (or an interrupted move of it) goes to $src.
if [ -f "$marker" ] ||
   { [ ! -e "$src/bin/gpconnect" ] && [ -d "$old/.git" ] && [ -e "$old/bin/gpconnect" ]; }; then
    mkdir -p "$state"
    : > "$marker"
    [ -e "$src/bin/gpconnect" ] || mv -- "$old" "$src"
    # What git does not know in the checkout is gpconnect's data: put it back in
    # the data folder, whole files and folders, never overwriting.
    if [ -d "$src/.git" ]; then
        while IFS= read -r -d '' e; do
            e=${e%/}
            [ -e "$old/$e" ] || [ -L "$old/$e" ] && continue
            mkdir -p "$old"
            mv -- "$src/$e" "$old/$e"
        done < <(git -C "$src" ls-files -z --others --exclude-standard --directory)
    fi
    rm -f "$marker"
    echo "gpconnect: checkout moved to $src, login data stays in $old"
fi

# 2. No checkout at all (the data folder was in the way of the first clone).
if [ ! -e "$src/bin/gpconnect" ]; then
    git clone -q https://github.com/ladisk/gpconnect "$src" || { echo "gpconnect: clone failed" >&2; exit 1; }
fi

# 3. The command: create it, or move our own old link; a link to anything else stays.
mkdir -p "$HOME/.local/bin"
if [ ! -e "$link" ] && [ ! -L "$link" ]; then
    ln -s "$src/bin/gpconnect" "$link"
elif [ "$(readlink "$link" 2>/dev/null)" = "$old/bin/gpconnect" ]; then
    ln -sfn "$src/bin/gpconnect" "$link"
fi

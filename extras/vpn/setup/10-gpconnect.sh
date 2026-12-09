#!/bin/bash
# gpconnect: clone it and link its command into ~/.local/bin (it runs from the
# checkout with the system Python). Update later with git pull in the checkout.
set -e
src="$HOME/.local/share/gpconnect"
[ -d "$src" ] || git clone -q https://github.com/ladisk/gpconnect "$src"
mkdir -p "$HOME/.local/bin"
ln -sfn "$src/bin/gpconnect" "$HOME/.local/bin/gpconnect"

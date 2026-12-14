#!/bin/bash
# gpconnect: clone it and link its command into ~/.local/bin (it runs from the
# checkout with the system Python). The checkout is gpconnect-src, not
# gpconnect: ~/.local/share/gpconnect is gpconnect's own data folder (login
# cookies, ...). Update later with git pull in the checkout.
set -e
src="$HOME/.local/share/gpconnect-src"
[ -e "$src/bin/gpconnect" ] || git clone -q https://github.com/ladisk/gpconnect "$src"
mkdir -p "$HOME/.local/bin"
ln -sfn "$src/bin/gpconnect" "$HOME/.local/bin/gpconnect"

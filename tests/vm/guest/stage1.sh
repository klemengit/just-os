#!/bin/bash
# Stage 1 of the VM test, run as the desktop user in a foot terminal on the
# test VM (tests/vm/vmtest.py types the line that fetches and starts it), so
# it has the environment a user has after logging in. It does what a user does
# first: jos sync of the fixture jos-home, then jos extras add ssh. Each step's
# output and exit code go to /tmp/stage1.log, which is uploaded to the host,
# with the Hyprland binds as they are right after the sync.
#   bash stage1.sh URL      URL: the test's HTTP server, as the VM sees it
set -u
H=$1
up() { curl -fsS -T "$2" "$H/up/$1" >/dev/null; }

main() {
    echo "== env"
    echo "BROWSER=${BROWSER:-}"
    echo "HYPRLAND_INSTANCE_SIGNATURE=${HYPRLAND_INSTANCE_SIGNATURE:-}"
    echo "== git identity"
    echo "name=$(git config --global user.name)"
    echo "email=$(git config --global user.email)"

    echo "== sudo"
    # the throwaway test password; sudo then remembers it for this terminal
    curl -fsS "$H/pw" | sudo -S -v
    echo "RESULT sudo=$?"

    echo "== jos sync $H/fixture-home.git"
    jos sync "$H/fixture-home.git"
    echo "RESULT sync=$?"
    echo "user.lua -> $(readlink -f ~/.config/hypr/user.lua)"
    hyprctl binds -j > /tmp/binds-after-sync.json
    echo "== hyprctl configerrors"
    hyprctl configerrors

    echo "== jos extras add ssh --commit"
    jos extras add ssh --commit
    echo "RESULT extras=$?"
    git -C ~/.local/share/jos-home log --format='commit: %an <%ae> %s' -1

    echo "== authorized key for the host"
    mkdir -p ~/.ssh && chmod 700 ~/.ssh
    curl -fsS "$H/id.pub" >> ~/.ssh/authorized_keys && chmod 600 ~/.ssh/authorized_keys
    echo "RESULT key=$?"
}

main 2>&1 | tee /tmp/stage1.log
up binds-after-sync.json /tmp/binds-after-sync.json
up stage1.log /tmp/stage1.log
echo "== stage 1 done"

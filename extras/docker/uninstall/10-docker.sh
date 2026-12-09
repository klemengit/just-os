#!/bin/bash
# Undo setup/10-docker.sh. A daemon.json you changed is left alone.
set -e
if systemctl is-enabled --quiet docker.service 2>/dev/null || systemctl is-active --quiet docker.service; then
    sudo systemctl disable --now docker.service docker.socket || true
fi
getent group docker | grep -qw "$USER" && sudo gpasswd -d "$USER" docker
conf=/etc/docker/daemon.json
if [ "$(cat "$conf" 2>/dev/null)" = '{"log-driver":"json-file","log-opts":{"max-size":"10m","max-file":"5"}}' ]; then
    sudo rm -f "$conf"
fi
exit 0

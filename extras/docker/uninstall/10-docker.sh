#!/bin/bash
# Undo setup/. A daemon.json you changed is left alone.
set -e
if command -v ufw-docker >/dev/null; then
    sudo ufw-docker uninstall >/dev/null 2>&1 || true
    sudo ufw reload
fi
if systemctl is-enabled --quiet docker.service 2>/dev/null || systemctl is-active --quiet docker.service; then
    sudo systemctl disable --now docker.service docker.socket || true
fi
getent group docker | grep -qw "$USER" && sudo gpasswd -d "$USER" docker
conf=/etc/docker/daemon.json
logs='"log-driver":"json-file","log-opts":{"max-size":"10m","max-file":"5"}'
pools='"default-address-pools":[{"base":"172.18.0.0/16","size":24}]'
case "$(cat "$conf" 2>/dev/null)" in
    "{$logs}"|"{$logs,$pools}") sudo rm -f "$conf" ;;
esac
exit 0

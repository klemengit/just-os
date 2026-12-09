#!/bin/bash
# Log size limit (without one a chatty container fills the disk), the docker
# group for the user, and the service.
set -e
conf=/etc/docker/daemon.json
if [ ! -e "$conf" ]; then
    sudo mkdir -p /etc/docker
    echo '{"log-driver":"json-file","log-opts":{"max-size":"10m","max-file":"5"}}' | sudo tee "$conf" >/dev/null
fi
sudo usermod -aG docker "$USER"
sudo systemctl enable --now docker.service
echo "docker: log out and in once so the docker group applies"

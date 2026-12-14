#!/bin/bash
# Make ports published by containers obey ufw (Docker opens them past it).
# ufw-docker's defaults let in every private address, so anyone on the same
# Wi-Fi. Here only Docker's own networks are let in: daemon.json gives new
# networks addresses from 172.18.0.0/16, and the rules cover that range and
# 172.17.0.0/16 (docker0).
set -e
command -v ufw >/dev/null || { echo "docker: ufw is not installed, no firewall rules added"; exit 0; }
conf=/etc/docker/daemon.json
logs='"log-driver":"json-file","log-opts":{"max-size":"10m","max-file":"5"}'
pools='"default-address-pools":[{"base":"172.18.0.0/16","size":24}]'
if [ "$(cat "$conf" 2>/dev/null)" = "{$logs}" ]; then
    echo "{$logs,$pools}" | sudo tee "$conf" >/dev/null
    sudo systemctl restart docker.service
elif ! grep -q '172\.18\.0\.0/16' "$conf"; then
    echo "docker: $conf is your own, left as it is. The firewall only covers containers in"
    echo "docker: 172.17.0.0/16 and 172.18.0.0/16; to cover new networks too, add: $pools"
fi
sudo ufw-docker install --docker-subnets 172.17.0.0/16 172.18.0.0/16 >/dev/null
sudo ufw reload
echo "docker: published ports are closed to other machines; open one with: sudo ufw-docker allow CONTAINER PORT"

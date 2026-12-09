#!/bin/bash
# libvirt daemon on, user in the libvirt group (virt-manager then needs no password).
set -e
sudo usermod -aG libvirt "$USER"
sudo systemctl enable --now libvirtd.service
echo "vms: log out and in once so the libvirt group applies"

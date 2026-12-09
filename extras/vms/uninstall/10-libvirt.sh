#!/bin/bash
# Undo setup/10-libvirt.sh. Virtual machine disks in /var/lib/libvirt stay.
set -e
if systemctl is-enabled --quiet libvirtd.service 2>/dev/null || systemctl is-active --quiet libvirtd.service; then
    sudo systemctl disable --now libvirtd.service libvirtd.socket libvirtd-ro.socket libvirtd-admin.socket || true
fi
getent group libvirt | grep -qw "$USER" && sudo gpasswd -d "$USER" libvirt
exit 0

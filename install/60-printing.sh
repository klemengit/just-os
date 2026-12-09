#!/bin/sh
# Printing: CUPS starts on demand (its socket; the launcher entry "Printers"
# wakes it with lpstat before opening http://localhost:631). Network printers
# are found over mDNS (avahi).
# IPP Everywhere / AirPrint printers need no driver.
set -eu

systemctl enable --now cups.socket avahi-daemon.service

# Resolve printer.local names: mdns_minimal goes before resolve (Arch wiki, Avahi).
if ! grep -q '^hosts:.*mdns' /etc/nsswitch.conf; then
    sed -i '/^hosts:/ s/ resolve / mdns_minimal [NOTFOUND=return] resolve /' /etc/nsswitch.conf
    grep -q '^hosts:.*mdns' /etc/nsswitch.conf ||
        sed -i '/^hosts:/ s/ files/ mdns_minimal [NOTFOUND=return] files/' /etc/nsswitch.conf
    echo "nsswitch.conf: $(grep '^hosts:' /etc/nsswitch.conf)"
fi

# Firewall: let mDNS answers in (ufw skips a rule that already exists).
if command -v ufw >/dev/null; then
    ufw allow 5353/udp comment 'mDNS: printer discovery' >/dev/null
fi

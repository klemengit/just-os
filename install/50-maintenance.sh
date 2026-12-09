#!/bin/sh
# Maintenance timers: weekly SSD trim, weekly package cache cleanup
# (paccache keeps the last 3 versions of each package by default), and a
# daily refresh of the firmware list that `jos update` shows.
set -eu
systemctl enable --now fstrim.timer paccache.timer fwupd-refresh.timer

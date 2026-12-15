#!/bin/sh
# Install the just-os AUR packages (installed ones are skipped), or the AUR
# packages given as arguments. A ready-made package in dist/ (install/make-dist)
# is installed with pacman -U, its dependencies coming from the repos.
# Otherwise each is built with makepkg as the desktop user, then installed by
# pacman as root; no AUR helper needed. Build-only dependencies that were not
# installed before are removed afterwards. With JOS_OFFLINE=1 (the offline
# install, no network) a package that is not in dist/ is skipped with a line
# saying how to get it later; the install goes on.
set -eu
. "$(dirname "$0")/lib.sh"
list=${JOS_SHARE:-/usr/share/just-os}/packages-aur
user=$(desktop_user)
[ -n "$user" ] || { echo "11-aur: no desktop user (set JOS_USER)"; exit 1; }
pkgs=${*:-$(grep -v -e '^[[:space:]]*#' -e '^[[:space:]]*$' "$list")}
for pkg in $pkgs; do
    # foo-bin counts as installed when foo is (e.g. yay built from source)
    pacman -Qq "$pkg" >/dev/null 2>&1 && continue
    pacman -Qq "${pkg%-bin}" >/dev/null 2>&1 && continue
    if file=$(dist_file "$pkg"); then
        pacman -U --noconfirm "$file"
        continue
    fi
    if [ -n "${JOS_OFFLINE:-}" ]; then
        echo "11-aur: $pkg is not on the offline stick, so it is not installed."
        echo "  Later, online: sudo sh ~/.local/share/just-os/install/11-aur.sh $pkg"
        continue
    fi
    pacman -S --needed --noconfirm git base-devel
    dir=$(mktemp -d)
    chown "$user" "$dir"
    sudo -u "$user" git clone -q "https://aur.archlinux.org/$pkg.git" "$dir/$pkg"
    # dependencies from the official repos first (makepkg as a user cannot install them)
    srcinfo=$dir/$pkg/.SRCINFO
    deps=$(sed -n 's/^[[:space:]]*depends = \([^<>=]*\).*/\1/p' "$srcinfo")
    mdeps=$(sed -n 's/^[[:space:]]*makedepends = \([^<>=]*\).*/\1/p' "$srcinfo")
    missing=$(pacman -T $mdeps || true)
    # only what is missing: a dependency can be met by another package (ttf-font)
    need=$(pacman -T $deps $mdeps || true)
    [ -z "$need" ] || pacman -S --needed --noconfirm --asdeps $need
    (cd "$dir/$pkg" && sudo -u "$user" makepkg --noconfirm)
    # the package itself, not the -debug one makepkg also builds
    pacman -U --noconfirm $(ls "$dir/$pkg"/*.pkg.tar.zst | grep -v -- '-debug-')
    rm -rf "$dir"
    # build-only dependencies that the package itself does not need
    rm_deps=
    for d in $missing; do
        case " $(echo $deps) " in *" $d "*) ;; *) rm_deps="$rm_deps $d" ;; esac
    done
    [ -z "$rm_deps" ] || pacman -Rns --noconfirm $rm_deps
done

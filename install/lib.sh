# Shared by the install steps (sourced, not run).

# put FILE: write stdin to FILE (mode 644) only when the content differs.
put() {
    _tmp=$(mktemp)
    cat > "$_tmp"
    if [ -f "$1" ] && cmp -s "$_tmp" "$1"; then
        rm -f "$_tmp"
        return 0
    fi
    mkdir -p "$(dirname "$1")"
    install -m 644 "$_tmp" "$1"
    rm -f "$_tmp"
    echo "wrote $1"
}

# desktop_user: the user the desktop is set up for (JOS_USER, else the one running sudo).
desktop_user() {
    printf '%s' "${JOS_USER:-${SUDO_USER:-}}"
}

# copy SRC DEST [MODE]: copy a file (default mode 644) only when the content differs.
copy() {
    if [ -f "$2" ] && cmp -s "$1" "$2"; then
        return 0
    fi
    mkdir -p "$(dirname "$2")"
    install -m "${3:-644}" "$1" "$2"
    echo "wrote $2"
}

# dist_file NAME: print the path of the ready-made file NAME from dist/ (made
# by install/make-dist) and succeed; fail with no output when there is no
# dist/, NAME is not in dist/MANIFEST, or the checksum does not match.
# dist/ is JOS_DIST, else the one next to the repo's install/ directory.
dist_file() {
    _d=${JOS_DIST:-$(dirname "$0")/../dist}
    [ -f "$_d/MANIFEST" ] || return 1
    _line=$(awk -v n="$1" '$3 == n {print $1 "  " $2; exit}' "$_d/MANIFEST")
    [ -n "$_line" ] || return 1
    (cd "$_d" && echo "$_line" | sha256sum -c --status) || return 1
    printf '%s/%s\n' "$_d" "${_line#*  }"
}

# gpu_packages: the video drivers for the graphics chips of this machine, one
# per line. Intel: video decoding (also used for screen recording) and Vulkan;
# AMD: Vulkan. Without a Vulkan driver for the chip that drives the screens,
# Chromium-based windows (Qt WebEngine, Electron) can fall back to the NVIDIA
# chip's Vulkan and stay black. JOS_PCI replaces /sys/bus/pci/devices.
gpu_packages() {
    _intel= _amd=
    for _d in "${JOS_PCI:-/sys/bus/pci/devices}"/*; do
        case $(cat "$_d/class" 2>/dev/null) in
        0x03*) case $(cat "$_d/vendor") in 0x8086) _intel=1 ;; 0x1002) _amd=1 ;; esac ;;
        esac
    done
    [ -z "$_intel" ] || printf '%s\n' intel-media-driver vulkan-intel
    [ -z "$_amd" ] || echo vulkan-radeon
}

# install_packages REPO: the official packages jos-install installs with
# pacstrap, one per line: the base system, CPU microcode, the video drivers
# (gpu_packages) and REPO/config/packages.
install_packages() {
    printf '%s\n' base base-devel linux linux-firmware btrfs-progs dosfstools limine efibootmgr \
        networkmanager openssh sudo man-db inetutils snapper snap-pac
    grep -q GenuineIntel /proc/cpuinfo && echo intel-ucode
    grep -q AuthenticAMD /proc/cpuinfo && echo amd-ucode
    gpu_packages
    grep -v -e '^[[:space:]]*#' -e '^[[:space:]]*$' "$1/config/packages"
}

# step_packages REPO: the packages the numbered steps install by name
# (lines that start with "pacman -S --needed --noconfirm" and name them).
step_packages() {
    sed -n 's/^[[:space:]]*pacman -S --needed --noconfirm \(--asdeps \)\{0,1\}\([^$|;&]*\)$/\2/p' \
        "$1"/install/[0-9]*.sh | tr ' ' '\n' | grep -v '^$'
}

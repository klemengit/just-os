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

# gpu_intel_packages, gpu_amd_packages: the video drivers per chip maker.
gpu_intel_packages() { printf '%s\n' intel-media-driver vulkan-intel; }
gpu_amd_packages() { echo vulkan-radeon; }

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
    [ -z "$_intel" ] || gpu_intel_packages
    [ -z "$_amd" ] || gpu_amd_packages
}

# base_packages: the official packages every install gets, whatever the machine.
base_packages() {
    printf '%s\n' base base-devel linux linux-firmware btrfs-progs dosfstools limine efibootmgr \
        networkmanager openssh sudo man-db inetutils snapper snap-pac
}

# install_packages REPO: the official packages jos-install installs with
# pacstrap, one per line: the base system, CPU microcode, the video drivers
# (gpu_packages) and REPO/config/packages.
install_packages() {
    base_packages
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

# step_declared_packages REPO: the packages a step installs by a name it keeps
# in a variable, which step_packages cannot see. The step declares them in a
# comment line of its own: "# jos-offline-packages: name name ...".
step_declared_packages() {
    sed -n 's/^#[[:space:]]*jos-offline-packages:[[:space:]]*//p' "$1"/install/[0-9]*.sh |
        tr ' ' '\n' | grep -v '^$'
}

# offline_packages REPO: every official package any machine's install may ask
# for, one per line: the packages of install_packages for both CPU makers and
# every graphics chip maker, the steps' packages (named and declared) and
# REPO/config/packages. Their dependencies are not listed (pacman adds them).
offline_packages() {
    {
        base_packages
        printf '%s\n' intel-ucode amd-ucode
        gpu_intel_packages
        gpu_amd_packages
        grep -v -e '^[[:space:]]*#' -e '^[[:space:]]*$' "$1/config/packages"
        step_packages "$1"
        step_declared_packages "$1"
    } | sed 's/#.*//' | tr -s ' \t' '\n' | grep -v '^$' | sort -u
}

# offline_dir: print the folder of the offline package set on the live system
# and succeed, or fail with no output when this is not an offline ISO. The
# folder holds repo/ (a pacman mirror: core.db, extra.db, the packages with
# their signatures), just-os.bundle and built (the build time, in seconds).
# JOS_OFFLINE_DIR replaces the default /opt/jos-offline.
offline_dir() {
    _o=${JOS_OFFLINE_DIR:-/opt/jos-offline}
    [ -f "$_o/repo/core.db" ] || return 1
    printf '%s\n' "$_o"
}

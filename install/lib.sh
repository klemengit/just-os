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

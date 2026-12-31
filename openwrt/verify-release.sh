#!/bin/sh
# Offline verification of existing frp-admin packages. Never signs or installs.
set -eu
if [ "$#" -lt 1 ]; then
    echo "Usage: sh openwrt/verify-release.sh path/to/frp-admin/*.apk" >&2
    exit 2
fi
dir=$(CDPATH='' cd "$(dirname "$0")" && pwd)
tool=${APK_TOOL:-apk}
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
mkdir "$tmp/keys" "$tmp/empty"
cp "$dir/frp-admin.pub" "$tmp/keys/frp-admin.pem"
for pkg in "$@"; do
    test -f "$pkg" || { echo "Package missing: $pkg" >&2; exit 1; }
    if "$tool" verify --keys-dir "$tmp/empty" "$pkg" >/dev/null 2>&1; then
        echo "Verification unexpectedly succeeded without a trusted key: $pkg" >&2
        exit 1
    fi
    "$tool" verify --keys-dir "$tmp/keys" "$pkg"
    echo "Verified with frp-admin.pub: $pkg"
done

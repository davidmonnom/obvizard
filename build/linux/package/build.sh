#!/bin/sh
# Builds the Debian package of a Linux AMD64 executable. Run from the root:
#   build/linux/package/build.sh [executable] [package]
# The package installs the executable, a menu entry and the AppArmor profile
# WebKit's sandbox needs on Ubuntu, so nothing is left to do by hand.
set -eu

binary=${1:-bin/obvizard}
output=${2:-bin/obvizard-linux-amd64.deb}
source=$(dirname "$0")

# The version under info: in build/config.yml, as the app reads it.
version=$(sed -n '/^info:/,/^[^ #]/s/^  version: "\([^"]*\)".*/\1/p' build/config.yml)
test -n "$version" || { echo "No version in build/config.yml" >&2; exit 1; }
test -f "$binary" || { echo "Build $binary first" >&2; exit 1; }

root=$(mktemp -d)
trap 'rm -rf "$root"' EXIT
chmod 0755 "$root"

install -D -m 0755 "$binary" "$root/usr/bin/obvizard"
install -D -m 0644 "$source/obvizard.desktop" "$root/usr/share/applications/obvizard.desktop"
install -D -m 0644 build/appicon.png "$root/usr/share/pixmaps/obvizard.png"
# postinst copies the profile to /etc/apparmor.d where AppArmor can read it.
install -D -m 0644 "$source/apparmor" "$root/usr/share/obvizard/apparmor"
install -D -m 0644 LICENSE "$root/usr/share/doc/obvizard/copyright"
install -d -m 0755 "$root/DEBIAN"
install -m 0755 "$source/postinst" "$source/prerm" "$source/postrm" "$root/DEBIAN/"

cat > "$root/DEBIAN/control" <<CONTROL
Package: obvizard
Version: $version
Architecture: amd64
Maintainer: David Monnom <david.monnom@outlook.com>
Installed-Size: $(du -sk --exclude=DEBIAN "$root" | cut -f1)
Depends: libc6, libgtk-4-1, libwebkitgtk-6.0-4
Recommends: pkexec | policykit-1
Suggests: git
Section: devel
Priority: optional
Homepage: https://github.com/davidmonnom/obvizard
Description: Catch the obvious before you review
 Obvizard takes a first pass at GitHub pull requests with Claude Code or
 Codex, in a read-only sandbox, and cites the exact line of every finding.
CONTROL

mkdir -p "$(dirname "$output")"
dpkg-deb --root-owner-group --build "$root" "$output"

#!/bin/sh
# Build libwlroots-0.20 for Ubuntu 26.04 from the Ubuntu 27.04 source
# package (26.04 has only 0.19). Run as a user with sudo; the .deb files
# end up in ./out.
set -eu
version=0.20.2-1
local_version="$version~ntw26.04.1"
pool=http://archive.ubuntu.com/ubuntu/pool/universe/w/wlroots
out=$(pwd)/out
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

sudo apt-get install -y --no-install-recommends curl dpkg-dev build-essential fakeroot
mkdir -p "$out"
cd "$work"
for f in "wlroots_$version.dsc" "wlroots_$version.debian.tar.xz" wlroots_0.20.2.orig.tar.bz2; do
	curl -fsSLO "$pool/$f"
done
dpkg-source -x "wlroots_$version.dsc" src
cd src
sudo apt-get build-dep -y --no-install-recommends ./
# A version below 27.04's, so that a later upgrade replaces it.
sed -i "1s/.*/wlroots ($local_version) resolute; urgency=medium/" debian/changelog
dpkg-buildpackage -us -uc -b
cp ../libwlroots-0.20_*.deb ../libwlroots-0.20-dev_*.deb "$out"/

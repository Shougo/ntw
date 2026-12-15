#!/bin/sh
# Build ntw_VERSION_amd64.deb from this checkout. Needs libwlroots-0.20-dev
# (build-wlroots.sh) and Go; go.mod asks for a newer Go than Ubuntu
# 26.04 has, which the go command downloads by itself (GOTOOLCHAIN=auto).
set -eu
top=$(cd "$(dirname "$0")/../.." && pwd)
out=$(pwd)/out
version=$(git -C "$top" describe --tags --always | sed 's/^v//; s/-/+/; s/-/./')
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

sudo apt-get install -y --no-install-recommends golang-go gcc pkgconf dpkg-dev \
	libwayland-dev libxkbcommon-dev libinput-dev libpixman-1-dev
mkdir -p "$out"
cd "$top"
export GOFLAGS='-buildmode=pie -trimpath -mod=readonly'
export CGO_CFLAGS="-O2 -g -fstack-protector-strong -D_FORTIFY_SOURCE=2"
export CGO_LDFLAGS="-Wl,-z,relro -Wl,-z,now"
go build -o "$work/ntw" .
go build -o "$work/ntwctl" ./cmd/ntwctl

root=$work/root
install -Dm755 "$work/ntw" "$root/usr/bin/ntw"
install -Dm755 "$work/ntwctl" "$root/usr/bin/ntwctl"
install -Dm644 contrib/ntw.desktop "$root/usr/share/wayland-sessions/ntw.desktop"
install -Dm755 examples/init "$root/usr/share/doc/ntw/examples/init"
install -Dm755 examples/init-nested "$root/usr/share/doc/ntw/examples/init-nested"
install -Dm644 README.md "$root/usr/share/doc/ntw/README.md"
install -Dm644 LICENSE "$root/usr/share/doc/ntw/copyright"

# dpkg-shlibdeps wants a debian/control next to the files it looks at.
mkdir -p "$work/debian"
printf 'Source: ntw\n\nPackage: ntw\nArchitecture: any\n' > "$work/debian/control"
depends=$(cd "$work" && dpkg-shlibdeps -O root/usr/bin/ntw root/usr/bin/ntwctl |
	sed -n 's/^shlibs:Depends=//p')

mkdir -p "$root/DEBIAN"
cat > "$root/DEBIAN/control" <<CONTROL
Package: ntw
Version: $version
Architecture: $(dpkg --print-architecture)
Maintainer: ntw <noreply@example.invalid>
Depends: $depends
Recommends: foot
Suggests: wrdp, xwayland-satellite
Section: x11
Priority: optional
Homepage: https://github.com/Shougo/ntw
Description: Wayland compositor that shows each window fullscreen with tabs
 ntw is a wlroots compositor: one fullscreen window at a time, a tab bar,
 and an init script that configures it through ntwctl.
CONTROL
dpkg-deb --root-owner-group --build "$root" "$out/ntw_${version}_$(dpkg --print-architecture).deb"

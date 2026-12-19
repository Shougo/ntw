#!/bin/sh
# Build wrdp_VERSION_amd64.deb: the wrdp RDP server set up to run ntw
# (contrib/wrdp/wrdp-compositor). The source is pinned to the commit the
# Arch PKGBUILD uses, with its patches if any. wrdp needs Rust 1.94 or
# later, newer than Ubuntu 26.04's rustc, so this builds with rustup's
# stable toolchain.
set -eu
top=$(cd "$(dirname "$0")/../.." && pwd)
arch_dir=$top/contrib/arch/wrdp
out=$(pwd)/out
commit=$(sed -n "s/^_commit=//p" "$arch_dir/PKGBUILD")
pkgver=$(sed -n "s/^pkgver=//p" "$arch_dir/PKGBUILD")
version="$pkgver-1~ntw26.04.1"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

sudo apt-get install -y --no-install-recommends rustup git gcc clang libclang-dev \
	pkgconf dpkg-dev libpam0g-dev libpipewire-0.3-dev libspa-0.2-dev \
	libxkbcommon-dev libgbm-dev libva-dev
rustup toolchain install stable --profile minimal
export RUSTUP_TOOLCHAIN=stable
mkdir -p "$out"

git clone https://github.com/rcarmo/wrdp.git "$work/wrdp"
cd "$work/wrdp"
git checkout -q "$commit"
for patch in "$arch_dir"/*.patch; do
	[ -e "$patch" ] || continue
	git apply "$patch"
done
target=${CARGO_TARGET_DIR:-target}
export WRDP_BUILD_REVISION=$(printf %.7s "$commit")
cargo build --locked --release
# Before rcarmo/wrdp#6, the tests that clean up sessions removed the running
# desktop's $XDG_RUNTIME_DIR/wayland-0; still give them a directory of
# their own, as a guard.
mkdir -m 700 "$work/runtime"
XDG_RUNTIME_DIR=$work/runtime WAYLAND_DISPLAY= cargo test --locked --release --lib \
	-- --skip sesman::tests::ensure_restarts_dead_compositor_state

root=$work/root
install -Dm755 -t "$root/usr/bin" "$target/release/wrdp" "$target/release/wrdp-sesman" "$target/release/wrdpctl"
install -Dm755 "$top/contrib/wrdp/wrdp-compositor" "$root/usr/lib/wrdp/wrdp-compositor"
install -Dm755 "$top/contrib/wrdp/wrdp-openh264" "$root/usr/bin/wrdp-openh264"
# codec=bitmap: H.264 needs OPENH264_LIBRARY_PATH naming Cisco's own
# openh264 build, which wrdp checks by hash; without it, "auto" still picks
# H.264 for clients that offer it and FreeRDP shows a black screen.
# wrdp-openh264 enable fetches that build and switches to "auto".
# hardware_encoding: encode H.264 on the GPU through VA-API when there is one;
# wrdp falls back to openh264 otherwise (fallback_to_software=true).
# latency mode=interactive: "balanced" holds back small changes such as a
# typed character and then resends the whole screen as a key frame.
# Run as a user, --generate-config points the certificate at that user's
# ~/.config/wrdp; the service runs as root and reads /etc/wrdp.
mkdir -p "$root/etc/wrdp"
"$target"/release/wrdp --generate-config |
	sed -e 's|^cert_path=.*|cert_path=/etc/wrdp/cert.pem|' \
		-e 's|^key_path=.*|key_path=/etc/wrdp/key.pem|' \
		-e 's|^codec=auto$|codec=bitmap|' \
		-e '/^\[hardware_encoding\]$/,/^\[/ s|^enabled=false$|enabled=true|' \
		-e '/^\[performance.latency\]$/,/^\[/ s|^mode=balanced$|mode=interactive|' > "$root/etc/wrdp/wrdp.ini"
chmod 640 "$root/etc/wrdp/wrdp.ini"
install -Dm644 "$top/contrib/debian/wrdp.pam" "$root/etc/pam.d/wrdp"
install -Dm644 "$arch_dir/wrdp.service" "$root/usr/lib/systemd/system/wrdp.service"
install -Dm644 -t "$root/usr/share/doc/wrdp" README.md docs/operator-guide.md docs/compositor.md THIRD_PARTY.md
install -Dm644 LICENSE "$root/usr/share/doc/wrdp/copyright"

mkdir -p "$work/debian"
printf 'Source: wrdp\n\nPackage: wrdp\nArchitecture: any\n' > "$work/debian/control"
depends=$(cd "$work" && dpkg-shlibdeps -O root/usr/bin/wrdp root/usr/bin/wrdp-sesman root/usr/bin/wrdpctl |
	sed -n 's/^shlibs:Depends=//p')

mkdir -p "$root/DEBIAN"
cat > "$root/DEBIAN/control" <<CONTROL
Package: wrdp
Version: $version
Architecture: $(dpkg --print-architecture)
Maintainer: ntw <noreply@example.invalid>
Depends: $depends, ntw, wlr-randr, util-linux, dbus-bin, libpam-modules
Recommends: pipewire, wireplumber, pipewire-pulse, va-driver-all
Suggests: curl, bzip2
Section: net
Priority: optional
Homepage: https://github.com/rcarmo/wrdp
Description: RDP server that starts a headless ntw session per user
 wrdp authenticates RDP clients with PAM and runs a headless Wayland
 compositor for the user; this build runs ntw, with a D-Bus session bus
 and a PipeWire of the session's own, whose sound goes to the client.
CONTROL
printf '/etc/wrdp/wrdp.ini\n/etc/pam.d/wrdp\n' > "$root/DEBIAN/conffiles"
cat > "$root/DEBIAN/postinst" <<'POSTINST'
#!/bin/sh
set -e
if [ "$1" = configure ]; then
	systemctl daemon-reload 2>/dev/null || true
	cat <<'MSG'
wrdp needs, before the first connection:
  1. a TLS certificate and key at /etc/wrdp/cert.pem and /etc/wrdp/key.pem, e.g.
     sudo openssl req -x509 -newkey rsa:4096 -nodes -days 365 -subj "/CN=$(hostname)" \
       -keyout /etc/wrdp/key.pem -out /etc/wrdp/cert.pem && sudo chmod 600 /etc/wrdp/key.pem
  2. sudo loginctl enable-linger USER   (wrdp needs /run/user/UID, also right after boot)
  3. sudo systemctl enable --now wrdp.service
Failed RDP logins lock RDP only: sudo faillock --dir /run/faillock-wrdp --user USER --reset
For H.264 (needed by FreeRDP and Remmina with GFX): sudo wrdp-openh264 enable
The RDP session runs ntw with ~/.config/ntw/init.
MSG
fi
POSTINST
cat > "$root/DEBIAN/prerm" <<'PRERM'
#!/bin/sh
set -e
if [ "$1" = remove ]; then
	systemctl disable --now wrdp.service 2>/dev/null || true
fi
PRERM
chmod 755 "$root/DEBIAN/postinst" "$root/DEBIAN/prerm"
dpkg-deb --root-owner-group --build "$root" "$out/wrdp_${version}_$(dpkg --print-architecture).deb"

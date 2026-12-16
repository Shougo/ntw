# Ubuntu 26.04 packages (temporary)

Scripts that build .deb packages of ntw and of wrdp, the RDP server that
runs ntw (see "Remote desktop (RDP)" in the top README), on Ubuntu 26.04.
26.04 has wlroots 0.19 only, so the first script rebuilds Ubuntu 27.04's
wlroots 0.20.2 source package for it; it installs next to 0.19.

Run them from any directory as a user with sudo; the packages end up in
./out.

```sh
contrib/debian/build-wlroots.sh
sudo apt install ./out/libwlroots-0.20_*.deb ./out/libwlroots-0.20-dev_*.deb
contrib/debian/build-ntw.sh
sudo apt install ./out/ntw_*.deb
contrib/debian/build-wrdp.sh
sudo apt install ./out/wrdp_*.deb
```

- build-ntw.sh: go.mod may ask for a newer Go than 26.04's; the go
  command downloads it.
- build-wrdp.sh: wrdp needs a newer Rust than 26.04's, so it installs
  rustup and builds with its stable toolchain. It uses the commit and the
  patches, if any, of contrib/arch/wrdp.
- wrdp's package prints the remaining steps after it is installed: the
  TLS certificate, `loginctl enable-linger`, and enabling wrdp.service.

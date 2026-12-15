# Arch Linux packages (temporary)

PKGBUILDs for ntw and for wrdp, the RDP server that runs ntw (see
"Remote desktop (RDP)" in the top README). They live here until they
have a better home; wrdp's carries rcarmo/wrdp#2 and #3 as patches; once those are
merged, drop the patches and move the pinned commit forward.

```sh
cd contrib/arch/ntw && makepkg -si
cd ../wrdp && makepkg -si
```

wrdp-compositor here is a link to contrib/wrdp/wrdp-compositor.

# ntw

Non Tiling Window Manager — a Wayland compositor that shows one
fullscreen window at a time, with tabs.

- Every window is fullscreen; switch between them with tabs
- Built-in bar: workspaces, tabs, and i3bar-protocol status (i3status-rs)
- Written in Go, using wlroots 0.20 through cgo

![ntw with four terminals as tabs and two workspaces](doc/screenshot.png)

Status: work in progress.

ntw has no built-in XWayland. X11 applications run through
[xwayland-satellite](https://github.com/Supreeeme/xwayland-satellite):
start it from the init file and set `DISPLAY` with `ntwctl setenv` (see
examples/init). Without it, ntw unsets `DISPLAY`, and X11-only
applications fail to start.

## Who it suits

ntw suits a small laptop screen, where even two tiles are too narrow,
and people who want tabs for every window instead of tiling. It is
still 0.x, and it is configured with a shell script.

## Multiple monitors

The tabs and the bar are on one output, the primary one: a laptop's
built-in screen (eDP, LVDS or DSI) when it is on, even with a monitor
plugged in. Other outputs are placed to its right and stay black, except
for a window that asks to go fullscreen on them, such as
`wl-mirror --fullscreen-output HDMI-A-1`. `ntwctl output HDMI-A-1 primary`
moves the tabs to that monitor. ntw supports wlr-output-management, so
kanshi, wdisplays and wlr-randr can set positions, modes and rotation.

## Install

```sh
go build && go build ./cmd/ntwctl
sudo install -m 755 ntw ntwctl /usr/local/bin/
sudo install -m 644 contrib/ntw.desktop /usr/share/wayland-sessions/
mkdir -p ~/.config/ntw
cp examples/init ~/.config/ntw/init   # then edit it; it must stay executable
```

Then pick "ntw" in the login manager. The init file is a shell script that
configures ntw with `ntwctl`; ntw has no key bindings without it. To try ntw
inside another Wayland session first:

```sh
PATH=$PWD:$PATH ./ntw -c examples/init-nested
```

# ntw

Non Tiling Window Manager — a Wayland compositor that shows one
fullscreen window at a time, with tabs.

- Every window is fullscreen; switch between them with tabs
- Built-in bar: workspaces, tabs, and i3bar-protocol status (i3status-rs)
- Written in Go, using wlroots 0.20 through cgo

Status: work in progress.

XWayland is not supported (yet): only native Wayland clients run. ntw
unsets `DISPLAY`, so X11-only applications fail to start.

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

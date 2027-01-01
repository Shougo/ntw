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

## What ntw does not do

These are left out on purpose:

- **Tiling**, or splitting the screen in any other way. On a small screen
  a split leaves too little room for the text editor, and with tabs alone
  ntw is simpler and has fewer settings. Dialogs, and windows you choose,
  can float over the tab. To see windows side by side, use a tiling
  compositor such as sway.
- **XWayland inside ntw.** It would complicate ntw, and
  xwayland-satellite runs X11 applications from outside.
- **An RDP server inside ntw.** wrdp is one, and works through the Wayland
  protocols ntw already has (see "Remote desktop (RDP)").
- **Wallpaper and background color.** swaybg and other wallpaper programs
  draw them.

## Multiple monitors

The tabs and the bar are on one output, the primary one: a laptop's
built-in screen (eDP, LVDS or DSI) when it is on, even with a monitor
plugged in. Other outputs are placed to its right and stay black, except
for a window that asks to go fullscreen on them, such as
`wl-mirror --fullscreen-output HDMI-A-1`. When the monitor is unplugged,
that window becomes a tab behind the current one. Black is what ntw shows
wherever nothing is drawn; for another color or a picture, start a
wallpaper program such as swaybg from the init file
(`swaybg -c '#202020' &`, or `-i FILE`). `ntwctl output HDMI-A-1 primary`
moves the tabs to that monitor. ntw supports wlr-output-management, so kanshi, wdisplays and
wlr-randr can set positions, modes and rotation.

## Tearing

A game can show each frame as soon as it is drawn instead of waiting for
the next screen refresh. It answers sooner, and the picture shows a seam
where two frames meet. This is off until you allow it on an output:

```sh
c output "*" tearing on                 # or one output: eDP-1
c rule app_id=^steam_app_ tearing on    # X11 games
```

With the first line, a fullscreen window tears when it asks to
(wp_tearing_control: usually a Vulkan game with vsync off). X11 programs
cannot ask, as xwayland-satellite does not pass it on, so the rule does it
for them; `tearing off` in a rule stops a window that asks. Rules apply
when a window opens: start the game again after changing one.

`ntwctl output` ends the line of such an output with what became of the
last frame:

| | |
|---|---|
| `tearing idle` | no fullscreen window wants it |
| `tearing active` | shown at once |
| `tearing refused` | the GPU driver refused this frame, which was shown the usual way; it does while a visible mouse cursor moves |
| `tearing unsupported` | the GPU driver cannot do it at all |

If it stays at `refused`, the way wlroots or the graphics library talks to
the driver may be in the way. Intel (seen on Tiger Lake) needs ntw started
with both of these:

```sh
WLR_DRM_NO_ATOMIC=1 WLR_DRM_NO_MODIFIERS=1 ntw
```

The first uses the older kernel interface, where the cursor is set apart
from the picture; it turns explicit sync (linux-drm-syncobj) off. With
the second, frames are not compressed in memory, which takes more memory
bandwidth. Leave them out when you do not need tearing. At `unsupported`,
try the first alone.

## Bar font

The bars use the system's monospace font, then the monospace font
fontconfig picks for Japanese (`monospace:lang=ja`) and DejaVu Sans for
symbols, at 12 points. Each character is drawn with the first of them
that has it. Another list can be set from the init
file, as in sway's `font`:

```sh
c bar font 'Hack, Noto Sans CJK JP, Symbols Nerd Font 11'
```

A family that is not installed is replaced by whatever fontconfig picks,
which may be a font without the characters you need. `ntwctl bar font`
prints the file used for each family and says which ones are missing or
cannot be read (some fonts, such as WenQuanYi Zen Hei, cannot; they are
left out).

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

Without a login manager, run `ntw` from a text console: a tty, or kmscon
through `kmscon-launch-gui ntw`.

## Starting programs in place

`ntwctl session` prints the open windows as a shell script that starts
their programs again, each on its workspace and with the tabs in the same
order. Save it when the windows are where you want them at login:

```sh
mkdir -p ~/.local/state/ntw
ntwctl session > ~/.local/state/ntw/session
```

The file belongs to one machine; `~/.config/ntw` can be shared between
several.

`examples/init` runs that file at login, but not on reload. Each window is
one line, made to be edited. A window opened by such a line keeps its
command when you save again:

```sh
# Mozilla Firefox
ntwctl spawn --workspace 2 --app-id firefox firefox
```

Check the commands: they are those of the running programs, which is not
always how a program is started (Flatpak and Snap programs, terminals with
a server). The command of an X11 window is not known and is left for you to
fill in. A browser that opens its own windows again needs only one line.
What programs show (pages, files, shells) is not saved.

After a crash the file saved by hand may be out of date, so `examples/init`
also runs `ntwctl session autosave FILE`: ntw writes the same script to
FILE two seconds after a change, and removes it on a normal exit. When the
file is still there at login, ntw did not exit normally, and the init file
starts from it instead.

`--app-id` finds the window of a program that hands over to an instance
already running. The place counts for one window, opened within a minute;
unlike a `rule`, it does not hold for later ones. `spawn` takes the same
options in a key binding.

## Remote desktop (RDP)

ntw has no RDP server of its own. [wrdp](https://github.com/rcarmo/wrdp)
runs it: an RDP client (Windows Remote Desktop, the Windows App on
Android, FreeRDP) logs in with a local user's password, checked by PAM,
and wrdp starts a headless ntw for that user. The session stays when the
client disconnects, and the next login returns to it. Keyboard, mouse,
the clipboard and resizing to the client's window work through the
Wayland protocols ntw already has.

wrdp has no release yet; use 2f9c50b or later, which has the fixes ntw
needs (rcarmo/wrdp#2, #3 and #5). Then:

```sh
# wrdp starts /usr/lib/wrdp/wrdp-compositor; make that ntw
sudo install -Dm 755 contrib/wrdp/wrdp-compositor /usr/lib/wrdp/wrdp-compositor
# wrdp needs /run/user/UID, also right after boot
sudo loginctl enable-linger "$USER"
```

Set up wrdp itself (TLS certificate, `/etc/wrdp/wrdp.ini`,
`/etc/pam.d/wrdp`, the systemd service) as its operator guide says.

The session runs the usual init file, `~/.config/ntw/init`, with
`WLR_BACKENDS=headless`. Lines meant for the local screen, such as output
settings or a lid switch, can check it:

```sh
if [ "$WLR_BACKENDS" != headless ]; then
	c output eDP-1 scale 1.5
fi
```

Keys typed in the RDP client come through wrdp's virtual keyboard, whose
keymap wrdp builds itself, so `c keyboard ... options` in init does not
reach them. Set XKB options such as `ctrl:nocaps` in `/etc/wrdp/wrdp.ini`
instead (`keyboard_options` under `[input]`).

The RDP session and a local session of the same user are separate ntw
instances, each with its own windows. The RDP session also has a D-Bus
session bus of its own, so that portal dialogs (file choosers and the
like) open in the session that asked for them; services started by
`systemctl --user` are on the other bus and not seen from it. With
pipewire and wireplumber installed, the session runs a PipeWire of its
own whose only output is a sink named "RDP": what plays there goes to
the RDP client.

The screen is sent as plain bitmaps unless H.264 is turned on. FreeRDP
and Remmina show a black screen with bitmaps when their RDP8 graphics
pipeline (GFX) is on; turn it off in the client (`-gfx`, or a non-GFX
colour depth in Remmina), or turn on H.264 with
`sudo contrib/wrdp/wrdp-openh264 enable` (installed as `wrdp-openh264` by
the packages in `contrib`). It downloads Cisco's openh264 build, the only
one wrdp accepts, and needs curl and bzip2.

H.264 encoded on the CPU takes most of a core at 1920x1080. With
`enabled=true` under `[hardware_encoding]` in `/etc/wrdp/wrdp.ini` (the
default in the packages in `contrib`), wrdp encodes on the GPU through
VA-API when the machine has a VA-API driver (intel-media-driver for
recent Intel GPUs; `vainfo` from libva-utils lists what it can encode),
and falls back to openh264 otherwise.

With H.264, set `mode=interactive` under `[performance.latency]` in
`/etc/wrdp/wrdp.ini` (the default in the packages in `contrib`). In the
default "balanced" mode wrdp holds back a small change such as a typed
character for a few frames, so typing lags a little.

## Measuring input latency

```sh
ntwctl latency start "$PWD/latency.tsv"   # an absolute path: ntw writes it
ntwctl latency stop
```

In between, ntw records for each key press how many milliseconds later
the focused window drew its answer (`commit_ms`), ntw drew the frame
(`submit_ms`), and it reached the screen (`present_ms`). A blinking cursor
counts as an answer too, so turn blinking off first.
[dtty](https://github.com/Shougo/dtty)'s `scripts/bench/latency.sh` compares
terminals this way.

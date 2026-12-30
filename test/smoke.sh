#!/bin/sh
# Start ntw on wlroots' headless backend and check that it comes up,
# answers ntwctl, shows a window, handles outputs and exits cleanly.
# It needs a real wlroots, foot and grim; CI runs it (.github/workflows).
#
#   sh test/smoke.sh        # after go build && go build ./cmd/ntwctl
set -u

dir=$(mktemp -d)
log=$dir/ntw.log
export XDG_RUNTIME_DIR=$dir/run
mkdir -m 700 "$XDG_RUNTIME_DIR"
export NTW_SMOKE_ENV=$dir/env
export PATH=$PWD:$PATH
export WLR_BACKENDS=headless WLR_RENDERER=pixman WLR_HEADLESS_OUTPUTS=2
unset WAYLAND_DISPLAY DISPLAY NTW_SOCK
# As after logging in on a console.
export XDG_SESSION_TYPE=tty

failed=0
# A Go panic, a runtime error, or a signal in C code (wlroots).
crash='^panic:|^fatal error:|cgo argument|^SIG[A-Z]+: |signal arrived during cgo execution'
pass() { echo "ok   $*"; }
fail() { echo "FAIL $*"; failed=1; }

# wait_for SECONDS COMMAND...: run COMMAND until it succeeds.
wait_for() {
	t=$1
	shift
	i=0
	while [ "$i" -lt $((t * 10)) ]; do
		"$@" >/dev/null 2>&1 && return 0
		sleep 0.1
		i=$((i + 1))
	done
	return 1
}

finish() {
	if [ "$failed" -ne 0 ]; then
		# Where a crash starts: its first lines name the signal and the
		# goroutine that was running, which the tail cuts off.
		if grep -qE "$crash" "$log"; then
			echo "--- ntw log: start of the crash ---"
			grep -m 1 -n -A 60 -E "$crash" "$log"
		fi
		echo "--- ntw log (last 80 lines) ---"
		tail -n 80 "$log"
	fi
	# Keep the log and the capture; not the run directory, whose sockets
	# an artifact cannot hold.
	if [ -n "${SMOKE_KEEP:-}" ]; then
		mkdir -p "$SMOKE_KEEP"
		cp "$log" "$SMOKE_KEEP"/
		for f in shot before after; do
			[ -f "$dir/$f.png" ] && cp "$dir/$f.png" "$SMOKE_KEEP"/
		done
	fi
	exit "$failed"
}

./ntw -d -c test/smoke-init >"$log" 2>&1 &
pid=$!

if ! wait_for 15 test -f "$NTW_SMOKE_ENV"; then
	fail "ntw started and ran its init file"
	kill "$pid" 2>/dev/null
	finish
fi
pass "ntw started and ran its init file"
. "$NTW_SMOKE_ENV"
export NTW_SOCK WAYLAND_DISPLAY

# check DESCRIPTION COMMAND...: the command must succeed.
check() {
	d=$1
	shift
	if "$@" >"$dir/out" 2>&1; then pass "$d"; else fail "$d: $(cat "$dir/out")"; fi
}
# refuse DESCRIPTION COMMAND...: the command must fail.
refuse() {
	d=$1
	shift
	if "$@" >"$dir/out" 2>&1; then fail "$d: accepted"; else pass "$d"; fi
}
outputs() { ntwctl output; }

check "ntwctl answers" ntwctl output
check "ntwctl --version" sh -c 'ntwctl --version | grep -q "^ntwctl [v(]"'
check "two outputs" sh -c '[ "$(ntwctl output | wc -l)" -eq 2 ]'
check "one primary output" sh -c '[ "$(ntwctl output | grep -c primary)" -eq 1 ]'
# The backend may find HEADLESS-2 first; at startup the choice still
# follows the names.
check "the first output by name shows the tabs" sh -c 'ntwctl output | grep "^HEADLESS-1" | grep -q primary'
check "the init file's bindings are there" sh -c 'ntwctl bindings | grep -q "^--inhibited mod+Shift+Escape"'
check "the init file's rule is there" sh -c 'ntwctl rules | grep -q "app_id=^\$ title=^\$ floating"'
refuse "unknown commands are refused" ntwctl frobnicate

# setenv reaches programs that ntw spawns, and unsetenv takes it back.
check "setenv" ntwctl setenv NTW_SMOKE_VAR 'a b'
check "spawn sees it" ntwctl spawn "printf %s \"\$NTW_SMOKE_VAR\" > '$dir/env1'"
if wait_for 5 grep -qx 'a b' "$dir/env1"; then pass "the value arrived"; else fail "the value arrived: $(cat "$dir/env1" 2>&1)"; fi
check "spawn printing the session type" ntwctl spawn "echo \"\$XDG_SESSION_TYPE\" > '$dir/env3'"
if wait_for 5 grep -qx wayland "$dir/env3"; then pass "programs see a Wayland session"; else fail "programs see a Wayland session: $(cat "$dir/env3" 2>&1)"; fi
check "unsetenv" ntwctl unsetenv NTW_SMOKE_VAR
check "spawn no longer sees it" ntwctl spawn "printf %s \"\${NTW_SMOKE_VAR-unset}\" > '$dir/env2'"
if wait_for 5 grep -qx unset "$dir/env2"; then pass "the value is gone"; else fail "the value is gone: $(cat "$dir/env2" 2>&1)"; fi
refuse "WAYLAND_DISPLAY cannot be changed" ntwctl setenv WAYLAND_DISPLAY wayland-9

# A window maps.
check "spawn foot" ntwctl spawn foot
if wait_for 15 grep -q 'map: app_id="foot"' "$log"; then
	pass "foot mapped"
else
	fail "foot mapped"
fi
check "tab and workspace commands" sh -c 'ntwctl tab next && ntwctl workspace 2 && ntwctl workspace 1'
check "fullscreen and floating" sh -c 'ntwctl fullscreen toggle && ntwctl fullscreen toggle && ntwctl floating toggle && ntwctl floating toggle'
check "bar mode" sh -c 'ntwctl bar mode toggle && ntwctl bar mode toggle'

# "session" prints commands that open the windows again in place: run
# them after closing the windows, and it prints the same again. The
# second foot is opened by a server, so only its app_id tells whose
# window it is.
check "foot server" ntwctl spawn "foot --server=$dir/foot.sock"
wait_for 10 test -S "$dir/foot.sock"
check "spawn with a place" ntwctl spawn --workspace 3 --app-id one foot --app-id one
check "spawn through a server" ntwctl spawn --workspace 3 --app-id two --no-focus "footclient -s $dir/foot.sock --app-id two"
check "spawn floating" ntwctl spawn --workspace 4 --app-id three --floating "sleep 0.5; foot --app-id three"
if wait_for 15 sh -c "[ \$(grep -c 'launch: app_id=' '$log') -eq 3 ]"; then pass "the windows were placed"; else fail "the windows were placed"; fi
# Titles change with the shell's prompt; compare the commands. A window
# keeps the command that spawn was given (footclient), as its process is
# not always the one to start again.
places() { ntwctl session | grep '^ntwctl ' | grep -v ' --app-id foot '; }
places >"$dir/session"
check "session lists them in order" sh -c "[ \"\$(sed 's/.*--app-id \([a-z]*\) .*/\1/' '$dir/session' | tr '\n' ' ')\" = 'one two three ntwctl workspace 1 ' ]"
check "session keeps the current tab and floating" sh -c "grep -q 'workspace 3 --app-id one .foot' '$dir/session' && grep -q 'app-id two --no-focus' '$dir/session' && grep -q 'workspace 4 --app-id three --floating' '$dir/session'"
check "close the windows" sh -c 'ntwctl workspace 3 && ntwctl close && sleep 0.5 && ntwctl close && ntwctl workspace 4 && ntwctl close && sleep 0.5'
check "they are gone" sh -c "! ntwctl session | grep -q -e 'app-id one' -e 'app-id two' -e 'app-id three'"
check "run the session" sh "$dir/session"
if wait_for 15 sh -c "[ \$(grep -c 'launch: app_id=' '$log') -eq 6 ]"; then pass "the windows came back"; else fail "the windows came back"; fi
places >"$dir/session2"
check "in the same places" diff "$dir/session" "$dir/session2"

# "session autosave" keeps a file up to date.
refuse "autosave wants an absolute path" ntwctl session autosave saved
check "autosave" ntwctl session autosave "$dir/saved"
saved_is_current() {
	ntwctl session | grep '^ntwctl ' >"$dir/now"
	grep '^ntwctl ' "$dir/saved" | cmp -s - "$dir/now"
}
if saved_is_current; then pass "the file has the windows"; else fail "the file has the windows"; fi
check "change something" sh -c 'ntwctl workspace 3 && ntwctl tab next && ntwctl tab move workspace 5'
if saved_is_current; then fail "the change is not saved at once"; else pass "the change is not saved at once"; fi
if wait_for 5 saved_is_current; then pass "the change is saved"; else fail "the change is saved"; fi
check "back to workspace 1" ntwctl workspace 1

# Outputs. The backend decides which output it puts at the left; L is
# that one, R the other.
L=$(ntwctl output | awk '/ at 0,0 / { print $1 }')
R=$(ntwctl output | awk -v l="$L" '$1 != l { print $1 }')
check "one output at the left, one at the right" test -n "$L" -a -n "$R"
check "choose the primary output" ntwctl output "$L" primary
check "$L is primary" sh -c "ntwctl output | grep '^$L ' | grep -q primary"
check "scale" ntwctl output "$R" scale 2
check "the scale is listed" sh -c "ntwctl output | grep '^$R ' | grep -q 'scale 2'"
# Disabling the output at the left moves the other one to 0,0. Its
# windows and background must move with it: they once stayed behind,
# off its screen, which went black. A uniformly black capture compresses
# to a fraction of one showing the bars and a window.
if command -v grim >/dev/null; then
	grim -o "$L" "$dir/before.png" 2>/dev/null
fi
check "disable an output" ntwctl output "$L" disable
check "$R moved to 0,0" sh -c "ntwctl output | grep '^$R ' | grep -q 'at 0,0'"
check "$L has no position" sh -c "ntwctl output | grep '^$L ' | grep -q disabled && ! ntwctl output | grep '^$L ' | grep -q ' at '"
check "the tabs moved to $R" sh -c "ntwctl output | grep '^$R ' | grep -q primary"
if command -v grim >/dev/null; then
	check "capture the remaining output" grim -o "$R" "$dir/after.png"
	before=$(wc -c <"$dir/before.png" 2>/dev/null || echo 0)
	after=$(wc -c <"$dir/after.png" 2>/dev/null || echo 0)
	if [ "$before" -gt 0 ] && [ $((after * 4)) -ge "$before" ]; then
		pass "the remaining output shows the windows ($after bytes, $before before)"
	else
		fail "the remaining output shows the windows ($after bytes, $before before)"
	fi
fi
refuse "disabling every output is refused" ntwctl output '*' disable
check "enable it again" ntwctl output "$L" enable
check "the preferred output takes the tabs back" sh -c "ntwctl output | grep '^$L ' | grep -q primary"
check "power off and on" sh -c 'ntwctl output "*" power off && ntwctl output "*" power on'

# wlr-output-management, as kanshi and wdisplays use it. $R has scale 2,
# so it is 640 wide in the layout.
if command -v wlr-randr >/dev/null; then
	check "wlr-randr lists the outputs" sh -c "[ \"\$(wlr-randr | grep -c '^HEADLESS-')\" -eq 2 ]"
	check "wlr-randr places the outputs" wlr-randr --output "$R" --pos 0,0 --output "$L" --pos 640,0
	check "$R is at 0,0 and $L at 640,0" sh -c "ntwctl output | grep '^$R ' | grep -q 'at 0,0' && ntwctl output | grep '^$L ' | grep -q 'at 640,0'"
	check "wlr-randr disables an output" wlr-randr --output "$L" --off
	check "$L is disabled and $R has the tabs" sh -c "ntwctl output | grep '^$L ' | grep -q disabled && ntwctl output | grep '^$R ' | grep -q primary"
	refuse "wlr-randr cannot disable every output" wlr-randr --output "$R" --off
	check "wlr-randr enables it again" wlr-randr --output "$L" --on
	check "$L is back at 640,0 with the tabs" sh -c "ntwctl output | grep '^$L ' | grep -q 'at 640,0 .*primary'"
	refuse "wlr-randr cannot set scale 8" wlr-randr --output "$L" --scale 8
fi

# The screen can be captured.
if command -v grim >/dev/null; then
	check "grim captures an output" grim -o "$L" "$dir/shot.png"
	check "the capture is not empty" test -s "$dir/shot.png"
fi

check "reload" ntwctl reload
check "ntwctl still answers after reload" ntwctl output

# A clean exit, without a panic or a cgo pointer error.
ntwctl exit >/dev/null 2>&1
if wait_for 10 sh -c "! kill -0 $pid"; then
	wait "$pid"
	status=$?
	if [ "$status" -eq 0 ]; then pass "ntw exited cleanly"; else fail "ntw exited with $status"; fi
else
	fail "ntw exited after ntwctl exit"
	kill -9 "$pid" 2>/dev/null
fi
if [ -e "$dir/saved" ]; then fail "a clean exit removes the autosave file"; else pass "a clean exit removes the autosave file"; fi

# At poweroff systemd sends SIGTERM and right after it SIGHUP: that is a
# clean exit too.
rm -f "$NTW_SMOKE_ENV"
./ntw -d -c test/smoke-init >>"$log" 2>&1 &
pid=$!
if wait_for 15 test -f "$NTW_SMOKE_ENV"; then
	. "$NTW_SMOKE_ENV"
	check "autosave in a second run" ntwctl session autosave "$dir/saved2"
	check "the autosave file is there" test -e "$dir/saved2"
	kill -TERM "$pid"
	kill -HUP "$pid"
	wait "$pid"
	status=$?
	if [ "$status" -eq 0 ]; then pass "SIGTERM and SIGHUP end ntw cleanly"; else fail "SIGTERM and SIGHUP end ntw cleanly: $status"; fi
	if [ -e "$dir/saved2" ]; then fail "that removes the autosave file"; else pass "that removes the autosave file"; fi
else
	fail "ntw started a second time"
	kill -9 "$pid" 2>/dev/null
fi

if grep -qE "$crash" "$log"; then
	fail "no crash in the log"
else
	pass "no crash in the log"
fi

finish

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
		[ -f "$dir/shot.png" ] && cp "$dir/shot.png" "$SMOKE_KEEP"/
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
check "two outputs" sh -c '[ "$(ntwctl output | wc -l)" -eq 2 ]'
check "one primary output" sh -c '[ "$(ntwctl output | grep -c primary)" -eq 1 ]'
check "the init file's bindings are there" sh -c 'ntwctl bindings | grep -q "^--inhibited mod+Shift+Escape"'
check "the init file's rule is there" sh -c 'ntwctl rules | grep -q "app_id=^\$ title=^\$ floating"'
refuse "unknown commands are refused" ntwctl frobnicate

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

# Outputs.
check "choose the primary output" ntwctl output HEADLESS-2 primary
check "HEADLESS-2 is primary" sh -c 'ntwctl output | grep "^HEADLESS-2" | grep -q primary'
check "scale" ntwctl output HEADLESS-1 scale 2
check "the scale is listed" sh -c 'ntwctl output | grep "^HEADLESS-1" | grep -q "scale 2"'
check "disable an output" ntwctl output HEADLESS-2 disable
check "the tabs moved to HEADLESS-1" sh -c 'ntwctl output | grep "^HEADLESS-1" | grep -q primary'
refuse "disabling every output is refused" ntwctl output '*' disable
check "enable it again" ntwctl output HEADLESS-2 enable
check "the preferred output takes the tabs back" sh -c 'ntwctl output | grep "^HEADLESS-2" | grep -q primary'
check "power off and on" sh -c 'ntwctl output "*" power off && ntwctl output "*" power on'

# The screen can be captured.
if command -v grim >/dev/null; then
	check "grim captures an output" grim -o HEADLESS-2 "$dir/shot.png"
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
if grep -qE "$crash" "$log"; then
	fail "no crash in the log"
else
	pass "no crash in the log"
fi

finish

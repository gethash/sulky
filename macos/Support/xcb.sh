#!/bin/bash
# xcodebuild for the make targets, quiet: the full log goes to
# $XCB_OUT/last-build.log and the result bundle to $XCB_OUT/last.xcresult;
# the terminal gets only errors, warnings, failed tests, a summary and the
# slowest tests. A raw xcodebuild log runs to thousands of lines, which
# nobody reads and which fills an agent's context on every build.
#
# Runs that test take a lock shared by every checkout of the user: two hosted
# apps at once fight over the window server. A second run waits for the first
# (XCB_LOCK_WAIT seconds, default 1800) and takes over a lock whose owner died.
#
#   XCB_OUT=macos/build macos/Support/xcb.sh -project … test
#   XCB_VERBOSE=1 …   raw xcodebuild output on the terminal as well
set -uo pipefail

here=$(cd "$(dirname "$0")" && pwd)
out=${XCB_OUT:-$here/../build}
mkdir -p "$out"
log=$out/last-build.log
bundle=$out/last.xcresult

testing=
for a in "$@"; do
	case $a in test | test-without-building) testing=1 ;; esac
done

lock=${XCB_LOCK:-$HOME/Library/Caches/sulky/xcodebuild-test.lock}
unlock() { [[ -n $testing ]] && rm -rf "$lock"; }
if [[ -n $testing ]]; then
	mkdir -p "$(dirname "$lock")"
	waited=0
	until mkdir "$lock" 2>/dev/null; do
		owner=$(cat "$lock/pid" 2>/dev/null)
		if [[ -n $owner ]] && ! kill -0 "$owner" 2>/dev/null; then
			rm -rf "$lock" # its owner died
			continue
		fi
		if ((waited == 0)); then echo "xcb: waiting for another test run (pid ${owner:-?})"; fi
		if ((waited >= ${XCB_LOCK_WAIT:-1800})); then
			echo "xcb: gave up waiting for pid ${owner:-?} after ${waited}s" >&2
			exit 1
		fi
		sleep 5
		waited=$((waited + 5))
	done
	echo $$ >"$lock/pid"
	trap unlock EXIT
	trap 'unlock; exit 130' INT TERM
fi

rm -rf "$bundle"
if [[ -n ${XCB_VERBOSE:-} ]]; then
	xcodebuild "$@" -resultBundlePath "$bundle" 2>&1 | tee "$log"
else
	xcodebuild -quiet "$@" -resultBundlePath "$bundle" >"$log" 2>&1
fi
status=${PIPESTATUS[0]}

if [[ -z ${XCB_VERBOSE:-} ]]; then
	# Errors and warnings with their file:line, failed tests (XCTest's
	# "failed", Swift Testing's ✘) and xcodebuild's verdict, each once;
	# not the compiler's caret excerpts, which repeat each message, nor the
	# "failed with exit code 0" xcodebuild reports for a quiet script phase.
	grep -E 'error:|warning:|[Ff]ailed|✘|^\*\* .* \*\*' "$log" |
		grep -vE '^ld: warning|^warning: Run script build phase|^ *\||failed with exit code 0' |
		awk '!seen[$0]++' >"$out/last-build.short"
	lines=$(wc -l <"$out/last-build.short" | tr -d ' ')
	head -60 "$out/last-build.short"
	if ((lines > 60)); then echo "xcb: … $((lines - 60)) more lines in $out/last-build.short"; fi
fi

explained=
if [[ -z ${XCB_VERBOSE:-} ]] && grep -q 'error:' "$out/last-build.short"; then explained=1; fi
if [[ -n $testing && -d $bundle ]] && ! grep -q 'Testing cancelled because the build failed' "$log"; then
	python3 -I "$here/xcresult.py" "$bundle"
	if (($? == 3)); then explained=1; fi
fi

# The log's tail only when neither the compiler nor the result bundle said
# what went wrong (a crash at launch, a signing or package problem).
if ((status != 0)) && [[ -z ${XCB_VERBOSE:-} && -z $explained ]]; then
	echo "xcb: xcodebuild exited $status; last lines of the log:"
	grep -v 'IDETestOperationsObserverDebug' "$log" | tail -30
fi
echo "xcb: full log $log"
exit "$status"

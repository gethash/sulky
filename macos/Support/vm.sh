#!/bin/bash
# The app's tests in a macOS virtual machine (UTM), so XCUITest drives the
# VM's screen and keyboard instead of the person's. The repo is copied into
# the VM (~/sulky) with rsync, the make target runs there over ssh, and its
# log and result bundle come back to macos/build/vm/.
#
# Which VM is the person's own setup, so it is read from
# ~/.config/sulky/vm.env (or the environment), never from the repo:
#   SULKY_VM_NAME  the UTM virtual machine, as utmctl lists it
#   SULKY_VM_HOST  user@address for ssh (UTM's shared network: 192.168.64.x)
#   SULKY_VM_KEY   ssh identity (default ~/.ssh/sulky_vm_ed25519)
# The VM needs macOS 26 or later, a logged-in user, Remote Login, Xcode in
# /Applications and Go in ~/sdk/go; `vm.sh provision` does the rest once.
#
#   vm.sh up | down | status | sync | ssh [command…] | provision
#   vm.sh make <target> [VAR=value…]     e.g. vm.sh make app-uitest SUITE=SidebarUITests
#   vm.sh tour [VAR=value…]              the window tour (WindowTourUITests); its screenshots come
#                                        to .artifact/tour/<date>[-variant]/, shrunk into small/.
#                                        SECTION=<1-9|name> TOUR_LANG=de TOUR_APPEARANCE=dark|light
#                                        TOUR_WIDTH=900, all optional (docs/testing.md)
#   SULKY_VM_TIMEOUT=<seconds>           stops a make that runs longer, with all it
#                                        started (a UI test stuck on a dialog)
set -euo pipefail

here=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$here/../.." && pwd)
conf=${XDG_CONFIG_HOME:-$HOME/.config}/sulky/vm.env
# shellcheck disable=SC1090
[[ -f $conf ]] && . "$conf"
name=${SULKY_VM_NAME:?"set SULKY_VM_NAME in $conf"}
host=${SULKY_VM_HOST:?"set SULKY_VM_HOST in $conf"}
key=${SULKY_VM_KEY:-$HOME/.ssh/sulky_vm_ed25519}
utmctl=${UTMCTL:-/Applications/UTM.app/Contents/MacOS/utmctl}
out=$root/macos/build/vm

ssh_opts=(-i "$key" -o BatchMode=yes -o ConnectTimeout=5 -o ServerAliveInterval=30)
vssh() { ssh "${ssh_opts[@]}" "$host" "$@"; }

# What a login shell in the VM would set: ssh runs commands without one.
remote_env='export PATH="$HOME/sdk/go/bin:$HOME/go/bin:/usr/bin:/bin:/usr/sbin:/sbin"
export DEVELOPER_DIR=/Applications/Xcode.app/Contents/Developer LANG=en_US.UTF-8'

up() {
	if [[ $("$utmctl" status "$name") != started ]]; then
		echo "vm: starting $name"
		"$utmctl" start "$name"
	fi
	for _ in $(seq 1 60); do
		vssh true 2>/dev/null && return 0
		sleep 3
	done
	echo "vm: $host does not answer on ssh" >&2
	return 1
}

sync_repo() {
	# Build products, caches and other agents' worktrees stay on the host;
	# --delete keeps the VM's copy equal to the checkout, uncommitted work
	# included.
	rsync -a --delete -e "ssh ${ssh_opts[*]}" \
		--exclude=/macos/build/ --exclude=/macos/SulkyKit/.build/ \
		--exclude=/.artifact/ --exclude=/.claude/worktrees/ --exclude=/bin/ \
		--exclude=/.gallery/ --exclude=/.app-gallery/ --exclude=/.cover/ \
		"$root/" "$host:sulky/"
}

fetch_results() {
	mkdir -p "$out"
	rsync -a --delete -e "ssh ${ssh_opts[*]}" \
		"$host:sulky/macos/build/last-build.log" "$host:sulky/macos/build/last.xcresult" "$out/" 2>/dev/null || true
}

# Runs make in the VM on a fresh copy of the checkout and returns its
# status; the log and results come back either way.
run_make() {
	up
	sync_repo
	local args limit rc=0
	args=$(printf ' %q' "$@")
	# The limit is kept in the VM: there the make and everything it started
	# (xcodebuild, the app, a test daemon and its shims) form one process
	# group, killed as a whole.
	limit=${SULKY_VM_TIMEOUT:-0}
	vssh "$remote_env; cd ~/sulky && perl -e '
		my \$t = shift; my \$p = fork;
		if (!\$p) { setpgrp(0, 0); exec @ARGV or die }
		\$SIG{ALRM} = sub { print STDERR \"vm: stopped after \$t s\\n\"; kill -TERM, \$p; sleep 5; kill -KILL, \$p; exit 124 };
		alarm \$t if \$t > 0; waitpid \$p, 0; exit(\$? >> 8)' $limit make$args" || rc=$?
	if ((rc == 124)); then
		# Shims start in their own session (setsid), outside the group.
		vssh 'pkill -f "/bin/sulky (shim|tshim|daemon)"; pkill -f fakeagent' || true
	fi
	fetch_results
	echo "vm: make$args exited $rc; log and results in ${out#"$root"/}/"
	return $rc
}

tour_dir=/tmp/sulky-window-tour
tour_methods=(test1Inbox test2Session test3Files test4Overlays test5Sheets test6Windows test7Settings test8Archived test9Website)

# The test method of a section given by its number (2), its name (session)
# or as the method itself (test2Session).
tour_method() {
	local want m low
	want=$(printf %s "$1" | tr '[:upper:]' '[:lower:]')
	want=${want#test}
	for m in "${tour_methods[@]}"; do
		low=$(printf %s "$m" | tr '[:upper:]' '[:lower:]')
		low=${low#test}
		if [[ $low == "$want" || ${low:0:1} == "$want" || ${low:1} == "$want" ]]; then
			echo "$m"
			return 0
		fi
	done
	return 1
}

# The window tour in the VM, then its screenshots here. They are copied
# even when the test failed: a crash in one section costs only its shots.
tour() {
	local section='' lang='' appearance='' width='' method='' suite=WindowTourUITests arg
	for arg in "$@"; do
		case $arg in
		SECTION=*) section=${arg#*=} ;;
		TOUR_LANG=*) lang=${arg#*=} ;;
		TOUR_APPEARANCE=*) appearance=${arg#*=} ;;
		TOUR_WIDTH=*) width=${arg#*=} ;;
		*)
			echo "vm.sh tour: unknown argument $arg (SECTION, TOUR_LANG, TOUR_APPEARANCE, TOUR_WIDTH)" >&2
			return 2
			;;
		esac
	done
	if [[ -n $section ]]; then
		method=$(tour_method "$section") || {
			echo "vm.sh tour: no section $section (1-9, a name, or one of: ${tour_methods[*]})" >&2
			return 2
		}
		suite=$suite/$method
	fi
	# xcodebuild hands TEST_RUNNER_<NAME> to the test runner as <NAME>.
	local vars=("SUITE=$suite") variant=''
	if [[ -n $lang ]]; then vars+=("TEST_RUNNER_SULKY_TOUR_LANG=$lang"); variant+=-$lang; fi
	if [[ -n $appearance ]]; then vars+=("TEST_RUNNER_SULKY_TOUR_APPEARANCE=$appearance"); variant+=-$appearance; fi
	if [[ -n $width ]]; then vars+=("TEST_RUNNER_SULKY_TOUR_WIDTH=$width"); variant+=-w$width; fi
	if [[ -n $method ]]; then variant+=-${method#test}; fi
	local dest rc=0 png f
	dest=$root/.artifact/tour/$(date +%Y%m%d-%H%M%S)$variant

	up
	vssh "rm -rf $tour_dir"
	run_make app-uitest "${vars[@]}" || rc=$?

	mkdir -p "$dest/small"
	if ! rsync -a -e "ssh ${ssh_opts[*]}" "$host:$tour_dir/" "$dest/"; then
		echo "vm: nothing to fetch from $tour_dir (the tests did not start?)" >&2
	fi
	for png in "$dest"/*.png; do
		[[ -e $png ]] || break
		sips -Z 1600 "$png" --out "$dest/small/${png##*/}" >/dev/null
	done
	echo "vm: tour in ${dest#"$root"/}/ ($(find "$dest" -maxdepth 1 -name '*.png' | wc -l | tr -d ' ') shots; shrunk copies in small/)"
	if [[ -s $dest/missing.txt ]]; then
		echo "--- missing.txt"
		cat "$dest/missing.txt"
	fi
	for f in "$dest"/*-progress.txt; do
		[[ -e $f ]] || break
		echo "${f##*/}: $(tail -n 1 "$f")"
	done
	return $rc
}

# One run at a time: every checkout syncs into the same ~/sulky in the VM,
# so a second run would swap the first one's sources mid-build. lockf's
# lock ends with the process, so a killed run leaves nothing behind. The
# lock file is in /tmp because sessions can differ in TMPDIR.
vm_lock=/tmp/sulky-vm-$(id -u).lock
case ${1:-} in
sync | make | tour)
	if [[ -z ${SULKY_VM_LOCKED:-} ]]; then
		export SULKY_VM_LOCKED=1
		lockf -s -t 0 "$vm_lock" true || echo "vm: another run uses the VM, waiting for it" >&2
		exec lockf -s -k "$vm_lock" "$0" "$@"
	fi
	;;
esac

cmd=${1:-}
shift || true
case $cmd in
up) up ;;
down) "$utmctl" stop --request "$name" ;;
status) "$utmctl" status "$name" ;;
sync) up && sync_repo ;;
ssh) up && vssh -t "$@" ;;
provision)
	# Root steps need the VM user's password once: run it in a terminal.
	up
	scp -q -i "$key" "$here/vm-provision.sh" "$host:/tmp/vm-provision.sh"
	ssh -t -i "$key" "$host" 'sudo bash /tmp/vm-provision.sh && rm /tmp/vm-provision.sh'
	;;
make)
	[[ $# -ge 1 ]] || { echo "usage: vm.sh make <target> [VAR=value…]" >&2; exit 2; }
	rc=0
	run_make "$@" || rc=$?
	exit $rc
	;;
tour)
	rc=0
	tour "$@" || rc=$?
	exit $rc
	;;
*)
	sed -n '2,22p' "$0" | sed 's/^# \{0,1\}//'
	exit 2
	;;
esac

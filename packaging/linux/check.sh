#!/bin/bash
# The hand test's Linux items (docs/handtest.md, "System"), run by
# `make linux-systemd` as root inside the container of
# packaging/linux/systemd.Dockerfile: sulky from the `make dist` archive in /check,
# the fake agent as harness, everything as user sk under its systemd user
# manager. The last steps reach that daemon as a second user, client, only
# through an ssh -L forward of its socket (SULKY_SOCKET, --socket) and check
# `sulky ssh-guard`. Exits non-zero at the first step that does not hold.
#
#   /check/sulky        the binary from the dist archive
#   /check/sulky-next   the same source with another version (a reinstall)
#   /check/fakeagent    the fake agent, built for this machine
set -euo pipefail

U=sk
UID_=$(id -u "$U")
HOMEDIR=/home/$U
UNIT=$HOMEDIR/.config/systemd/user/sulky.service

as() {
	runuser -u "$U" -- env HOME="$HOMEDIR" USER="$U" LOGNAME="$U" XDG_RUNTIME_DIR="/run/user/$UID_" \
		DBUS_SESSION_BUS_ADDRESS="unix:path=/run/user/$UID_/bus" PATH="$HOMEDIR/bin:/usr/local/bin:/usr/bin:/bin" "$@"
}
step() { echo "== $*"; }
fail() {
	echo "FAIL: $*" >&2
	echo "-- sulky.log (tail)" >&2
	tail -30 "$HOMEDIR/.sulky/logs/sulky.log" 2>/dev/null >&2 || true
	exit 1
}
# wait_for <what> <command…>: up to 20 s for the command to succeed.
wait_for() {
	local what=$1
	shift
	for _ in $(seq 1 100); do
		if "$@" >/dev/null 2>&1; then return 0; fi
		sleep 0.2
	done
	fail "$what"
}
shims() { pgrep -f "sulky (t)?shim" | sort | tr '\n' ' '; }
main_pid() { as systemctl --user show -p MainPID --value sulky; }
daemon_up() { as sulky status; }
has_approval() { as sulky inbox | grep -q APPROVAL; }
two_shims() { [ "$(pgrep -fc "sulky (t)?shim")" -ge 2 ]; }
# restarted <old pid>: systemd runs the daemon under another pid
restarted() {
	local p
	p=$(main_pid)
	[ -n "$p" ] && [ "$p" != 0 ] && [ "$p" != "$1" ]
}

step "the user manager runs from boot (linger)"
wait_for "no user manager for $U" test -S "/run/user/$UID_/bus"

step "sulky from the dist archive, a project with the fake agent"
install -d -o "$U" -g "$U" "$HOMEDIR/bin" "$HOMEDIR/.sulky" "$HOMEDIR/repo"
install -o "$U" -g "$U" -m 0755 /check/sulky /check/fakeagent "$HOMEDIR/bin/"
as git -C "$HOMEDIR/repo" init -q -b main
as git -C "$HOMEDIR/repo" -c user.email=t@t -c user.name=t commit -q --allow-empty -m init
cat >"$HOMEDIR/.sulky/config.toml" <<EOF
[harness.fake]
command = ["$HOMEDIR/bin/fakeagent"]
auth = "provider"

[project.p]
harness = "fake"
run = "sleep 3600"

[[project.p.repo]]
name = "app"
path = "$HOMEDIR/repo"
EOF
chown "$U:$U" "$HOMEDIR/.sulky/config.toml"

step "sulky install writes, verifies and starts the unit"
as sulky install
test -f "$UNIT" || fail "no $UNIT"
head -1 "$UNIT" | grep -q '^# Written by `sulky install`' || fail "the unit lacks sulky's first line"
grep -q "^KillMode=process" "$UNIT" || fail "the unit lacks KillMode=process"
grep -q "^Restart=on-failure" "$UNIT" || fail "the unit lacks Restart=on-failure"
out=$(as systemd-analyze --user verify "$UNIT" 2>&1) || fail "systemd-analyze verify: $out"
[ -z "$out" ] || fail "systemd-analyze verify says: $out"
wait_for "the unit is not active" as systemctl --user is-active sulky
wait_for "the daemon does not answer" daemon_up
doc=$(as sulky doctor 2>&1 || true)
grep -q "started by systemd" <<<"$doc" || fail "doctor: $doc"

step "a session waiting for an approval and a terminal"
as sulky s start p PERMIT >/dev/null
wait_for "no approval in the inbox" has_approval
as sulky ws run p -d >/dev/null
wait_for "no shim and terminal shim" two_shims
before=$(shims)
echo "   shims: $before"

step "systemctl --user restart sulky: the shims stay, the session reattaches"
as systemctl --user restart sulky
wait_for "the daemon is not back" daemon_up
[ "$(shims)" = "$before" ] || fail "shims changed: $before → $(shims)"
as sulky inbox | grep -q APPROVAL || fail "the approval is gone after the restart"

step "kill -9 of the daemon: Restart=on-failure brings it back"
pid=$(main_pid)
kill -9 "$pid"
wait_for "systemd did not restart the daemon" restarted "$pid"
wait_for "the daemon is not back" daemon_up
[ "$(shims)" = "$before" ] || fail "shims changed: $before → $(shims)"

step "a reinstall on a new binary restarts the daemon on it"
install -o "$U" -g "$U" -m 0755 /check/sulky-next "$HOMEDIR/bin/sulky"
pid=$(main_pid)
as sulky install
wait_for "the daemon is not back" daemon_up
[ "$(main_pid)" != "$pid" ] || fail "the daemon was not restarted"
[ "$(shims)" = "$before" ] || fail "shims changed: $before → $(shims)"
doc=$(as sulky doctor 2>&1 || true)
grep -q -- "-next (API" <<<"$doc" || fail "doctor: $doc"

step "the approval is still answerable"
ref=$(as sulky inbox | grep -o "sulky approve [a-z0-9]*:[0-9]*" | head -1 | cut -d' ' -f3)
[ -n "$ref" ] || fail "no approval to answer"
as sulky approve "$ref" >/dev/null

step "sulky uninstall stops the daemon, the shims stay; install reattaches"
as sulky uninstall
[ ! -e "$UNIT" ] || fail "the unit is still there"
! as systemctl --user is-active sulky >/dev/null 2>&1 || fail "the unit still runs"
[ "$(shims)" = "$before" ] || fail "shims changed: $before → $(shims)"
as sulky install
wait_for "the daemon is not back" daemon_up
as sulky status | grep -q "p" || fail "status: $(as sulky status)"

step "a hand-written sulky.service is refused by install and uninstall"
as sulky uninstall
printf '[Unit]\nDescription=mine\n[Service]\nExecStart=/bin/true\n' >"$UNIT"
chown "$U:$U" "$UNIT"
out=$(as sulky install 2>&1) && fail "install took a unit it did not write"
echo "$out" | grep -q "not written by" || fail "install: $out"
out=$(as sulky uninstall 2>&1) && fail "uninstall removed a unit it did not write"
echo "$out" | grep -q "not written by" || fail "uninstall: $out"
grep -q "Description=mine" "$UNIT" || fail "the hand-written unit was changed"
rm "$UNIT"

step "doctor warns while linger is off"
out=$(as sulky install 2>&1) || fail "install: $out"
wait_for "the daemon is not back" daemon_up
# As over SSH: a login session keeps the user manager (and the daemon)
# while linger is off; without one logind stops both at once.
su - "$U" -c "sleep 300" >/dev/null 2>&1 &
login=$!
has_session() { loginctl list-sessions --no-legend | grep -q " $U "; }
wait_for "no login session for $U" has_session
out=$(loginctl disable-linger "$U" 2>&1) || fail "loginctl disable-linger: $out"
linger_warned() { as sulky doctor 2>&1 | grep -q "linger is off"; }
for _ in $(seq 1 40); do linger_warned && break; sleep 0.2; done
linger_warned || fail "doctor does not warn about linger: $(as sulky doctor 2>&1)"
out=$(loginctl enable-linger "$U" 2>&1) || fail "loginctl enable-linger: $out"
kill "$login" 2>/dev/null || true

# The remote path: a second user, client, reaches sk's daemon only through
# an ssh -L forward of its Unix socket, as a Mac reaches a daemon on a
# host. Client and daemon share this machine, so their machine ids are
# equal and `sulky ws open` takes the local branch here; the remote branch
# (print instead of open) is covered by the unit tests of cmd/sulky.
C=client
CDIR=/tmp/client
CSOCK=$CDIR/sulky.sock
DSOCK=$HOMEDIR/.sulky/run/sulky.sock
SSHLOG=$CDIR/ssh.log
SSH_OPTS=(-N -o BatchMode=yes -o StrictHostKeyChecking=yes -o "UserKnownHostsFile=/home/$C/.ssh/sulky_known_hosts"
	-o ExitOnForwardFailure=yes)
# asc runs a command as client with nothing of sk's: no SULKY_HOME, its
# own HOME, sulky from /usr/local/bin.
asc() {
	runuser -u "$C" -- env -i HOME="/home/$C" USER="$C" LOGNAME="$C" PATH="/usr/local/bin:/usr/bin:/bin" "$@"
}
ascs() { asc SULKY_SOCKET="$CSOCK" "$@"; }

step "sshd runs with key auth only; client has no daemon and cannot reach sk's socket"
wait_for "the daemon is not back" daemon_up
wait_for "sshd does not run" systemctl is-active ssh
eff=$(sshd -T 2>&1) || fail "sshd -T: $eff"
for want in "passwordauthentication no" "kbdinteractiveauthentication no" "allowstreamlocalforwarding yes"; do
	grep -qx "$want" <<<"$eff" || fail "sshd does not have $want"
done
install -m 0755 /check/sulky /usr/local/bin/sulky
install -d -o "$C" -g "$C" -m 0700 "$CDIR"
! asc sulky status >/dev/null 2>&1 || fail "client reaches a daemon without the forward"
! asc sulky --socket "$DSOCK" status >/dev/null 2>&1 || fail "client reaches sk's socket directly"

step "as client: ssh -L forwards sk's daemon socket (key auth, known host key)"
asc ssh "${SSH_OPTS[@]}" -L "$CSOCK:$DSOCK" sk@localhost 2>"$SSHLOG" &
fwd=$!
for _ in $(seq 1 100); do
	[ -S "$CSOCK" ] && break
	kill -0 "$fwd" 2>/dev/null || break
	sleep 0.2
done
[ -S "$CSOCK" ] || fail "ssh -L did not forward: $(cat "$SSHLOG")"

step "as client over the forward (SULKY_SOCKET): status, log, doctor, a prompt"
out=$(ascs sulky status --json 2>&1) || fail "status: $out"
grep -q '"id": "p"' <<<"$out" || fail "status lists no project p: $out"
out=$(ascs sulky log -n 5 2>&1) || fail "log: $out"
n=$(grep -c . <<<"$out" || true)
[ "$n" -ge 1 ] && [ "$n" -le 5 ] || fail "log -n 5 printed $n lines: $out"
doc=$(ascs sulky doctor 2>&1 || true)
grep -q "started by systemd" <<<"$doc" || fail "doctor: $doc"
grep -q "^on .*, Debian" <<<"$doc" || fail "doctor names no host and os: $doc"
out=$(ascs sulky s prompt p "hello over the ssh forward" 2>&1) || fail "prompt: $out"
echoed() { grep -rqs --include=events.jsonl "echo: hello over the ssh forward" "$HOMEDIR/.sulky"; }
wait_for "the prompt did not reach the agent" echoed

step "as client with --socket instead of SULKY_SOCKET"
out=$(asc sulky --socket "$CSOCK" status --json 2>&1) || fail "status --socket: $out"
grep -q '"id": "p"' <<<"$out" || fail "status --socket lists no project p: $out"

step "path --save is refused over an overridden socket"
cfg=$(sha256sum "$HOMEDIR/.sulky/config.toml")
out=$(ascs sulky path --save 2>&1) && fail "path --save took an overridden socket: $out"
grep -q "refused with --socket or SULKY_SOCKET" <<<"$out" || fail "path --save: $out"
[ "$(sha256sum "$HOMEDIR/.sulky/config.toml")" = "$cfg" ] || fail "path --save changed config.toml"

step "ssh-guard ends its ssh once the lifeline's holder is killed (-9)"
GSOCK=$CDIR/guard-lifeline.sock
asc mkfifo "$CDIR/lifeline"
# The guard's open of the FIFO blocks until the holder opens it for writing.
asc sulky ssh-guard -- ssh "${SSH_OPTS[@]}" -L "$GSOCK:$DSOCK" sk@localhost <"$CDIR/lifeline" 2>>"$SSHLOG" &
guard=$!
sleep 3600 >"$CDIR/lifeline" &
holder=$!
disown "$holder" # its kill -9 below is meant: no job notice
guarded_ssh() { pgrep -f "^ssh .*$GSOCK" >/dev/null; }
wait_for "the guarded ssh does not forward (see $SSHLOG)" test -S "$GSOCK"
guarded_ssh || fail "no guarded ssh process"
kill -9 "$holder"
for _ in $(seq 1 25); do guarded_ssh || break; sleep 0.2; done
! guarded_ssh || fail "the guarded ssh outlived its lifeline by 5 s"
wait "$guard" || true
! pgrep -f "sulky ssh-guard" >/dev/null || fail "ssh-guard outlived its ssh"

step "the forward ends; client reaches no daemon again"
kill "$fwd" 2>/dev/null || true
pkill -f "^ssh .*$CSOCK" || true
wait "$fwd" || true
! pgrep -f "^ssh .*$CSOCK" >/dev/null || fail "ssh -L still runs"
! ascs sulky status >/dev/null 2>&1 || fail "client reaches the daemon without the forward"
rm -rf "$CDIR"

pkill -f "sulky (t)?shim" || true
echo "all Linux checks hold"

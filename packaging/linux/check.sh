#!/bin/bash
# The hand test's Linux items (docs/handtest.md, "System"), run by
# `make linux-systemd` as root inside the container of
# packaging/linux/systemd.Dockerfile: sulky from the `make dist` archive in /check,
# the fake agent as harness, everything as user sk under its systemd user
# manager. It also checks the Linux key store (systemd-creds where systemd
# supports it, the 0600 file store), the ssh-agent socket the unit passes to
# the daemon and `sulky doctor --credentials` against the host's sshd. The
# next steps reach that daemon as a second user, client, only through an
# ssh -L forward of its socket (SULKY_SOCKET, --socket), then as another
# machine (its own machine id) upload, download and clone through it, and
# check `sulky ssh-guard`. The last ones run the Mac app's host setup
# (board 117) over a real ssh control master. Exits non-zero at the first
# step that does not hold. The image's Debian is a build argument: on
# systemd before 256 (bookworm) the key store is the file store, and what
# needs OpenSSH's socket-activated agent is skipped with a printed line.
#
#   /check/sulky        the binary from the dist archive
#   /check/sulky-next   the same source with another version (a reinstall)
#   /check/fakeagent    the fake agent, built for this machine
#   /check/hostsetup/   the app's lines (packaging/linux/hostsetup)
#   /check/SHA256SUMS, the release archive   what `make dist` wrote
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
install -d -o "$U" -g "$U" "$HOMEDIR/bin" "$HOMEDIR/.sulky" "$HOMEDIR/repo" "$HOMEDIR/repo2"
install -o "$U" -g "$U" -m 0755 /check/sulky /check/fakeagent "$HOMEDIR/bin/"
for r in repo repo2; do
	as git -C "$HOMEDIR/$r" init -q -b main
	as git -C "$HOMEDIR/$r" -c user.email=t@t -c user.name=t commit -q --allow-empty -m init
done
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

[harness.keyed]
command = ["$HOMEDIR/bin/fakeagent"]
auth = "api_key"
key_env = "FAKE_KEY"

[project.k]
harness = "keyed"

[[project.k.repo]]
name = "app"
path = "$HOMEDIR/repo2"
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

# OpenSSH ships the socket-activated user agent (ssh-agent.socket, the
# %t/openssh_agent socket) from Debian 13's 9.x packaging on; without it
# sulky install finds no agent socket and the unit has no SSH_AUTH_SOCK.
SDV=$(systemctl --version | head -1 | cut -d' ' -f2)
SSHV=$(ssh -V 2>&1 | sed -n 's/^OpenSSH_\([0-9]*\.[0-9]*\).*/\1/p')
echo "   systemd $SDV, OpenSSH $SSHV"
if [ -e /usr/lib/systemd/user/ssh-agent.socket ]; then
	AGENT=1
	step "the unit passes the user's ssh-agent socket (OpenSSH's socket-activated one) to the daemon"
	grep -qx 'Environment=SSH_AUTH_SOCK=%t/openssh_agent' "$UNIT" || fail "the unit sets no SSH_AUTH_SOCK: $(cat "$UNIT")"
	tr '\0' '\n' <"/proc/$(main_pid)/environ" | grep -qx "SSH_AUTH_SOCK=/run/user/$UID_/openssh_agent" || fail "the daemon has no SSH_AUTH_SOCK"
else
	AGENT=0
	echo "skipped on systemd $SDV / openssh $SSHV: the unit passes the socket-activated ssh-agent (%t/openssh_agent), which this OpenSSH package does not ship; the unit must then carry no SSH_AUTH_SOCK"
	! grep -q '^Environment=SSH_AUTH_SOCK=' "$UNIT" || fail "the unit sets SSH_AUTH_SOCK without an agent socket: $(cat "$UNIT")"
fi

# systemd-creds --user needs systemd 256; before that sulky keeps API keys in
# 0600 files and says why (internal/keystore).
KEYS=$HOMEDIR/.sulky/keys
if [ "$SDV" -ge 256 ]; then
	step "an API key goes into systemd-creds (systemd $SDV): an encrypted 0600 file, never plain text"
	grep -q "key store .*systemd-creds" <<<"$doc" || fail "doctor names no systemd-creds key store: $doc"
	echo "sk-linux-key" | as sulky harness key set keyed >/dev/null || fail "harness key set"
	[ "$(stat -c %a "$KEYS")" = 700 ] || fail "the key folder is not 0700: $(stat -c %a "$KEYS")"
	[ "$(stat -c %a "$KEYS/keyed.cred")" = 600 ] || fail "the credential is not 0600"
	! grep -rq "sk-linux-key" "$KEYS" || fail "the key is in the key folder as plain text"
else
	step "an API key goes into a 0600 file (systemd $SDV has no systemd-creds --user), and doctor says why"
	grep -q "key store  *files in" <<<"$doc" || fail "doctor names no file key store: $doc"
	grep -q "systemd-creds is not usable here" <<<"$doc" || fail "doctor does not say why systemd-creds is not used: $doc"
	echo "sk-linux-key" | as sulky harness key set keyed >/dev/null || fail "harness key set"
	[ "$(stat -c %a "$KEYS")" = 700 ] || fail "the key folder is not 0700: $(stat -c %a "$KEYS")"
	[ "$(stat -c %a "$KEYS/keyed")" = 600 ] || fail "the key file is not 0600"
	[ "$(cat "$KEYS/keyed")" = "sk-linux-key" ] || fail "the key file holds $(cat "$KEYS/keyed")"
	! ls "$KEYS" | grep -q '\.cred$' || fail "a .cred file on a systemd without systemd-creds --user: $(ls "$KEYS")"
fi
as sulky harness ls | grep -q "keyed" || fail "harness ls"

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
# The login sessions of U; systemd 256 and later also list the user
# manager itself as a session of class manager, which is not one.
user_sessions() {
	local s c
	for s in $(loginctl list-sessions --no-legend | awk -v u="$U" '$3 == u { print $1 }'); do
		c=$(loginctl show-session "$s" -p Class --value 2>/dev/null)
		case "$c" in manager*) ;; *) echo "$s" ;; esac
	done
}
has_session() { [ -n "$(user_sessions)" ]; }
wait_for "no login session for $U" has_session
out=$(loginctl disable-linger "$U" 2>&1) || fail "loginctl disable-linger: $out"
linger_warned() { as sulky doctor 2>&1 | grep -q "linger is off"; }
for _ in $(seq 1 40); do linger_warned && break; sleep 0.2; done
linger_warned || fail "doctor does not warn about linger: $(as sulky doctor 2>&1)"
out=$(loginctl enable-linger "$U" 2>&1) || fail "loginctl enable-linger: $out"
# Ending su leaves its sleep, and the login session with it: end the
# session itself. Its end can restart the user manager, and the daemon with
# it, a moment later: the next steps start from a daemon that stays.
for sid in $(user_sessions); do
	out=$(loginctl terminate-session "$sid" 2>&1) || fail "loginctl terminate-session: $out"
done
kill "$login" 2>/dev/null || true
no_session() { ! has_session; }
wait_for "the login session of $U did not end" no_session
steady() {
	local p
	p=$(main_pid)
	daemon_up >/dev/null 2>&1 && sleep 1 && [ "$(main_pid)" = "$p" ] && daemon_up >/dev/null 2>&1
}
wait_for "the daemon did not settle after linger came back" steady

step "a session of the api_key harness runs with the key from the key store"
as sulky ws new k one "ENV:FAKE_KEY" >/dev/null || fail "ws new k"
key_seen() { grep -rqs --include=events.jsonl "FAKE_KEY=$1" "$HOMEDIR/.sulky"; }
wait_for "the session did not get the key" key_seen sk-linux-key

step "key_store = \"file\": the key is a 0600 file in the same folder"
# sulky install saved [daemon] path: the key goes into that table.
grep -q '^\[daemon\]' "$HOMEDIR/.sulky/config.toml" || fail "no [daemon] table in config.toml"
sed -i 's/^\[daemon\]$/[daemon]\nkey_store = "file"/' "$HOMEDIR/.sulky/config.toml"
kill -HUP "$(main_pid)"
files_store() { grep -q "key store  *files in" <<<"$(as sulky doctor 2>&1 || true)"; } # doctor exits 1 while a key is missing
for _ in $(seq 1 100); do files_store && break; sleep 0.2; done
files_store || fail "doctor does not name the file store: $(as sulky doctor 2>&1) $(cat "$HOMEDIR/.sulky/config.toml") $(tail -5 "$HOMEDIR/.sulky/logs/sulky.log")"
echo "sk-file-key" | as sulky harness key set keyed >/dev/null || fail "harness key set (file store)"
[ "$(stat -c %a "$KEYS/keyed")" = 600 ] || fail "the key file is not 0600"
[ "$(cat "$KEYS/keyed")" = "sk-file-key" ] || fail "the key file holds $(cat "$KEYS/keyed")"
as sulky ws new k two "ENV:FAKE_KEY" >/dev/null || fail "ws new k two"
wait_for "the session did not get the key from the file store" key_seen sk-file-key
# Like ssh with a private key: a key file others can read is refused, with the fix.
chmod 644 "$KEYS/keyed"
doc=$(as sulky doctor 2>&1 || true)
grep -q "chmod 600" <<<"$doc" || fail "doctor does not refuse a key file that others can read: $doc"
chmod 600 "$KEYS/keyed"

step "doctor --credentials: an ssh origin works once its key is in the agent"
# sk's own key is a passphrase-protected copy of client's, which sshd
# accepts for sk; sk's ssh trusts the host key; origin is a bare repository
# reached over ssh, as a forge would be.
install -d -o "$U" -g "$U" -m 0700 "$HOMEDIR/.ssh"
install -o "$U" -g "$U" -m 0600 /home/client/.ssh/id_ed25519 "$HOMEDIR/.ssh/id_ed25519"
as ssh-keygen -q -p -N secretpass -f "$HOMEDIR/.ssh/id_ed25519" >/dev/null
printf 'localhost %s\n' "$(cut -d' ' -f1,2 /etc/ssh/ssh_host_ed25519_key.pub)" >"$HOMEDIR/.ssh/known_hosts"
chown "$U:$U" "$HOMEDIR/.ssh/known_hosts"
as git init -q --bare -b main "$HOMEDIR/origin.git"
as git -C "$HOMEDIR/repo2" remote add origin "ssh://$U@localhost$HOMEDIR/origin.git"
cred() { as sulky doctor --credentials 2>&1 | grep -E "k/app" | head -1 || true; }
line=$(cred)
grep -q "^✗ *k/app *\(missing\|passphrase\)" <<<"$line" || fail "without the key in an agent the check should fail: $line"
if [ "$AGENT" = 1 ]; then
	printf '#!/bin/sh\necho secretpass\n' >"$HOMEDIR/askpass.sh"
	chown "$U:$U" "$HOMEDIR/askpass.sh"
	chmod 0755 "$HOMEDIR/askpass.sh"
	as env SSH_AUTH_SOCK="/run/user/$UID_/openssh_agent" SSH_ASKPASS="$HOMEDIR/askpass.sh" SSH_ASKPASS_REQUIRE=force \
		ssh-add "$HOMEDIR/.ssh/id_ed25519" </dev/null >/dev/null 2>&1 || fail "ssh-add"
	line=$(cred)
	grep -q "^✓ *k/app *ok" <<<"$line" || fail "with the key in the agent the check should pass: $line (agent: $(as env SSH_AUTH_SOCK=/run/user/$UID_/openssh_agent ssh-add -l 2>&1))"
else
	echo "skipped on systemd $SDV / openssh $SSHV: the passing half needs the socket-activated ssh-agent the daemon's unit points at"
fi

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

# ascr runs as client on what looks like another machine: its own
# /etc/machine-id in a private mount namespace, so the CLI's machine id
# differs from the daemon's and it takes the remote paths (uploads instead
# of local paths) as a Mac does.
echo 0123456789abcdef0123456789abcdef >"$CDIR/machine-id"
chmod 0444 "$CDIR/machine-id"
ascr() {
	unshare -m -- sh -c 'mid=$1 u=$2 sock=$3; shift 3; mount --bind "$mid" /etc/machine-id && exec runuser -u "$u" -- env -i HOME="/home/$u" USER="$u" LOGNAME="$u" PATH=/usr/local/bin:/usr/bin:/bin SULKY_SOCKET="$sock" "$@"' \
		sh "$CDIR/machine-id" "$C" "$CSOCK" "$@"
}

step "from another machine: --attach uploads a binary into .sulky/uploads (0600, out of git), the agent gets a link"
asc head -c 9437184 /dev/urandom >"$CDIR/big.bin" # 9 MiB: three chunks
chown "$C:$C" "$CDIR/big.bin"
out=$(ascr sulky s prompt p --attach "$CDIR/big.bin" "ATTACH" 2>&1) || fail "prompt --attach: $out"
up=$(ls "$HOMEDIR/repo/.sulky/uploads/" 2>/dev/null | grep -- '-big\.bin$' | head -1)
[ -n "$up" ] || fail "no upload in $HOMEDIR/repo/.sulky/uploads: $out"
[ "$(stat -c %a "$HOMEDIR/repo/.sulky/uploads/$up")" = 600 ] || fail "upload mode is $(stat -c %a "$HOMEDIR/repo/.sulky/uploads/$up")"
[ "$(stat -c %a "$HOMEDIR/repo/.sulky/uploads")" = 700 ] || fail "uploads folder mode is $(stat -c %a "$HOMEDIR/repo/.sulky/uploads")"
[ "$(sha256sum <"$HOMEDIR/repo/.sulky/uploads/$up")" = "$(sha256sum <"$CDIR/big.bin")" ] || fail "the upload differs from the file sent"
[ -z "$(as git -C "$HOMEDIR/repo" status --porcelain)" ] || fail "git sees the upload: $(as git -C "$HOMEDIR/repo" status --porcelain)"
linked() { grep -rqs --include=events.jsonl "link:$up" "$HOMEDIR/.sulky"; }
wait_for "the agent got no link to $up" linked

step "from another machine: ws get downloads it back byte for byte"
out=$(cd "$CDIR" && ascr sulky ws get p ".sulky/uploads/$up" -o "$CDIR/back.bin" 2>&1) || fail "ws get: $out"
[ "$(sha256sum <"$CDIR/back.bin")" = "$(sha256sum <"$CDIR/big.bin")" ] || fail "ws get brought back other bytes"

step "from another machine: project clone clones on the daemon's machine and adds the project"
as git init -q --bare -b main "$HOMEDIR/upstream.git"
as git clone -q "$HOMEDIR/upstream.git" "$HOMEDIR/seed" 2>/dev/null
as git -C "$HOMEDIR/seed" -c user.email=t@t -c user.name=t commit -q --allow-empty -m seed
as git -C "$HOMEDIR/seed" push -q origin main
out=$(ascr sulky project clone "file://$HOMEDIR/upstream.git" --id cloned 2>&1) || fail "project clone: $out"
[ -d "$HOMEDIR/src/upstream/.git" ] || fail "no clone in $HOMEDIR/src/upstream: $out"
out=$(ascr sulky project ls 2>&1) || fail "project ls: $out"
grep -q cloned <<<"$out" || fail "the clone is not a project: $out"
ascr sulky project rm cloned >/dev/null 2>&1 || true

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

# The app's host setup (board 117), over a real control master. The lines
# and argument lists in /check/hostsetup are what macos/SulkyKit's
# HostSetupPlan and SSHCommand produce (HostSetupTests fails when they
# drift), so this runs what the app sends: the check, the copy by a rename,
# `sulky install` through the login shell, linger. The host is sk's
# account; client plays the Mac.
HS=/check/hostsetup
CTL=$CDIR/cm
LOCALBIN=$HOMEDIR/.local/bin
VER=$(/check/sulky --version | head -1 | awk '{print $NF}')
case "$(uname -m)" in x86_64) HARCH=amd64 ;; aarch64) HARCH=arm64 ;; *) HARCH=$(uname -m) ;; esac
ASSET=sulky-$VER-linux-$HARCH.tar.gz
mapfile -t MASTER <"$HS/master.args"
mapfile -t CLIENT <"$HS/client.args"
[ "${MASTER[2]}" = "$CTL" ] && [ "${CLIENT[${#CLIENT[@]}-3]}" = "$CTL" ] || fail "hostsetup/*.args name another control path than $CTL"
if [ "${SSHV%%.*}" -lt 9 ] || { [ "${SSHV%%.*}" -eq 9 ] && [ "${SSHV#*.}" -lt 6 ]; }; then
	# ForkAfterAuthentication is OpenSSH 9.6's name for -f's behaviour;
	# older ssh rejects it, and `-N` without `-f` never forks anyway.
	echo "   OpenSSH $SSHV: the master runs without ForkAfterAuthentication=no (it never forks here; the option is new in 9.6)"
	kept=()
	for ((i = 0; i < ${#MASTER[@]}; i++)); do
		if [ "${MASTER[i]}" = -o ] && [ "${MASTER[i + 1]}" = ForkAfterAuthentication=no ]; then
			((i++))
			continue
		fi
		kept+=("${MASTER[i]}")
	done
	MASTER=("${kept[@]}")
fi
# mux <command>: one command on the host through the master, as the app's
# SSHExec runs it; mux_op <ssh -O …>: a control operation.
mux() { asc ssh "${CLIENT[@]}" "$1"; }
mux_op() { asc ssh "${CLIENT[@]:0:${#CLIENT[@]}-2}" "$@" -- "${CLIENT[${#CLIENT[@]}-1]}"; }
fact() { grep "^$1=" <<<"$2" | head -1 | cut -d= -f2-; }

step "host setup: a control master as the app starts it, clients in its shape (-F none, BatchMode, ControlMaster=no)"
! mux "true" >/dev/null 2>&1 || fail "a client ran a command without a master"
asc ssh "${MASTER[@]}" 2>"$CDIR/master.log" &
master=$!
for _ in $(seq 1 100); do
	[ -S "$CTL" ] && break
	kill -0 "$master" 2>/dev/null || break
	sleep 0.2
done
[ -S "$CTL" ] || fail "the master has no control socket: $(cat "$CDIR/master.log")"
out=$(mux_op -O check 2>&1) || fail "-O check: $out"
grep -q "Master running" <<<"$out" || fail "-O check: $out"
WORK=$(mktemp -d)

step "host setup: the check reports the host (Linux, user, home, no binary, linger on)"
out=$(mux "$(cat "$HS/check.sh")" 2>&1) || fail "the check: $out"
echo "$out" | sed 's/^/   /'
[ "$(fact uname "$out")" = "Linux $(uname -m)" ] || fail "uname: $out"
[ "$(fact user "$out")" = "$U" ] && [ "$(fact home "$out")" = "$HOMEDIR" ] || fail "user/home: $out"
[ -z "$(fact bin "$out")" ] || fail "the check found a binary before any copy: $out"
[ "$(fact linger "$out")" = yes ] || fail "linger: $out"
# A bare ssh command has the sshd's PATH: ~/.local/bin is not on it (only
# the person's own `ssh host sulky` needs it), /usr/local/bin is.
[ "$(fact onpath "$out")" = no ] || fail "onpath: $out"
[ "$(fact path "$out")" = /usr/local/bin/sulky ] || fail "path: $out"

step "host setup: a binary of another version is there, the check reports it (the update's starting point)"
mux "$(cat "$HS/copy.sh")" </check/sulky-next || fail "copy of the older binary"
out=$(mux "$(cat "$HS/check.sh")" 2>&1) || fail "the check: $out"
[ "$(fact bin "$out" | awk '{print $NF}')" = "$VER-next" ] || fail "the check sees another binary than $VER-next: $out"

step "host setup: the release archive is checked against SHA256SUMS, as the app checks its download"
[ -f "/check/$ASSET" ] || fail "no $ASSET in /check: $(ls /check)"
[ "$(grep -c " $ASSET\$" /check/SHA256SUMS)" = 1 ] || fail "SHA256SUMS has no single line for $ASSET: $(cat /check/SHA256SUMS)"
(cd /check && grep " $ASSET\$" SHA256SUMS | sha256sum -c - >/dev/null) || fail "the archive does not match SHA256SUMS"
cp "/check/$ASSET" "$WORK/bad.tar.gz"
echo tampered >>"$WORK/bad.tar.gz"
want=$(grep " $ASSET\$" /check/SHA256SUMS | cut -d' ' -f1)
[ "$(sha256sum <"$WORK/bad.tar.gz" | cut -d' ' -f1)" != "$want" ] || fail "a tampered archive has the release's digest"
tar -xzOf "/check/$ASSET" "sulky-$VER-linux-$HARCH/sulky" >"$WORK/sulky" || fail "the archive does not hold sulky-$VER-linux-$HARCH/sulky"

step "host setup: the copy puts the binary in ~/.local/bin by a rename (no sulky.new left), replacing the older one"
mux "$(cat "$HS/copy.sh")" <"$WORK/sulky" || fail "copy"
[ "$(as "$LOCALBIN/sulky" --version | awk '{print $NF}')" = "$VER" ] || fail "~/.local/bin/sulky is $(as "$LOCALBIN/sulky" --version), not $VER"
[ ! -e "$LOCALBIN/sulky.new" ] || fail "sulky.new is left"
[ "$(stat -c %a "$LOCALBIN/sulky")" = 755 ] || fail "the binary is mode $(stat -c %a "$LOCALBIN/sulky")"
[ "$(sha256sum <"$LOCALBIN/sulky")" = "$(sha256sum <"$WORK/sulky")" ] || fail "the copy differs from the archive's binary"
out=$(mux "$(cat "$HS/check.sh")" 2>&1) || fail "the check: $out"
[ "$(fact bin "$out" | awk '{print $NF}')" = "$VER" ] || fail "the check after the copy: $out"

step "host setup: a cut transfer fails, removes sulky.new and keeps the binary that ran before"
before_sum=$(sha256sum <"$LOCALBIN/sulky")
! head -c 1000 "$WORK/sulky" | mux "$(cat "$HS/copy.sh")" 2>/dev/null || fail "a truncated binary was installed"
[ "$(sha256sum <"$LOCALBIN/sulky")" = "$before_sum" ] || fail "a cut transfer replaced the binary"
[ ! -e "$LOCALBIN/sulky.new" ] || fail "sulky.new is left after a failed copy"

step "host setup: sulky install through the login shell saves the login PATH as [daemon] path"
# A bare ssh command and a login shell differ by what ~/.profile adds.
MARK=$HOMEDIR/login-marker/bin
install -d -o "$U" -g "$U" "$HOMEDIR/login-marker" "$MARK"
echo "export PATH=\"$MARK:\$PATH\"" >>"$HOMEDIR/.profile"
bare=$(mux 'printf %s "$PATH"')
login=$(mux "\"\$SHELL\" -lc 'printf %s \"\$PATH\"'")
case ":$bare:" in *":$MARK:"*) fail "a bare ssh command has the marker in its PATH: $bare" ;; esac
case ":$login:" in *":$MARK:"*) ;; *) fail "the login shell has no marker in its PATH: $login" ;; esac
old=$(main_pid)
out=$(mux "$(cat "$HS/install.sh")" 2>&1) || fail "install: $out"
echo "$out" | sed 's/^/   /'
wait_for "the daemon is not back" daemon_up
[ "$(main_pid)" != "$old" ] || fail "the daemon was not restarted"
[ "$(readlink "/proc/$(main_pid)/exe")" = "$LOCALBIN/sulky" ] || fail "the daemon does not run $LOCALBIN/sulky: $(readlink "/proc/$(main_pid)/exe")"
saved=$(sed -n '/^\[daemon\]/,/^\[/p' "$HOMEDIR/.sulky/config.toml" | sed -n "s/^path *= *[\"']\(.*\)[\"'].*$/\1/p")
[ "$saved" = "$login" ] || fail "[daemon] path is not the login shell's PATH: $saved (login: $login); config.toml: $(cat "$HOMEDIR/.sulky/config.toml")"
grep -q "$MARK" "$HOMEDIR/.sulky/config.toml" || fail "config.toml has no marker"
as sulky path | grep -qx "configured: $login" || fail "the daemon's PATH for harnesses is not the login shell's: $(as sulky path)"
doc=$(as sulky doctor 2>&1 || true)
grep -q -- "$VER (API" <<<"$doc" || fail "doctor does not name the daemon's new version $VER: $doc"

step "host setup: the check reports linger off once it is off, and on again after"
# As in the app: a session holds the user manager while linger is off.
mkfifo "$CDIR/hold"
chown "$C:$C" "$CDIR/hold"
mux 'cat >/dev/null' <"$CDIR/hold" &
hold=$!
sleep 3600 >"$CDIR/hold" &
holder=$!
disown "$holder"
wait_for "no login session for $U" has_session
out=$(loginctl disable-linger "$U" 2>&1) || fail "loginctl disable-linger: $out"
out=$(mux "$(cat "$HS/check.sh")" 2>&1) || fail "the check: $out"
[ "$(fact linger "$out")" = no ] || fail "linger is off but the check says: $out"
out=$(loginctl enable-linger "$U" 2>&1) || fail "loginctl enable-linger: $out"
out=$(mux "$(cat "$HS/check.sh")" 2>&1) || fail "the check: $out"
[ "$(fact linger "$out")" = yes ] || fail "linger is on again but the check says: $out"
kill "$holder" 2>/dev/null || true
wait "$hold" || true
daemon_up >/dev/null || fail "the daemon went away with the session"

step "host setup: stopping the master removes its control socket"
out=$(mux_op -O exit 2>&1) || fail "-O exit: $out"
wait "$master" || true
[ ! -S "$CTL" ] || fail "the control socket is still there"
! pgrep -f "^ssh .*-S $CTL" >/dev/null || fail "the master still runs"
! mux "true" >/dev/null 2>&1 || fail "a client ran a command without the master"
rm -rf "$CDIR" "$WORK"

pkill -f "sulky (t)?shim" || true
echo "all Linux checks hold"

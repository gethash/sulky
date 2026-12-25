# sulky on Linux

sulky's Linux tier is headless: the daemon, the CLI and the TUI run on a Linux machine (a server, a VM, a box under the desk) as a systemd user unit, and you reach them over SSH, from a terminal or from the macOS app. There is no Linux GUI. The first tier uses each harness's subscription login and sends notifications through [ntfy](https://ntfy.sh).

## Requirements

- Linux with systemd (a user manager: `systemctl --user` works in your SSH login), on amd64 or arm64. The binary is static (no cgo), so the C library does not matter.
- git 2.31 or later.
- The harnesses you want, installed and logged in for your user, as in the [requirements in getting started](getting-started.md#requirements): Node.js with `npx` for Claude Code and Codex, `opencode`, `agy`.

## Install

Each release has `sulky-<version>-linux-amd64.tar.gz`, `sulky-<version>-linux-arm64.tar.gz` and `SHA256SUMS` (`uname -m` says `x86_64` for amd64, `aarch64` for arm64). They ship with each published release; to build them yourself, run `make dist` on any machine with Go, or take them from a CI run's `linux-archives` artifact.

```bash
v=v0.3.0 arch=amd64
curl -fLO https://github.com/gethash/sulky/releases/download/$v/sulky-$v-linux-$arch.tar.gz
curl -fLO https://github.com/gethash/sulky/releases/download/$v/SHA256SUMS
sha256sum --ignore-missing -c SHA256SUMS
tar -xzf sulky-$v-linux-$arch.tar.gz
sudo install -m 755 sulky-$v-linux-$arch/sulky /usr/local/bin/sulky
sulky --version
```

Put the binary on the `PATH` that a plain `ssh host <command>` sees, such as `/usr/local/bin`: the app runs `ssh -t <host> sulky ws term …`, and a non-interactive SSH command reads neither `~/.profile` nor, on most distributions, the part of `~/.bashrc` that adds `~/.local/bin`.

Then, logged in over SSH (or on the console) as the user the agents should run as, from a shell where `npx`, `claude` and your other harnesses work:

```bash
sulky install
```

`sulky install`:

- writes `~/.config/systemd/user/sulky.service` (under `$XDG_CONFIG_HOME` if set), which runs `sulky daemon --log` with `Restart=on-failure` and `KillMode=process`;
- runs `systemctl --user daemon-reload`, `enable` and `restart` for it;
- saves this shell's `PATH` as `[daemon] path` in `~/.sulky/config.toml`, so the daemon finds `npx`, `node` and the harnesses (systemd's own `PATH` is minimal);
- says when linger is off (see below).

It refuses a `sulky.service` it did not write (one without its first line, `# Written by sulky install…`); `sulky uninstall` leaves such a unit alone too. A `SULKY_HOME` set in the shell goes into the unit.

`KillMode=process` is what keeps sessions alive: stopping or restarting the unit ends the daemon only, never the shims it started, and the next daemon reattaches them. Without it systemd would end every agent with the daemon.

### Keep running after logout

systemd stops your user manager, and with it the daemon and every session, when your last login session ends: when you close the last SSH connection. Linger keeps it running:

```bash
loginctl enable-linger            # sudo loginctl enable-linger $USER where polkit does not allow it
loginctl show-user $USER --property=Linger   # Linger=yes
```

With linger the unit also starts at boot, before anyone logs in. `sulky doctor` warns while linger is off.

### Check it

```bash
sulky doctor                      # daemon started by systemd (sulky install), linger, PATH, git, harnesses, ntfy, leftover sessions
systemctl --user status sulky
tail -f ~/.sulky/logs/sulky.log   # the daemon's log, as on macOS
journalctl --user -u sulky        # systemd's record of starts, stops and exit codes
```

The daemon writes its own log to `~/.sulky/logs/sulky.log` (rotated at 10 MB on start), the same file as on macOS, so the [troubleshooting guide](troubleshooting.md) holds on both. The journal only has what systemd itself says about the unit.

### Update and uninstall

Replace the binary and run `sulky install` again: it restarts the unit on the new binary. Running sessions keep running; they stay on their old shim until they end or are reclaimed (`sulky doctor` lists them).

`sulky uninstall` stops and disables the unit and removes its file. Sessions keep running in their shims without a daemon; `sulky install` brings one back for them, `pkill -f "sulky shim"` ends them. `~/.sulky` stays until you delete it.

## Harness logins

The first Linux tier uses each harness's subscription login, done once in that harness's own command line tool on the Linux machine (they print a URL or code to finish the login in a browser elsewhere):

- **Claude Code:** `claude`, then `/login`. sulky finds the login in `~/.claude/.credentials.json`.
- **Codex:** its command line tool's `codex login` (`npm install -g @openai/codex`; sulky itself runs Codex through `npx`). The login is `~/.codex/auth.json`.
- **OpenCode:** `opencode auth login`, kept in `~/.local/share/opencode/auth.json`.
- **Antigravity CLI:** `agy acp --login`. Where `agy` keeps its login on Linux is not known yet, so `sulky doctor` does not check it there.

`auth = "api_key"` does not work on Linux yet: sulky keeps API keys only in the macOS keychain, and a session of such a harness fails with a message that says so. Forge tokens likewise cannot be stored with `sulky forge login`: for GitHub log in with GitHub CLI (`gh auth login`, which sulky asks with `gh auth token`), or give the daemon the forge's environment variable (`GH_TOKEN`, `GITLAB_TOKEN`, `FORGEJO_TOKEN`) through a drop-in, `systemctl --user edit sulky`:

```ini
[Service]
Environment=GITLAB_TOKEN=glpat-…
```

## Notifications: ntfy

There is no desktop to notify on a headless machine. sulky sends what enters the inbox to an ntfy topic, which the ntfy app on your phone or Mac subscribes to:

```toml
# ~/.sulky/config.toml
[notify]
ntfy_url = "https://ntfy.sh/sulky-<a long random string>"
# ntfy_details = true   # also send the agent's text and commands
```

Anyone who knows a topic's name on ntfy.sh can read it, so make it long and random, or run your own ntfy server. Without `ntfy_details` only the state ("needs approval") leaves the machine. `sulky notify test` sends a test notification and says what happened. The rules for when sulky notifies are in [the harnesses guide](harnesses.md#notifications). The macOS app connected over SSH (below) shows notifications on the Mac as well.

## Access over SSH

The daemon opens no network port; everything goes through its socket `~/.sulky/run/sulky.sock`, and SSH brings you to it.

### The TUI and the CLI on the Linux machine

`-t` gives the TUI a terminal:

```bash
ssh -t host sulky ui
ssh host sulky inbox
ssh -t host sulky ws term shop/header shell   # a workspace's terminal; Ctrl-] detaches
```

### The CLI or TUI on your own machine

The CLI or TUI on your own machine against the remote daemon, through a socket forward (the [harnesses guide](harnesses.md#remote-use) has the details). Use the absolute remote path:

```bash
mkdir -p /tmp/skr/run
ssh -N -L /tmp/skr/run/sulky.sock:/home/<you>/.sulky/run/sulky.sock host &
SULKY_HOME=/tmp/skr sulky ui
```

### The macOS app

In Settings › Daemon turn on “Use an external daemon” and enter the host (anything `ssh` accepts, such as an alias from `~/.ssh/config`) and the remote socket (default `~/.sulky/run/sulky.sock`). The app then:

- asks the host for `$HOME` (`ssh host 'printf %s "$HOME"'`) when the socket path starts with `~/`;
- runs `ssh -N -L <local socket>:<remote socket> host`, with the local end at `/tmp/sulky-<uid>-<host>.sock`, and connects to it; a forward that ends is started again;
- opens workspace terminals with `ssh -t host sulky ws term …` in Terminal.app.

What the remote side needs for that:

- Key or agent login: the app runs ssh with `BatchMode=yes`, so it never asks for a password or passphrase, nor to accept an unknown host key. Connect once with `ssh host` in a terminal first.
- sshd allows socket forwarding (`AllowStreamLocalForwarding`, on by default; `DisableForwarding` off).
- The daemon is running (`sulky install`, with linger) and its socket is at the path you entered.
- `sulky` on the `PATH` of a non-interactive SSH command (see [Install](#install)).
- An app and a daemon of the same API version (`sulky doctor` on both sides).

## Restarts and shutdowns

Sessions survive a restart of the daemon (`systemctl --user restart sulky`, a crash, an update). A reboot ends them: when the daemon comes back, a session that ended within two minutes before the shutdown shows as stopped with the system, not as an error. sulky reads the shutdowns from `/var/log/wtmp`, which systemd writes on most distributions, or from wtmpdb's `/var/lib/wtmpdb/wtmp.db` on systems that keep only that (Debian 13 and later may, openSUSE does).

## Not supported yet

- A Linux GUI; desktop notifications over D-Bus.
- API keys (`auth = "api_key"`) and `sulky forge login` (no key store; Secret Service rarely runs headless).
- Telling a logout from a crash: without linger a logout ends every session, and those show as errors.
- Checking Antigravity's login on Linux.
- Other init systems: elsewhere run `sulky daemon --log` from your own service manager, and stop only the daemon's process, never its process group.

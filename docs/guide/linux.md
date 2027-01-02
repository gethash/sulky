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
install -D -m 755 sulky-$v-linux-$arch/sulky ~/.local/bin/sulky
sulky --version
```

No administrator is needed: `~/.local/bin` (or `/usr/local/bin`, if you prefer) is fine, since `sulky install` writes the binary's absolute path into the unit and the macOS app runs its own `sulky` on the Mac. Only your own `ssh -t host sulky ui` needs `sulky` on the `PATH` of a non-interactive SSH command, which on most distributions does not include `~/.local/bin`; write `ssh -t host '~/.local/bin/sulky ui'` there, or use the TUI on your own machine ([below](#the-cli-or-tui-on-your-own-machine)).

Then, logged in over SSH (or on the console) as the user the agents should run as, from a shell where `npx`, `claude` and your other harnesses work:

```bash
sulky install
```

`sulky install`:

- writes `~/.config/systemd/user/sulky.service` (under `$XDG_CONFIG_HOME` if set), which runs `sulky daemon --log` with `Restart=on-failure` and `KillMode=process`;
- runs `systemctl --user daemon-reload`, `enable` and `restart` for it;
- saves this shell's `PATH` as `[daemon] path` in `~/.sulky/config.toml`, so the daemon finds `npx`, `node` and the harnesses (systemd's own `PATH` is minimal);
- puts your ssh agent's socket into the unit when one is running, so pushes over ssh find your keys ([below](#push-credentials));
- says when linger is off (see below).

It refuses a `sulky.service` it did not write (one without its first line, `# Written by sulky install…`); `sulky uninstall` leaves such a unit alone too. A `SULKY_HOME` set in the shell goes into the unit.

`KillMode=process` is what keeps sessions alive: stopping or restarting the unit ends the daemon only, never the shims it started, and the next daemon reattaches them. Without it systemd would end every agent with the daemon.

### Keep running after logout

systemd stops your user manager, and with it the daemon and every session, when your last login session ends: when you close the last SSH connection. Linger keeps it running:

```bash
loginctl enable-linger            # where polkit does not allow it, an administrator runs sudo loginctl enable-linger <you> once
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
- **Antigravity CLI:** `agy acp --login`: it prints a Google link, the page it leads to shows a code, and you paste the code back, so it works over `ssh -t`. Without a D-Bus session bus (a server) `agy` keeps the login in `~/.gemini/antigravity-cli/antigravity-oauth-token`, which `sulky doctor` checks; a Linux desktop whose keyring holds it is not seen, so `doctor` may name it missing (a warning only).

The Mac app can run the login on the host for you (`ssh -t host <command>`): `harness.list` names each harness's login command (`login_command`, [configuration](../reference/configuration.md#harnessname)); Claude Code, Codex, OpenCode and Antigravity each have one.

## API keys and forge tokens

`auth = "api_key"` (`sulky harness key set <harness>`) and `sulky forge login` work on Linux. The daemon keeps the secrets in a key store on the host, chosen by `[daemon] key_store` (default `auto`):

- **systemd-creds**, when `systemd-creds --user` really works on the host (systemd 256 or later, and a user manager: sulky tries it once with a dummy value). Each secret is one file, `~/.sulky/keys/<account>.cred`, encrypted by systemd for your user, so a copy of the folder (a backup, a stolen disk) gives nothing away.
- **a plain file** otherwise: `~/.sulky/keys/<account>`, the folder mode 0700 and the files 0600, written atomically. Where group or others can read the folder or a file, sulky refuses to use it and prints the `chmod` to run, as ssh does for a private key.

`sulky doctor` shows which one is in use. Both protect against other users of the machine, and a copy of the folder for systemd-creds. Neither protects against a process of your own user, which can read the files or run `systemd-creds` itself. That is no less than the macOS keychain gives against processes of the same user. Anyone who can read your home as you has your keys.

Set `key_store = "file"` under `[daemon]` to stay on files even where systemd-creds works, or `"systemd-creds"` to insist on it (an error, not a silent fallback, where it does not work). Existing keys do not move when the store changes; set them again. With `auto`, a key already in a file stays readable after systemd-creds starts to work, and setting it again moves it. Secret Service (GNOME Keyring, KWallet) is not used: it rarely runs on a headless host.

Forge tokens have more places to come from, in this order: the key store, the forge's environment variable (`GH_TOKEN` or `GITHUB_TOKEN` for github.com, `GH_ENTERPRISE_TOKEN` or `GITHUB_ENTERPRISE_TOKEN` for a GitHub Enterprise `api_url`, `GITLAB_TOKEN`, `FORGEJO_TOKEN`) in the daemon's environment, and for GitHub the GitHub CLI's login (`gh auth login`, which sulky asks with `gh auth token`). An environment variable goes into the daemon through a drop-in, `systemctl --user edit sulky`:

```ini
[Service]
Environment=GITLAB_TOKEN=glpat-…
```

## Push credentials

Pushes and fetches run in the daemon, as you, with your `~/.ssh/config` and git's credential helpers. Over ssh the daemon needs a key without a passphrase or an agent that holds the key, and a systemd user service does not get your login shell's agent. `sulky install` therefore looks for your user agent's socket in `$XDG_RUNTIME_DIR`, in this order, and writes the first that exists into the unit as `Environment=SSH_AUTH_SOCK=%t/<socket>`:

1. `ssh-agent.socket`
2. `gcr/ssh` (GNOME)
3. `keyring/ssh` (GNOME Keyring)
4. `gnupg/S.gpg-agent.ssh` (GnuPG's ssh emulation)
5. `openssh_agent` (OpenSSH 9.4 and later: `systemctl --user enable --now ssh-agent`, or already socket-activated on Debian 13)

When there is none, install says what to start: `systemctl --user enable --now ssh-agent` where the distribution ships that unit, and `ssh-add` for your key, once per boot; then run `sulky install` again. sulky never takes an agent forwarded from another machine (`ssh -A`), and the Mac app does not forward yours: the keys the daemon pushes with live on the host.

To see whether a push would find its credentials, without pushing:

```bash
sulky doctor --credentials
```

For each git repository of each project it runs `git ls-remote origin` with every prompt switched off (`GIT_TERMINAL_PROMPT=0`, `ssh -o BatchMode=yes` besides whatever ssh command you configured, no askpass program) and a 20 second limit, and reports `ok`, `missing` (no key, token or login), `passphrase` (ssh named a key that needs one), `unreachable` (no answer, an unknown host key, no such repository) or `no_origin`, with git's own line. ssh says `Permission denied (publickey)` both for a missing key and for one with a passphrase that no agent holds, so check `ssh-add -l` when `missing` surprises you. It talks to the network, so it runs only when you ask.

## Notifications: ntfy

There is no desktop to notify on a headless machine. sulky sends what enters the inbox to an ntfy topic, which the ntfy app on your phone or Mac subscribes to:

```toml
# ~/.sulky/config.toml
[notify]
ntfy_url = "https://ntfy.sh/sulky-<a long random string>"
# ntfy_details = true   # also send the agent's text and commands
```

Anyone who knows a topic's name on ntfy.sh can read it, so make it long and random, or run your own ntfy server. Without `ntfy_details` only the state ("needs approval") leaves the machine. `sulky notify test` sends a test notification and says what happened. The rules for when sulky notifies are in [the harnesses guide](harnesses.md#notifications). The macOS app connected over SSH (below) shows notifications on the Mac as well.

A private ntfy server wants a token. `config.set_notify` takes it as the write-only `ntfy_token` (an empty string removes it); the daemon keeps it in its key store, under the account `notify:ntfy`, never in `config.toml`, and sends `Authorization: Bearer <token>`. It wins over user info in `ntfy_url`, which keeps working for servers that take basic auth. `config.notify` says only `ntfy_token_set`. The app's Settings › Notifications does all of it for a daemon on another machine: a generated topic (128 bits of randomness, base32, after `sulky-`), its QR code for the ntfy app, the token and a test.

Keys for harnesses and the tokens of forge accounts go to the host's key store the same way; in the app, Set Key… and Replace Key… name which store it is, and Log in on `<host>`… runs a harness's own login in a Terminal on the Mac through `ssh -t`.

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

Forward the daemon's socket and point the client at the local end with `SULKY_SOCKET` or `--socket` (the [harnesses guide](harnesses.md#remote-use) says what changes when the daemon runs elsewhere). Use the absolute remote path:

```bash
ssh -N -L /tmp/sk-devbox.sock:/home/<you>/.sulky/run/sulky.sock host &
SULKY_SOCKET=/tmp/sk-devbox.sock sulky ui
sulky --socket /tmp/sk-devbox.sock log -f
```

### The macOS app

In Settings › Daemon turn on “Use an external daemon” and enter the host (anything `ssh` accepts, such as an alias from `~/.ssh/config`) and the remote socket (default `~/.sulky/run/sulky.sock`). The app keeps an SSH connection of its own and talks to the daemon through it:

- One control master (`ssh -M -N`), run under the bundled `sulky ssh-guard`: it ends when the app quits, and also when the app is killed. It reads your `~/.ssh/config` (`HostName`, `User`, `Port`, `IdentityFile`, `IdentityAgent`, `ProxyJump`) but forwards nothing from it (`ClearAllForwardings=yes`, no agent or X11 forwarding) and never stays behind in the background (`ControlPersist=no`).
- Keys only, from your ssh agent or a key file without a passphrase: password and keyboard-interactive login are off, and the app never asks for a passphrase, a password or a one-time code. Put a key with a passphrase into the agent once (`ssh-add --apple-use-keychain ~/.ssh/id_ed25519`). For a security key (FIDO) the app shows a panel while it waits for your touch.
- Host keys are checked as `ssh` does. An unknown one shows ssh's own fingerprint in a sheet whose default is Cancel; compare it with `ssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub` on the host before Trust and Connect, which adds it to `~/.ssh/known_hosts`. Where your config says `StrictHostKeyChecking yes` the app keeps that and never asks: connect once with `ssh host` in a terminal. A changed host key is a hard stop, as in ssh; there is nothing to accept in the app.
- Through the master it adds the one socket forward (`-O forward`), with `~/` resolved by the host's `$HOME` and the local end under `/tmp/sulky-<uid>/` (mode 0700). Every other ssh call the app makes runs with `-F none` against the master.
- A connection that drops is tried again after 1, 2, 5, 10 and 30 seconds (±20 %), then every 30 seconds; after the Mac wakes or the network changes the app checks the connection first and restarts it only when it fails. A refused key, a passphrase, a PIN or a password stops the tries until you press Reconnect. The offline pane and Settings › Daemon show ssh's last line, the next try and Reconnect.
- Open in Terminal and Open TUI in Terminal run the app's own `sulky` on the Mac against the forward (`SULKY_SOCKET`), so the host needs no `sulky` on the `PATH` of a non-interactive SSH command. A TUI opened this way loses its socket when the app quits.

An agent such as 1Password's or Secretive's is named with `IdentityAgent` in `~/.ssh/config` for that host; the app's ssh reads it. With `ProxyJump` the jump hosts are reached by an ssh of their own that reads your config but none of the options above, which hold for the last hop only.

What the host needs:

- sshd with key login and your key in `~/.ssh/authorized_keys`.
- Socket forwarding allowed: `AllowStreamLocalForwarding` (yes by default) and `DisableForwarding` off; `sudo sshd -T | grep -i -e streamlocal -e disableforwarding` shows both.
- The daemon running (`sulky install`, with linger) with its socket at the path you entered.
- An app and a daemon whose API versions are compatible: each works with the other's API. The app never takes over a daemon on another machine: when they are not it names both versions and offers Update sulky on <host>…; Copy Update Steps copies the same commands for you to run there.

#### Set up or update sulky on the host from the app

Set up <host>… (Settings › Daemon, and the pane that says no sulky is running there) and Update sulky on <host>… (the version-mismatch pane) open a window with five steps, over the app's own ssh connection:

1. **Check:** `uname`, whether `sulky` is there and which version, whether linger is on.
2. **Download**, on the Mac: the Linux archive of the release that matches this app (`sulky-<tag>-linux-amd64.tar.gz` or `-arm64`) and the release's `SHA256SUMS`. The archive must match its line there before anything goes to the host; a second mismatch in a row ends the tries. A development build has no release, so the window points to Copy Update Steps.
3. **Copy** the binary to `~/.local/bin/sulky.new` and rename it over `~/.local/bin/sulky` (atomic, no sudo; a running daemon keeps its old file). From here on Cancel is gone.
4. **Install the service:** `sulky install` through your login shell on the host, which restarts the unit; sessions stay in their shims and the app reconnects. The app remembers the binary's absolute path.
5. **Keep it after logout:** only when linger is off, a `sudo loginctl enable-linger <user>` to copy. The app never runs it.

A step that fails shows the tool's own line; Retry starts at that step and does not download again. Closing the window ends nothing on the host. Settings › Daemon also shows the service and its linger, the key store and, after Check, whether a push finds its credentials for each project.

## Restarts and shutdowns

Sessions survive a restart of the daemon (`systemctl --user restart sulky`, a crash, an update). A reboot ends them: when the daemon comes back, a session that ended within two minutes before the shutdown shows as stopped with the system, not as an error. sulky reads the shutdowns from `/var/log/wtmp`, which systemd writes on most distributions, or from wtmpdb's `/var/lib/wtmpdb/wtmp.db` on systems that keep only that (Debian 13 and later may, openSUSE does).

## Not supported yet

- A Linux GUI; desktop notifications over D-Bus.
- Secret Service (GNOME Keyring, KWallet) as a key store.
- Telling a logout from a crash: without linger a logout ends every session, and those show as errors.
- From the Mac app: what has not been tried by hand against a real host yet, such as the login commands through Log in on <host> and VS Code or Zed over ssh ([open points](../open-points.md)).
- Other init systems: elsewhere run `sulky daemon --log` from your own service manager, and stop only the daemon's process, never its process group.

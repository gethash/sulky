# Troubleshooting

Where sulky keeps its files, and what to check when something does not work.

## Where things are

```
~/.sulky/
  config.toml                 projects and harnesses
  sulky.db                    state and index (SQLite)
  run/sulky.sock              API socket of the daemon
  run/s/<session>.sock        socket of each session shim
  run/t/                      terminal shim sockets
  sessions/<session>/         events.jsonl (full ACP log), shim.log, harness.stderr.log
  worktrees/<project>/<ws>/   git worktrees of the workspaces, one directory per repo
  logs/sulky.log              daemon log (launchd or systemd user service)
```

`SULKY_HOME` moves all of it. Keep that path short: macOS limits socket paths to 103 bytes, and the daemon refuses to start if the shim sockets would not fit.

## What to check

Start with `sulky doctor`: it checks the daemon, its `PATH`, git, Node.js and every harness, and prints a fix for each problem. It also names sessions that still run for a project no longer in `config.toml` (taken out by hand), with the `sulky s stop` that ends them.

| Symptom | What to check |
|---|---|
| `sulky status` cannot reach the daemon | Check the service that starts the daemon. For a CLI installation, use `systemctl --user status sulky.service` on Linux or `launchctl print gui/$(id -u)/local.sulky.daemon` on macOS. For an app-managed daemon, open Settings › Daemon. Check `~/.sulky/logs/sulky.log`. |
| a harness is "not installed" or `npx` is not found | `sulky path` shows the daemon's `PATH`; run `sulky path --save` from a shell where `npx`/`opencode` work; `sulky harness ls` shows what it finds |
| you need the daemon's log, also from another machine | `sulky log` prints its last lines through the daemon (secrets redacted); `sulky log -f` follows it until Ctrl-C. It needs a daemon started with `--log`, as `sulky install` and the app start it. |
| the app does not connect to a daemon on another machine | Settings › Daemon shows ssh's last line under Status. `ssh <host>` in Terminal shows the same problem in full; the app signs in with keys or your ssh agent only (`ssh-add --apple-use-keychain ~/.ssh/id_ed25519`). “connected, but no daemon answers”: run `sulky install` there and check the remote socket's path. Once connected, `sulky --socket <forwarded socket> log -f` or the app's Open Log shows what the daemon says. |
| the app says “The host key of devbox changed” | the app refuses to connect, as ssh does. Only if the host was reinstalled or its key really changed: check the new key on the host (`ssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub`), remove the old one with `ssh-keygen -R <host>`, then Reconnect and compare the fingerprint the app shows |
| the daemon refuses to start because of the socket path | `SULKY_HOME` is too long; use a short path such as `/tmp/sk` |
| `make app-uitest` fails at once, the app never opens | macOS asks once to let the test runner control the computer; allow it under System Settings › Privacy & Security › Automation (and Accessibility) for Terminal or Xcode, then run it again |
| a warning about `ANTHROPIC_API_KEY` | it is set in the daemon's environment but not passed to subscription sessions; remove it, or set `auth = "api_key"` if you want API billing |
| a session is `stalled` | the agent sent nothing for `stalled_after`; look at it with `sulky s attach`, cancel the turn or stop it |
| a session is in `error` | `sulky s show` gives the last error; `sessions/<id>/harness.stderr.log` and `shim.log` have the details; `sulky s reclaim` continues it |
| `setup failed` | `sulky ws term <workspace> setup` shows the output; fix it and run `sulky ws setup <workspace>` |
| model or mode is ignored, with a warning | the agent does not offer that value; the warning lists what it offers |
| `<repo> has no commits yet` when a workspace starts | the repo was made with `git init` and has no commit, so no branch can start from it: make a first commit (an empty one does: `git commit --allow-empty -m init`), or start a direct workspace (`--place direct`) |
| `ws archive` refuses | an active session (`--stop` stops it; an open approval or a handoff refuses even then: answer or reclaim it), uncommitted changes (commit, or `--force`), or a branch that has not landed (keep it, or `--force` with `--delete-branch`); a branch sulky did not create is always kept |
| `ws pr` fails | `sulky forge status`; the repo needs an `origin` on a host listed in `[forge.github]`, `[forge.gitlab]` or `[forge.forgejo] hosts` |

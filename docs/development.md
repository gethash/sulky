# Developing sulky

Building sulky from source, the app, releases and how to contribute. The rules for changing the code are in [AGENTS.md](../AGENTS.md), the inside in [ARCHITECTURE.md](../ARCHITECTURE.md).

## The CLI from source

```bash
git clone https://github.com/gethash/sulky.git
cd sulky
make build                  # → bin/sulky
bin/sulky install           # install the user service and save this shell’s PATH
```

Or, with Go on the `PATH`:

```bash
go install github.com/gethash/sulky/cmd/sulky@latest    # → $(go env GOPATH)/bin/sulky
sulky install
```

On Linux, follow the [systemd user service guide](guide/linux.md). On macOS, `sulky install` writes `~/Library/LaunchAgents/local.sulky.daemon.plist` and starts the daemon:
- launchd starts the daemon at login and restarts it if it dies;
- running sessions keep running either way;
- the daemon writes its output to `~/.sulky/logs/sulky.log` (`sulky daemon --log`); a log over 10 MB is moved to `sulky.log.1` when the daemon starts;
- `install` saves the `PATH` of the shell you ran it from as `[daemon] path` in `config.toml`, because a launchd agent starts with a minimal `PATH` and the daemon needs `npx`, `node` and `opencode`. If you install one of them later or change your `PATH`, run `sulky path --save`; new sessions use it right away.

If the sulky app already runs the daemon (it shows under System Settings › General › Login Items), `install` refuses: only one of them may start it.

The commands below assume `sulky` is on your `PATH`, for example via a symlink to `bin/sulky`. Keep the binary where it is, because launchd runs it from there.

**Update.** Pull and rebuild (`git pull && make build`, or `go install …@latest` again), then run `sulky install` again to restart the daemon. Sessions are not interrupted: the new daemon reattaches to them. Their shims keep running the old binary until the session ends or is reclaimed; `sulky s show` gives the shim's version as `shim_version`. Harness adapters never update on their own (see [Harnesses](guide/harnesses.md#harnesses)).

**Uninstall.** `sulky uninstall` stops and removes the launchd agent. It leaves running sessions alone. `~/.sulky` stays until you delete it.

**Try it without touching `~/.sulky`.** Set `SULKY_HOME` to a short directory and run the daemon in the foreground:

```bash
export SULKY_HOME=/tmp/sk-try
bin/sulky daemon &          # add --debug for more log output
```

## Building the app

Releases are built with `make release` (below); the first ones are published, and to build it yourself you need Xcode and Go:

```bash
make app                      # → macos/build/sulky.app, signed with your "Apple Development" identity, else ad hoc
make app-test                 # the app's unit and live tests (hosted in a Debug build; the live ones drive a throwaway daemon)
make app-test SUITE=A,B       # only those suites; output is errors, failed and slow tests and a summary, the full log is macos/build/last-build.log (XCB_VERBOSE=1 shows it live)
make app-uitest [SUITE=A,B]   # the app through its real windows (XCUITest), local only
make vm-uitest [SUITE=A,B]    # the same in a macOS VM, so it does not take over your screen (see testing.md)
make app-check                # design tokens, strings, SulkyKit's tests and app-test together
make app-l10n                 # every string the app uses is in the catalog and has German (after a build)
make acknowledgements         # About › Acknowledgements from the linked Swift packages and the helper's Go modules (after a dependency changes)
make app-gallery              # every component and view off screen, beside its board → .app-gallery/index.html
(cd macos/SulkyKit && swift test)
```

Xcode fetches the app's Swift packages (Sparkle, SwiftTerm) once into `~/Library/Caches/sulky/SourcePackages`, shared by every checkout; `APP_PACKAGES=…` puts them elsewhere. SwiftTerm runs a build plugin: the make targets pass `-skipPackagePluginValidation`, and Xcode asks once to trust it when you open the project.

The live tests (`macos/SulkyTests/Live/`) start a daemon of their own under `/tmp` with the fake agent and a fake GitHub, so they need Go but neither a token nor a harness; nothing of yours is touched (settings stay in memory, the clipboard is a test pasteboard). The UI tests launch the app with its settings in a suite of their own and no Notification Center; the first run asks once to let the test runner control the computer.

The app follows the design system “sulky - Mac”. Its colors, type and spacing come from `macos/Design/tokens.json`, a copy of the system's tokens; the `s_` mark's dots from `macos/Design/sulky-app-icon.svg`, a copy of the foundation's logo. After copying a new one, `make app-design` regenerates the colorsets and `Tokens.swift` (`make check` fails while they differ), and `python3 -I macos/Support/app-icon.py` renders the app icon's PNGs from the mark (it needs Google Chrome). The About window's wordmark is the foundation's `sulky-wordmark-plain-light.svg` and `-dark.svg`, copied into `Wordmark.imageset`. `make app-gallery` needs Google Chrome and the local copies of the boards and the design system in `.artifact/` (not in git) for the references.

The bundle carries the sulky binary as `Contents/Helpers/sulky` and registers it as a login item on first start, then offers to save your shell's `PATH` for the daemon and to link the CLI into `/usr/local/bin`. To try it against a daemon you already run (`sulky install`, a throwaway `SULKY_HOME`, an SSH socket forward), choose “Use an External Daemon” in the first-run window or in Settings › Daemon; the app then only connects.

If `sulky install`'s agent runs, the first-run window offers to take it over: it unloads and disables `local.sulky.daemon` (sessions keep running) and registers the app's own agent. To go back, turn sulky off under System Settings › General › Login Items and run `sulky install` again; it enables the label again. A development build (`make app`) registers `io.sulky.dev.daemon`.

Sign development builds with an "Apple Development" certificate (free with an Apple ID: Xcode › Settings › Accounts › Manage Certificates); `make app` picks it up. macOS ties the registered daemon to the helper's signature: with a team that is the team and identifier, so each new build simply replaces the daemon when the app starts. An ad hoc build runs without the Hardened Runtime (without a team, macOS would refuse the embedded Sparkle framework at launch). It is tied to its hash, and after a rebuild macOS refuses to start the new daemon until you turn sulky off and on under Login Items; the app says so. To install a new build, quit sulky, replace it in `/Applications` and open it.

sulky › About sulky shows a development build as such: its version is the last tag (`0.0.0` before the first), its build number the commit count, and the commit itself (`git describe`) is its Build. A release has `x.y.z` as both, which Sparkle compares.

## Releasing

A release is built on the maintainer's Mac from a tag and published by hand; nothing in the repo uploads anything except the notarization. Once, beforehand:

- the "Developer ID Application" certificate in the login keychain and a notarytool profile for it: `xcrun notarytool store-credentials sulky-notary --apple-id <id> --team-id <team>` with an app-specific password. The first `codesign` with that key opens a keychain dialog; answer it with Always Allow, or every signature asks again (`make release` gives up on a step after 5 minutes);
- Sparkle's EdDSA key: `generate_keys` (in `macos/build/release/DerivedData.noindex/SourcePackages/artifacts/sparkle/Sparkle/bin/` after the first build, or in Sparkle's release archive) stores the private key in the login keychain and prints the public one; `generate_keys -p` prints it again. Export a backup with `generate_keys -x <file>` and keep it offline: without it no installed copy can be updated again.

Then for each version:

```bash
git tag -s v0.3.0 && git push origin v0.3.0      # or an unsigned tag
SULKY_SPARKLE_PUBLIC_KEY=<public key> make release VERSION=0.3.0
```

`make release` (`macos/Support/release.sh`) builds the app as `io.sulky` (launch agent `io.sulky.daemon`) for arm64, signs the Go helper, Sparkle and the app inside out with the Developer ID under the Hardened Runtime with a secure timestamp, notarizes and staples the app, zips it for Sparkle (`ditto -c -k --keepParent`), puts it into a DMG that is signed, notarized and stapled too, and checks everything with `codesign --verify --deep --strict`, `stapler validate` and `spctl`. The result is in `macos/build/release/<version>/`: `sulky-<version>.dmg`, `sulky-<version>.zip`, `SHA256SUMS`, `release.txt` (notarization ids) and the logs. The tree must be clean and at the tag (`ALLOW_DIRTY=1` for a test build), and `macos/Sulky/Resources/Acknowledgements.json` current (`make acknowledgements` after a dependency changes); `SULKY_SPARKLE_PUBLIC_KEY=none` builds a test release without updater, which must never be published; `NOTARIZE=0` skips Apple, and with `SIGN_IDENTITY=-` too it is a dry run signed ad hoc that checks the bundle, Sparkle and the DMG without the keychain. With a Developer ID provisioning profile for `io.sulky` that allows Time Sensitive Notifications, `SULKY_PROVISIONING_PROFILE=<file>` embeds it and adds the entitlement, so approvals break through Focus; without it they post as active notifications.

Then build the Linux archives (see [sulky on Linux](guide/linux.md)). `make dist` cross-builds `dist/sulky-v0.3.0-linux-amd64.tar.gz` and `dist/sulky-v0.3.0-linux-arm64.tar.gz` (each a folder with the static binary, `LICENSE`, `README.md` and the Linux guide; the tag's `v` is part of the name because `VERSION` is what `git describe` says) and writes `dist/SHA256SUMS` over them:

```bash
make dist VERSION=v0.3.0
```

`make release` and `make dist` each write a file named `SHA256SUMS`, one over the DMG and the zip, one over the two archives. A release carries one, so put both into a single file before the upload; the download page and the Linux install steps read that one:

```bash
mkdir -p dist/upload
cat macos/build/release/0.3.0/SHA256SUMS dist/SHA256SUMS > dist/upload/SHA256SUMS
```

Then publish:

```bash
# the appcast: one item for this release, signed with the private key in your keychain
mkdir -p macos/build/release/0.3.0/appcast && cp macos/build/release/0.3.0/sulky-0.3.0.zip macos/build/release/0.3.0/appcast/
generate_appcast --download-url-prefix https://github.com/gethash/sulky/releases/download/v0.3.0/ macos/build/release/0.3.0/appcast
gh release create v0.3.0 --verify-tag \
  macos/build/release/0.3.0/sulky-0.3.0.{dmg,zip} \
  dist/sulky-v0.3.0-linux-{amd64,arm64}.tar.gz \
  macos/build/release/0.3.0/appcast/appcast.xml \
  dist/upload/SHA256SUMS
# the tap
packaging/homebrew/bump.sh 0.3.0 macos/build/release/0.3.0/sulky-0.3.0.dmg
cp packaging/homebrew/Casks/sulky-app.rb <tap>/Casks/ && cp packaging/homebrew/Formula/sulky.rb <tap>/Formula/
```

The release then holds the DMG, the Sparkle zip, both Linux archives, `appcast.xml` and one `SHA256SUMS` with four lines (`sha256sum -c SHA256SUMS` or `shasum -a 256 -c SHA256SUMS` checks the files you downloaded; add `--ignore-missing` for a subset). Do not upload the two per-step `SHA256SUMS` files: a release cannot hold two assets with one name.

The app reads the appcast from `releases/latest/download/appcast.xml`, the newest release's, so each release carries an appcast with its own item; Sparkle needs no more than that to update any older version (release notes: for a `sulky-0.3.0.md` beside the zip, `generate_appcast` links the item to `releases/latest/download/sulky-0.3.0.md` rather than embedding it, so upload that file with the release too, or the update dialog shows a 404). Sparkle compares `CFBundleVersion`, which `make release` sets to `x.y.z`, so pre-releases (`0.3.0-rc1`) stay out of the appcast and the tap, and `gh release create --prerelease` keeps them from becoming the latest release.

## Contributing

The rules are in [AGENTS.md](../AGENTS.md), the big picture is in [ARCHITECTURE.md](../ARCHITECTURE.md).
- Before handing over, run `make check` (gofmt, vet, staticcheck, tests), plus `make race` for changes to the TUI, terminals, the shim or the supervisor.
- `make cover` measures coverage, including the daemon processes the tests start.
- CI (`.github/workflows/ci.yml`) runs the same on Linux for every push and pull request that changes more than Markdown (in parallel jobs, the tests once with `-race` and once with coverage). macOS, fuzzing and `make flaky` run nightly, and only when `main` has moved since the last nightly run; "Run workflow" on the Actions page starts every job at once. The repository is private, so minutes cost money, and macOS minutes ten times as much.
- Commits that an assistant helped with carry an `Assisted-by:` trailer (for example `Assisted-by: Claude Opus 5.5`) and no other attribution.

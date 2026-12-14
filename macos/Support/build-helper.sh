#!/bin/sh
# Builds the Go binary (daemon, shim, CLI, TUI) that the app carries as
# Contents/Helpers/sulky, and signs it ad hoc before the Copy Helpers phase
# copies it (Code Sign On Copy re-signs it with the app's identity; never
# codesign --deep). `make app` builds it first and sets
# SULKY_HELPER_PREBUILT=YES, so this phase leaves that binary alone.
#
# Xcode runs this phase on every build. Go links only when something
# changed, but it touches its output even when it did not, and codesign
# changes the file: so Go builds into build/helper/sulky.unsigned, and the
# signed copy is made again only when that one's contents differ from what
# it was made from or the signed file was replaced (`make app`). An
# unchanged helper leaves build/helper/sulky alone, and with it the copy
# and signing phases after this one.
set -eu
out="$SRCROOT/build/helper/sulky"
if [ "${SULKY_HELPER_PREBUILT:-NO}" = "YES" ] && [ -x "$out" ]; then
	exit 0
fi
# Xcode runs scripts with a minimal PATH.
PATH="$PATH:/opt/homebrew/bin:/usr/local/go/bin:/usr/local/bin:$HOME/go/bin"
if ! command -v go >/dev/null 2>&1; then
	echo "error: go not found – install Go or run make app" >&2
	exit 1
fi
mkdir -p "$(dirname "$out")"
cd "$SRCROOT/.."
version=$(git describe --tags --always --dirty 2>/dev/null || echo dev)
unsigned="$out.unsigned"
# What the signed helper was made from: the unsigned binary's hash, then
# the signed file's mtime and size.
stamp="$out.stamp"
# modernc sqlite is pure Go, so the helper needs no cgo.
CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go build -ldflags "-X main.version=$version" -o "$unsigned" ./cmd/sulky
sum=$(shasum -a 256 "$unsigned" | cut -d ' ' -f 1)
if [ -x "$out" ] && [ "$(cat "$stamp" 2>/dev/null)" = "$sum $(stat -f '%m %z' "$out")" ]; then
	exit 0
fi
cp "$unsigned" "$out.tmp"
codesign -s - -i io.sulky.cli -o runtime -f "$out.tmp"
mv -f "$out.tmp" "$out"
echo "$sum $(stat -f '%m %z' "$out")" > "$stamp"

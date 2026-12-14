#!/bin/sh
# Removes Sparkle's XPC services (Installer.xpc, Downloader.xpc) from the
# Sparkle.framework of a built app: they are only for sandboxed apps, and
# sulky runs without the App Sandbox.
#
#   strip-sparkle-xpc.sh <app> [identity]
#
# It runs on the finished app, after xcodebuild, never as a build phase:
# Xcode embeds and signs the package's framework in tasks of its own, and a
# phase that names the framework as input waits only for the copy, so it
# deleted files while Xcode's codesign walked them ("Versions/B: No such
# file or directory" on incremental builds).
#
# Removing the services breaks the framework's seal and with it the app's.
# With an identity both are signed again, keeping their identifier, flags
# and entitlements (`make app`); without one the caller signs (release.sh
# signs everything inside out with a timestamp).
set -eu
app=${1:?usage: strip-sparkle-xpc.sh <app> [identity]}
identity=${2:-}
fw="$app/Contents/Frameworks/Sparkle.framework"
[ -d "$fw" ] || exit 0
if [ ! -e "$fw/Versions/B/XPCServices" ] && [ ! -L "$fw/XPCServices" ]; then
	exit 0
fi
rm -rf "$fw/Versions/B/XPCServices" "$fw/XPCServices"
# A codesign that was interrupted (a keychain dialog left unanswered) leaves
# *.cstemp files behind, and the next signature refuses the bundle.
find "$fw" -name '*.cstemp' -delete
[ -n "$identity" ] || exit 0
/usr/bin/codesign --force --sign "$identity" --preserve-metadata=identifier,flags "$fw"
/usr/bin/codesign --force --sign "$identity" --preserve-metadata=identifier,entitlements,flags "$app"

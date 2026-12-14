#!/bin/sh
# Copies the daemon's launch agent plist into Contents/Library/LaunchAgents:
# Support/<bundle id>.daemon.plist (io.sulky.dev.daemon.plist for
# development builds, io.sulky.daemon.plist for `make release`). The app
# registers it with SMAppService.agent(plistName: "<bundle id>.daemon.plist"),
# so name and Label must match the bundle id.
set -eu
src="$SRCROOT/Support/$SULKY_DAEMON_LABEL.plist"
if [ ! -f "$src" ]; then
	echo "error: no launch agent plist for $SULKY_DAEMON_LABEL ($src)" >&2
	exit 1
fi
label=$(/usr/bin/plutil -extract Label raw -o - "$src")
if [ "$label" != "$SULKY_DAEMON_LABEL" ]; then
	echo "error: $src has Label $label, expected $SULKY_DAEMON_LABEL" >&2
	exit 1
fi
dst="$TARGET_BUILD_DIR/$CONTENTS_FOLDER_PATH/Library/LaunchAgents"
mkdir -p "$dst"
# Only this build's plist: a bundle built before as another id keeps none.
find "$dst" -name '*.plist' ! -name "$SULKY_DAEMON_LABEL.plist" -delete
cp -f "$src" "$dst/"

#!/bin/bash
# Builds a release of sulky.app: bundle id io.sulky with the
# launch agent io.sulky.daemon, arm64, Release, signed with the Developer ID
# under the Hardened Runtime with a secure timestamp, notarized and stapled;
# then a signed, notarized and stapled DMG and the zip Sparkle updates from.
# Publishes nothing: tagging, the GitHub release, the appcast and the tap
# are the person's steps (docs/development.md › Releasing, AGENTS.md › Commands).
#
#   macos/Support/release.sh <version>        # or: make release VERSION=<version>
#
# <version> is x.y.z or x.y.z-<pre> (e.g. 0.3.0, 0.3.0-rc1), a leading v is
# dropped. The helper reports v<version> (`sulky --version`); the bundle's
# CFBundleShortVersionString and CFBundleVersion are x.y.z, which Sparkle
# compares, so only final versions belong in the appcast.
#
# Environment:
#   SULKY_SPARKLE_PUBLIC_KEY   required: Sparkle's EdDSA public key (base64,
#                              from `generate_keys -p`); "none" builds without
#                              updater (test builds only, never publish them)
#   SIGN_IDENTITY              default: Developer ID Application: Bernd Erk (5757L33F92)
#   TEAM_ID                    default: 5757L33F92
#   NOTARY_PROFILE             notarytool keychain profile, default sulky-notary
#   NOTARIZE=0                 sign and package only (no upload to Apple)
#   SULKY_PROVISIONING_PROFILE a Developer ID provisioning profile for io.sulky
#                              with Time Sensitive Notifications: embedded,
#                              and the entitlement is added (untested until
#                              such a profile exists)
#   ALLOW_DIRTY=1              build from a tree with uncommitted changes
#   SIGN_IDENTITY=- NOTARIZE=0 a dry run signed ad hoc, without the keychain's
#                              key, timestamps or Apple: checks the bundle,
#                              Sparkle, the DMG; nothing of it is a release
#
# Output: macos/build/release/<version>/ (sulky.app, sulky-<version>.dmg,
# sulky-<version>.zip, SHA256SUMS, release.txt, notary logs).
set -euo pipefail

die() { echo "release: $*" >&2; exit 1; }
step() { printf '\n== %s\n' "$*"; }

# Every call that may touch the keychain or the network runs with a limit:
# a keychain dialog nobody answers must not hang the release forever.
limit() {
	local secs=$1; shift
	if command -v timeout >/dev/null 2>&1; then
		timeout "$secs" "$@"
	else
		perl -e 'alarm shift; exec @ARGV' "$secs" "$@"
	fi
}

[ $# -eq 1 ] || die "usage: release.sh <version>  (e.g. 0.3.0 or 0.3.0-rc1)"
version=${1#v}
[[ $version =~ ^[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.]+)?$ ]] ||
	die "version must be x.y.z or x.y.z-<pre>, got '$1' (make release VERSION=0.3.0)"
tag="v$version"
short=${version%%-*}

[ "$(uname -s)" = Darwin ] || die "macOS only"
identity=${SIGN_IDENTITY:-"Developer ID Application: Bernd Erk (5757L33F92)"}
team=${TEAM_ID:-5757L33F92}
notary=${NOTARY_PROFILE:-sulky-notary}
notarize=${NOTARIZE:-1}
profile=${SULKY_PROVISIONING_PROFILE:-}
key=${SULKY_SPARKLE_PUBLIC_KEY:-}
[ -n "$key" ] || die "SULKY_SPARKLE_PUBLIC_KEY is not set: the public EdDSA key from Sparkle's generate_keys -p (docs/development.md › Releasing); \"none\" builds a test release without updater"
if [ "$key" = none ]; then
	key=""
	echo "release: WARNING: no Sparkle key – this build has no updater; never publish it" >&2
else
	[[ $key =~ ^[A-Za-z0-9+/]{43}=$ ]] || die "SULKY_SPARKLE_PUBLIC_KEY does not look like an EdDSA public key (44 characters of base64)"
fi
# ts: the secure timestamp; a dry run (ad hoc) has none.
ts=--timestamp
if [ "$identity" = - ]; then
	[ "$notarize" = 0 ] || die "SIGN_IDENTITY=- (ad hoc) is a dry run: set NOTARIZE=0 too"
	[ -z "$profile" ] || die "SIGN_IDENTITY=- takes no provisioning profile"
	ts=
	team=
	echo "release: DRY RUN: signed ad hoc, not notarized – never publish it" >&2
else
	case $identity in "Developer ID Application:"*) ;; *) die "SIGN_IDENTITY must be a Developer ID Application identity, got '$identity'" ;; esac
	security find-identity -v -p codesigning | grep -F "\"$identity\"" >/dev/null || die "no valid signing identity '$identity' in the keychain"
fi

root=$(git rev-parse --show-toplevel)
cd "$root"

# Which commit this is: the tag's, or (release candidates before tagging) a
# warning. A dirty tree only with ALLOW_DIRTY=1.
commit=$(git rev-parse HEAD)
describe=$(git describe --tags --always --dirty 2>/dev/null || echo "$commit")
if [ -n "$(git status --porcelain)" ] && [ "${ALLOW_DIRTY:-0}" != 1 ]; then
	die "uncommitted changes (commit first, or ALLOW_DIRTY=1 for a test build)"
fi
if git rev-parse -q --verify "refs/tags/$tag" >/dev/null; then
	[ "$(git rev-parse "$tag^{commit}")" = "$commit" ] || die "tag $tag is not HEAD (git checkout $tag)"
else
	echo "release: note: no tag $tag yet – building $describe as $tag" >&2
fi
# About › Acknowledgements lists what the app ships that others wrote; a
# dependency changed since the list was made means it is wrong.
python3 -I macos/Support/acknowledgements.py check ||
	die "macos/Sulky/Resources/Acknowledgements.json is stale or cannot be checked (make acknowledgements, commit, then again)"

macos=$root/macos
out=$macos/build/release/$version
derived=$macos/build/release/DerivedData.noindex
helper=$macos/build/helper/sulky
rm -rf "$out"
mkdir -p "$out"
exec > >(tee "$out/release.log") 2>&1
echo "sulky $tag from $describe ($commit), identity: $identity"

step "Go helper (arm64, no cgo)"
mkdir -p "$(dirname "$helper")"
CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go build -trimpath -ldflags "-X main.version=$tag" -o "$helper.tmp" ./cmd/sulky
mv -f "$helper.tmp" "$helper"
# The notary service wants an LC_BUILD_VERSION with a real SDK; Go's own
# linker writes one (else: -ldflags=-linkmode=external).
build=$(vtool -show-build "$helper")
echo "$build" | grep -q "platform MACOS" || die "the helper has no LC_BUILD_VERSION: $build"
echo "$build" | awk '$1 == "sdk" && $2 != "n/a" && $2 != "0.0" { ok = 1 } END { exit !ok }' ||
	die "the helper's LC_BUILD_VERSION names no SDK: $build"
echo "$build" | grep -E '^ *(minos|sdk) '
# A dialog of the keychain (the key's access, a locked keychain) waits for
# the person: limit gives up after 5 minutes.
limit 300 codesign --force --sign "$identity" --identifier io.sulky.cli --options runtime $ts "$helper" ||
	die "codesign failed or timed out on the helper (did the keychain ask for access to the key? answer it with Always Allow, then run again)"

step "Entitlements"
entitlements=$out/entitlements.plist
cp "$macos/Support/Sulky.entitlements" "$entitlements"
if [ -n "$profile" ]; then
	[ -f "$profile" ] || die "SULKY_PROVISIONING_PROFILE: no file $profile"
	# The profile must allow what the signature claims, and AMFI checks the
	# app id and team against it.
	security cms -D -i "$profile" > "$out/profile.plist"
	pb=/usr/libexec/PlistBuddy
	appid=$($pb -c "Print :Entitlements:com.apple.application-identifier" "$out/profile.plist")
	[ "$appid" = "$team.io.sulky" ] || die "the profile is for $appid, not $team.io.sulky"
	$pb -c "Print :Entitlements:com.apple.developer.usernotifications.time-sensitive" "$out/profile.plist" >/dev/null ||
		die "the profile does not allow com.apple.developer.usernotifications.time-sensitive"
	$pb -c "Add :com.apple.application-identifier string $team.io.sulky" \
		-c "Add :com.apple.developer.team-identifier string $team" \
		-c "Add :com.apple.developer.usernotifications.time-sensitive bool true" "$entitlements"
else
	echo "no provisioning profile: without com.apple.developer.usernotifications.time-sensitive (approvals post as active notifications)"
fi
plutil -p "$entitlements"

step "App (xcodebuild Release, io.sulky)"
limit 1800 xcodebuild -project "$macos/Sulky.xcodeproj" -scheme Sulky -configuration Release \
	-derivedDataPath "$derived" -skipPackagePluginValidation \
	PRODUCT_BUNDLE_IDENTIFIER=io.sulky \
	CODE_SIGN_IDENTITY="$identity" DEVELOPMENT_TEAM="$team" CODE_SIGN_STYLE=Manual \
	OTHER_CODE_SIGN_FLAGS="$ts --options=runtime" \
	SULKY_HELPER_PREBUILT=YES SULKY_VERSION="$tag" SULKY_SPARKLE_PUBLIC_KEY="$key" \
	MARKETING_VERSION="$short" CURRENT_PROJECT_VERSION="$short" \
	build > "$out/xcodebuild.log" 2>&1 || { tail -40 "$out/xcodebuild.log"; die "xcodebuild failed (log: $out/xcodebuild.log)"; }
grep -E "warning: |\*\* BUILD" "$out/xcodebuild.log" | grep -v "^ld: warning" | sort -u | tail -20 || true
app=$out/sulky.app
ditto "$derived/Build/Products/Release/sulky.app" "$app"

step "Bundle contents"
info=$app/Contents/Info.plist
check() { # key, expected
	local got
	got=$(plutil -extract "$1" raw -o - "$info" 2>/dev/null || echo "<missing>")
	[ "$got" = "$2" ] || die "Info.plist $1 is '$got', expected '$2'"
	echo "  $1 = $got"
}
check CFBundleIdentifier io.sulky
check CFBundleShortVersionString "$short"
check CFBundleVersion "$short"
check SulkyVersion "$tag"
check SUFeedURL https://github.com/gethash/sulky/releases/latest/download/appcast.xml
check SUPublicEDKey "$key"
[ -f "$app/Contents/Library/LaunchAgents/io.sulky.daemon.plist" ] || die "no Contents/Library/LaunchAgents/io.sulky.daemon.plist"
[ "$(ls "$app/Contents/Library/LaunchAgents")" = io.sulky.daemon.plist ] || die "other launch agents in the bundle: $(ls "$app/Contents/Library/LaunchAgents")"
plutil -extract AssociatedBundleIdentifiers.0 raw -o - "$app/Contents/Library/LaunchAgents/io.sulky.daemon.plist" | grep -qx io.sulky ||
	die "io.sulky.daemon.plist is not associated with io.sulky"
echo "  launch agent: io.sulky.daemon.plist"
[ "$("$app/Contents/Helpers/sulky" --version 2>&1 | awk '{print $NF}')" = "$tag" ] || die "the helper says: $("$app/Contents/Helpers/sulky" --version 2>&1)"
echo "  helper: $("$app/Contents/Helpers/sulky" --version 2>&1)"
lipo -archs "$app/Contents/MacOS/Sulky" | grep -qx arm64 || die "the app is not arm64 only: $(lipo -archs "$app/Contents/MacOS/Sulky")"
fw=$app/Contents/Frameworks/Sparkle.framework
[ -d "$fw" ] || die "no Sparkle.framework"
# Without an identity: the step below signs everything.
"$macos/Support/strip-sparkle-xpc.sh" "$app"
[ ! -e "$fw/Versions/B/XPCServices" ] || die "Sparkle's XPC services are still in the bundle"
echo "  Sparkle $(plutil -extract CFBundleShortVersionString raw -o - "$fw/Versions/B/Resources/Info.plist"), without XPC services"

step "Signing inside out (Developer ID, Hardened Runtime, timestamp)"
sign() { limit 300 codesign --force --sign "$identity" --options runtime $ts "$@"; }
sign --identifier io.sulky.cli "$app/Contents/Helpers/sulky"
sign "$fw/Versions/B/Autoupdate"
sign "$fw/Versions/B/Updater.app"
sign "$fw"
if [ -n "$profile" ]; then
	cp "$profile" "$app/Contents/embedded.provisionprofile"
fi
sign --entitlements "$entitlements" "$app"

step "Verify signatures"
codesign --verify --deep --strict --verbose=2 "$app"
for f in "$app" "$app/Contents/Helpers/sulky" "$fw" "$fw/Versions/B/Autoupdate" "$fw/Versions/B/Updater.app"; do
	d=$(codesign -dvv "$f" 2>&1)
	if [ -n "$ts" ]; then
		echo "$d" | grep -q "^Authority=$identity" || die "$f is not signed with $identity"
		echo "$d" | grep -q "^Timestamp=" || die "$f has no secure timestamp"
	fi
	echo "$d" | grep -q "flags=.*runtime" || die "$f is not under the Hardened Runtime"
	echo "  ${f#"$out/"}: $(echo "$d" | sed -n 's/^Identifier=//p'), $(echo "$d" | sed -n 's/^Timestamp=//p')"
done
codesign -d --entitlements - --xml "$app" 2>/dev/null | plutil -p - || true

notary_submit() { # file, name
	local file=$1 name=$2 json id status
	json=$out/notary-$name.json
	echo "submitting $(basename "$file") to Apple's notary service (profile $notary)…"
	limit 1800 xcrun notarytool submit "$file" --keychain-profile "$notary" --wait --timeout 25m --output-format json > "$json" ||
		{ cat "$json"; die "notarytool submit failed for $file"; }
	id=$(plutil -extract id raw -o - "$json")
	status=$(plutil -extract status raw -o - "$json")
	limit 300 xcrun notarytool log "$id" --keychain-profile "$notary" "$out/notary-$name-log.json" >/dev/null 2>&1 || true
	echo "  $name: id $id, status $status"
	echo "notary $name: $id $status" >> "$out/release.txt"
	[ "$status" = Accepted ] || { cat "$out/notary-$name-log.json" 2>/dev/null; die "notarization of $file: $status"; }
}

: > "$out/release.txt"
{
	echo "version: $version"
	echo "tag: $tag"
	echo "commit: $commit ($describe)"
	echo "identity: $identity"
	echo "sparkle key: ${key:-none (no updater)}"
	echo "time-sensitive entitlement: $([ -n "$profile" ] && echo yes || echo no)"
} >> "$out/release.txt"

if [ "$notarize" = 1 ]; then
	step "Notarize and staple the app"
	ditto -c -k --keepParent "$app" "$out/notarize-app.zip"
	notary_submit "$out/notarize-app.zip" app
	rm -f "$out/notarize-app.zip"
	limit 300 xcrun stapler staple "$app"
	xcrun stapler validate "$app"
else
	echo "NOTARIZE=0: not notarized, not stapled" | tee -a "$out/release.txt"
fi

step "Sparkle zip (from the stapled app)"
zip=$out/sulky-$version.zip
ditto -c -k --keepParent "$app" "$zip"

step "DMG"
dmg=$out/sulky-$version.dmg
stage=$out/dmg
mkdir -p "$stage"
ditto "$app" "$stage/sulky.app"
ln -s /Applications "$stage/Applications"
rm -f "$dmg"
# macOS 27 deprecates `hdiutil create -volname -format` in favour of
# `diskutil image create from`, which builds an APFS image; the app needs
# macOS 26 anyway. The hdiutil branch stays for Macs without `diskutil image`.
if diskutil image create from --help >/dev/null 2>&1; then
	diskutil image create from --format ULFO --volumeName "sulky $version" "$stage" "$dmg" >/dev/null
else
	hdiutil create -volname "sulky $version" -srcfolder "$stage" -fs HFS+ -format UDZO -imagekey zlib-level=9 "$dmg" >/dev/null
fi
rm -rf "$stage"
limit 300 codesign --force --sign "$identity" $ts "$dmg"
codesign --verify --strict --verbose=2 "$dmg"
if [ "$notarize" = 1 ]; then
	notary_submit "$dmg" dmg
	limit 300 xcrun stapler staple "$dmg"
	xcrun stapler validate "$dmg"

	step "Gatekeeper"
	spctl -a -vvv -t install "$dmg"
	spctl -a -vvv "$app"
fi

step "Checksums"
(cd "$out" && shasum -a 256 "sulky-$version.dmg" "sulky-$version.zip" | tee SHA256SUMS)
{
	echo "dmg: sulky-$version.dmg $(shasum -a 256 "$dmg" | awk '{print $1}')"
	echo "zip: sulky-$version.zip $(shasum -a 256 "$zip" | awk '{print $1}') $(stat -f %z "$zip") bytes"
} >> "$out/release.txt"

cat <<EOF

Done: $out
  sulky-$version.dmg   download and Homebrew cask
  sulky-$version.zip   Sparkle update (generate_appcast signs it)
Next (docs/development.md › Releasing): tag $tag and push it, create the GitHub release
with both files and appcast.xml, then packaging/homebrew/bump.sh $version "$dmg".
EOF

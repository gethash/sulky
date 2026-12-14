#!/bin/bash
# Sets version and sha256 of the cask sulky-app and the formula sulky for a
# release (M7 phase 8), before they are copied to gethash/homebrew-tap.
#
#   packaging/homebrew/bump.sh <version> <dmg> [<source tarball>]
#
# <dmg> is the notarized DMG of `make release` (its sha256 goes into the
# cask). The formula builds from GitHub's tarball of the tag v<version>;
# without a local copy of it, the script downloads it, so push the tag
# first. Changes only the two files here; it pushes and taps nothing.
set -euo pipefail

die() { echo "bump: $*" >&2; exit 1; }
[ $# -ge 2 ] && [ $# -le 3 ] || die "usage: bump.sh <version> <dmg> [<source tarball>]"
version=${1#v}
[[ $version =~ ^[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.]+)?$ ]] || die "version must be x.y.z or x.y.z-<pre>, got '$1'"
dmg=$2
[ -f "$dmg" ] || die "no file $dmg"
[ "$(basename "$dmg")" = "sulky-$version.dmg" ] || die "$dmg is not sulky-$version.dmg"

here=$(cd "$(dirname "$0")" && pwd)
cask=$here/Casks/sulky-app.rb
formula=$here/Formula/sulky.rb
url="https://github.com/gethash/sulky/archive/refs/tags/v$version.tar.gz"

dmg_sha=$(shasum -a 256 "$dmg" | awk '{print $1}')
if [ $# -eq 3 ]; then
	src_sha=$(shasum -a 256 "$3" | awk '{print $1}')
else
	tmp=$(mktemp -d)
	trap 'rm -rf "$tmp"' EXIT
	curl -fsSL --max-time 120 -o "$tmp/src.tar.gz" "$url" || die "could not download $url (is the tag v$version pushed?)"
	src_sha=$(shasum -a 256 "$tmp/src.tar.gz" | awk '{print $1}')
fi

# One line each: version and sha256 in the cask, url and sha256 in the formula.
sed -i '' -E \
	-e "s/^(  version )\"[^\"]*\"/\1\"$version\"/" \
	-e "s/^(  sha256 )\"[0-9a-f]{64}\"/\1\"$dmg_sha\"/" "$cask"
sed -i '' -E \
	-e "s#^(  url )\"https://github.com/gethash/sulky/archive/refs/tags/[^\"]*\"#\1\"$url\"#" \
	-e "s/^(  sha256 )\"[0-9a-f]{64}\"/\1\"$src_sha\"/" "$formula"

grep -q "version \"$version\"" "$cask" && grep -q "$dmg_sha" "$cask" || die "the cask was not updated"
grep -q "$url" "$formula" && grep -q "$src_sha" "$formula" || die "the formula was not updated"
echo "cask    sulky-app $version  sha256 $dmg_sha"
echo "formula sulky     $version  sha256 $src_sha"
echo "next: copy Casks/sulky-app.rb and Formula/sulky.rb to gethash/homebrew-tap, brew style and brew audit there"

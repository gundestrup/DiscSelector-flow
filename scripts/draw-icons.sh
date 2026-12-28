#!/bin/sh
# Makes the icons of the programs from the logo: AppIcon.icns for the Mac app and
# the .syso files for Windows. They are committed; run this after changing the
# logo. Needs rsvg-convert (brew install librsvg) and, on a Mac, iconutil.
set -eu
cd "$(dirname "$0")/.."
logo=internal/web/static/logo.svg
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

set --
for s in 16 24 32 48 64 128 256; do
	rsvg-convert -w $s -h $s "$logo" -o "$tmp/$s.png"
	set -- "$@" "$tmp/$s.png"
done
go run ./cmd/icons "$@"

# Mac icons keep a margin around the picture: 824 of 1024.
mkdir "$tmp/AppIcon.iconset"
mac() { # size, file name
	i=$(($1 * 824 / 1024)) m=$((($1 - $1 * 824 / 1024) / 2))
	rsvg-convert -w $i -h $i --page-width "$1" --page-height "$1" --left $m --top $m "$logo" -o "$tmp/AppIcon.iconset/icon_$2.png"
}
for s in 16 32 128 256 512; do
	mac $s ${s}x$s
	mac $((s * 2)) ${s}x$s@2x
done
iconutil -c icns "$tmp/AppIcon.iconset" -o packaging/macos/AppIcon.icns
echo "wrote packaging/macos/AppIcon.icns and rsrc_windows_*.syso"

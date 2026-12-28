#!/bin/sh
# Builds the program for every platform into dist/. Needs Go, and on a Mac also
# Apple's C compiler (xcode-select --install) for the menu bar icon.
# macOS gets an app in a disk image, Linux a program in a .tar.gz, because only an
# archive keeps a file executable. The Mac app can only be signed on a Mac, and
# without a signature macOS calls it damaged, so elsewhere it is left out.
set -e
cd "$(dirname "$0")"
rm -rf dist/build
mkdir -p dist/build
mac="darwin/arm64 darwin/amd64"
command -v codesign >/dev/null || { mac=; echo "no codesign here: no Mac apps" >&2; }
for t in $mac windows/amd64 windows/arm64 linux/amd64 linux/arm64; do echo "$t"; done |
  # skipcq: SH-2016  the single quotes keep the variables for the inner shell
  xargs -P 3 -I{} sh -c '
    set -e
    os=${1%/*} arch=${1#*/} name=$os
    [ "$os" = darwin ] && name=macos
    dir=dist/build/$os-$arch
    mkdir -p "$dir"
    file=$dir/DiscSelector
    [ "$os" = windows ] && file=dist/DiscSelector-$name-$arch.exe
    cgo=0
    [ "$os" = darwin ] && cgo=1 # the menu bar; 13.0 is the oldest macOS Go runs on
    MACOSX_DEPLOYMENT_TARGET=13.0 CGO_ENABLED=$cgo GOOS=$os GOARCH=$arch go build -p 3 -trimpath -ldflags "-s -w" -o "$file" .
    if [ "$os" = darwin ]; then
      pack=DiscSelector.app
      mkdir -p "$dir/$pack/Contents/MacOS" "$dir/$pack/Contents/Resources"
      mv "$file" "$dir/$pack/Contents/MacOS/"
      sed "s/@VERSION@/$(cat VERSION)/" packaging/macos/Info.plist > "$dir/$pack/Contents/Info.plist"
      cp packaging/macos/AppIcon.icns "$dir/$pack/Contents/Resources/"
      codesign --force --sign - "$dir/$pack" # ad hoc: no Apple account needed
    fi
    [ "$os" != linux ] || COPYFILE_DISABLE=1 tar -czf "dist/DiscSelector-$name-$arch.tar.gz" -C "$dir" DiscSelector
  ' _ {}
# One at a time: hdiutil fails now and then when two run at once.
for t in $mac; do
  dir=dist/build/darwin-${t#*/}
  ln -s /Applications "$dir/Applications" # to drag the app onto
  hdiutil create -quiet -ov -volname DiscSelector -srcfolder "$dir" -format UDZO "dist/DiscSelector-macos-${t#*/}.dmg"
done
rm -rf dist/build
(cd dist && shasum -a 256 DiscSelector-*.* > checksums.txt)
ls -lh dist

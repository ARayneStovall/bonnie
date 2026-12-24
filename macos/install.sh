#!/bin/sh
# Builds Bonnie.app and puts it in /Applications, or in the folder given.
set -eu
cd "$(dirname "$0")/.."
dest=${1:-/Applications}
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

app="$work/Bonnie.app/Contents"
mkdir -p "$app/MacOS" "$app/Resources" "$work/icon.iconset"
go build -o "$app/MacOS/bonnie" ./cmd/bonnie
cp macos/Info.plist "$app/Info.plist"
for size in 16 32 128 256 512; do
	sips -z $size $size macos/icon.png --out "$work/icon.iconset/icon_${size}x${size}.png" >/dev/null
	sips -z $((size * 2)) $((size * 2)) macos/icon.png --out "$work/icon.iconset/icon_${size}x${size}@2x.png" >/dev/null
done
iconutil -c icns "$work/icon.iconset" -o "$app/Resources/Bonnie.icns"
codesign --force --sign - "$work/Bonnie.app"

mkdir -p "$dest"
rm -rf "$dest/Bonnie.app"
mv "$work/Bonnie.app" "$dest/Bonnie.app"
echo "Installed $dest/Bonnie.app"

#!/bin/sh
# The macOS app: Beluga.app with one program inside, the desktop app with the node in it ("beluga-desktop node" is
# belugad), so a Mac install is one thing to drag to Applications. The terminal app (beluga-tui) and the command line
# (beluga) are not in it; they come in the beluga-<version>-darwin-<arch> archive for whoever wants them.
# With a tor directory (beluga-go/tor/fetch.sh), the app carries tor in Contents/Resources/tor for the onion route,
# where internal/onion.Locate looks for it. Runs on macOS with wails3 on PATH (for the icons). The app is signed ad hoc
# only, until there is a Developer ID: macOS asks before the first start.
#   beluga-go/desktop/build/darwin/package.sh <beluga-desktop> <output dir> [version] [tor dir]
set -eu
bin=$1 out=$2 version=${3:-0.0.1} tor=${4:-}
case $bin in /*) ;; *) bin=$PWD/$bin ;; esac
case $out in /*) ;; *) out=$PWD/$out ;; esac
case $tor in /* | '') ;; *) tor=$PWD/$tor ;; esac
cd "$(dirname "$0")"
# The icon is made from the app icon at build time, like on the other systems (never committed). From the .icon file
# macOS also gets Assets.car, the icon in its newer form.
if [ ! -f icons.icns ]; then
	(cd .. && wails3 generate icons -input appicon.png -macfilename darwin/icons.icns -windowsfilename windows/icon.ico -iconcomposerinput appicon.icon -macassetdir darwin)
fi
app=$out/Beluga.app
rm -rf "$app"
mkdir -p "$app/Contents/MacOS" "$app/Contents/Resources"
cp "$bin" "$app/Contents/MacOS/beluga-desktop"
chmod 755 "$app/Contents/MacOS/beluga-desktop"
cp icons.icns "$app/Contents/Resources/"
if [ -f Assets.car ]; then cp Assets.car "$app/Contents/Resources/"; fi
# macOS wants the bundle's versions as numbers only: 0.1.0-alpha.7 -> 0.1.0 (the app shows its full version itself).
short=${version%%-*}
sed -e "s|<string>0.0.1</string>|<string>$short</string>|g" Info.plist > "$app/Contents/Info.plist"
plutil -lint "$app/Contents/Info.plist" >/dev/null
if [ -n "$tor" ]; then cp -R "$tor" "$app/Contents/Resources/tor"; fi
xattr -cr "$app"
codesign --force --deep --sign - "$app"
codesign --verify --deep --strict "$app"
# The program inside must still run the node, as the app starts it.
"$app/Contents/MacOS/beluga-desktop" node --help >/dev/null
echo "$app ($short)"

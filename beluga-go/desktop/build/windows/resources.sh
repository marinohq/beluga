#!/bin/sh
# What Windows shows of the desktop app: its icon (the taskbar, the shortcuts and the Apps list all take it from the
# program), its name and version, and the manifest (sharp on high-DPI screens). Writes wails_windows_<arch>.syso beside
# main.go, where `go build` picks it up: run it before building for Windows. Needs wails3 on PATH; runs anywhere.
#   beluga-go/desktop/build/windows/resources.sh [version] [arch]
set -eu
version=${1:-0.0.1} arch=${2:-amd64}
version=${version%%-*} # Windows wants numbers: 0.1.0-alpha.3 -> 0.1.0
cd "$(dirname "$0")"
work=../../bin/resources # build output, ignored by git
mkdir -p "$work"
[ -f icon.ico ] || wails3 generate icons -input ../appicon.png -windowsfilename icon.ico -macfilename "$work/icon.icns"
sed "s/\"0\\.0\\.1\"/\"$version\"/" info.json >"$work/info.json"
wails3 generate syso -arch "$arch" -icon icon.ico -manifest wails.exe.manifest -info "$work/info.json" \
	-out "../../wails_windows_$arch.syso"

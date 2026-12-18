#!/bin/sh
# The Windows installer of the desktop app: the one program (the node is inside it), the WebView2 bootstrapper and a
# firewall rule for that program, so nobody is asked anything. Runs on Windows (Git Bash) with wails3 on PATH.
# With a tor directory (beluga-go/tor/fetch.sh), it also installs tor in tor\ beside the app, for the onion route.
#   beluga-go/desktop/build/windows/installer.sh <beluga-desktop.exe> <output setup.exe> [version] [tor dir]
set -eu
exe=$1 out=$2 version=${3:-0.0.1} tor=${4:-}
# Git Bash is handed Windows paths too (D:\a\...): made POSIX first, so the checks below know an absolute one.
if command -v cygpath >/dev/null 2>&1; then
	exe=$(cygpath -u "$exe") out=$(cygpath -u "$out")
	if [ -n "$tor" ]; then tor=$(cygpath -u "$tor"); fi
fi
case $exe in /*) ;; *) exe=$PWD/$exe ;; esac
case $out in /*) ;; *) out=$PWD/$out ;; esac
case $tor in /* | '') ;; *) tor=$PWD/$tor ;; esac
cd "$(dirname "$0")"
# The installer's icon is made from the app icon at build time, like the app's (never committed).
if [ ! -f icon.ico ]; then
	mac=$(mktemp -d)
	wails3 generate icons -input ../appicon.png -windowsfilename icon.ico -macfilename "$mac/icon.icns"
	rm -rf "$mac"
fi
cd nsis
mkdir -p ../../../bin # where project.nsi writes the installer; the release builds the app elsewhere
if ! command -v makensis >/dev/null 2>&1; then
	choco install nsis --version=3.13.0 -y --no-progress >/dev/null # pinned: a release builds with a known NSIS
	PATH="$PATH:/c/Program Files (x86)/NSIS"
fi
wails3 generate webview2bootstrapper -dir .
# NSIS wants a numeric version: 0.1.0-alpha.3 -> 0.1.0
if [ -n "$tor" ] && [ -d "$tor" ]; then
	set -- -DARG_TOR_DIR="$(cygpath -w "$tor")"
else
	set --
fi
makensis -V2 -DARG_WAILS_AMD64_BINARY="$(cygpath -w "$exe")" -DINFO_PRODUCTVERSION="${version%%-*}" "$@" project.nsi
mv ../../../bin/beluga-desktop-amd64-installer.exe "$out"

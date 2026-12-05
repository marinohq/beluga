#!/usr/bin/env bash
# The Linux packages of the desktop app, with the node and the command line in them: deb, rpm, Arch (libraries from the
# system) and an AppImage (libraries inside). Run it on the oldest system that shall run the AppImage: Ubuntu 24.04.
# The frontend and its bindings must be built (wails3 task common:build:frontend).
#   VERSION=0.1.0 beluga-go/desktop/build/linux/package.sh [deb|rpm|archlinux|appimage ...]   (default: all) -> dist/
# POSIX sh code run by bash; CI checks it with shellcheck --shell=sh.
set -eu
desk=$(CDPATH='' cd -- "$(dirname -- "$0")/../.." && pwd); gomod=$(dirname "$desk")
VERSION=${VERSION:-0.0.0}; export VERSION
GOARCH=$(go env GOARCH); export GOARCH
[ $# -gt 0 ] || set -- deb rpm archlinux appimage
cd "$desk"
[ -f frontend/dist/index.html ] || { echo "build the frontend first" >&2; exit 1; }
mkdir -p bin dist

ld="-s -w -X github.com/marinohq/beluga/beluga-go/internal/version.Version=v$VERSION"
(cd "$gomod" && CGO_ENABLED=0 go build -trimpath -ldflags="$ld" -o desktop/bin/ ./cmd/belugad ./cmd/beluga ./cmd/beluga-tui)
go build -tags production -trimpath -buildvcs=false -ldflags="$ld" -o bin/beluga-desktop .
# Tor for the onion route (ADR 0018), checked against its pinned SHA-256; the packages put it in /usr/lib/beluga/tor.
rm -rf bin/tor
sh "$gomod/tor/fetch.sh" linux "$GOARCH" bin

# The AppImage tools, one version, checked. They run without FUSE (--appimage-extract-and-run).
tag=1-alpha-20251107-1
sha_amd64=c20cd71e3a4e3b80c3483cef793cda3f4e990aca14014d23c544ca3ce1270b4d

appimage() {
  [ "$GOARCH" = amd64 ] || { echo "the AppImage is built on amd64 only" >&2; return 1; }
  work="$desk/bin/appimage"; tool="$work/linuxdeploy-x86_64.AppImage"
  mkdir -p "$work"
  if ! echo "$sha_amd64  $tool" | sha256sum -c --status 2>/dev/null; then
    curl -fsSL --connect-timeout 20 --speed-limit 1000 --speed-time 60 --retry 3 -o "$tool" "https://github.com/linuxdeploy/linuxdeploy/releases/download/$tag/linuxdeploy-x86_64.AppImage"
    echo "$sha_amd64  $tool" | sha256sum -c --quiet
  fi
  chmod +x "$tool"
  cp build/linux/icons/256.png "$work/beluga-desktop.png"
  wails3 generate appimage -binary "$desk/bin/beluga-desktop" -icon "$work/beluga-desktop.png" \
    -desktopfile "$desk/build/linux/beluga-desktop.desktop" -outputdir "$work" -builddir "$work"
  # Wails packs only the app. The node and tor have to be beside it: in the folder, and packed again.
  cp bin/belugad bin/beluga bin/beluga-tui "$work/beluga-desktop-x86_64.AppDir/usr/bin/"
  mkdir -p "$work/beluga-desktop-x86_64.AppDir/usr/lib/beluga"
  cp -R bin/tor "$work/beluga-desktop-x86_64.AppDir/usr/lib/beluga/"
  out="beluga-desktop-$VERSION-linux-amd64.AppImage"
  # linuxdeploy checks every program in the folder, tor too, whose libraries sit beside it (found through
  # LD_LIBRARY_PATH when the node starts it): without the same path here, it stops at libevent on a system without it.
  tor_libs="$work/beluga-desktop-x86_64.AppDir/usr/lib/beluga/tor"
  (cd "$work" && LD_LIBRARY_PATH="$tor_libs${LD_LIBRARY_PATH:+:$LD_LIBRARY_PATH}" NO_STRIP=1 OUTPUT="$out" \
    "$tool" --appimage-extract-and-run --appdir beluga-desktop-x86_64.AppDir --output appimage)
  mv -f "$work/$out" "dist/$out"
}

for kind in "$@"; do
  case $kind in
    deb | rpm | archlinux)
      wails3 tool package -name "beluga-desktop-$VERSION-linux-$GOARCH" -format "$kind" -config build/linux/nfpm/nfpm.yaml -out dist ;;
    appimage) appimage ;;
    *) echo "unknown package $kind" >&2; exit 2 ;;
  esac
done
ls -l dist

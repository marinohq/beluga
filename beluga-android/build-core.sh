#!/usr/bin/env bash
# Builds the Go core (beluga-go/mobile) into app/libs/beluga-core.aar with gomobile bind.
# Needs the Android SDK + NDK ($ANDROID_HOME, default ~/Android/Sdk) and gomobile
# (go install golang.org/x/mobile/cmd/gomobile@latest golang.org/x/mobile/cmd/gobind@latest).
#   beluga-android/build-core.sh [targets]   (default: android/arm64,android/amd64 for phones and the emulator)
# POSIX sh code run by bash; CI checks it with shellcheck --shell=sh.
set -eu
here=$(cd "$(dirname "$0")" && pwd)
: "${ANDROID_HOME:=$HOME/Android/Sdk}"
if [ -z "${ANDROID_NDK_HOME:-}" ]; then
  ANDROID_NDK_HOME=$(find "$ANDROID_HOME/ndk" -mindepth 1 -maxdepth 1 -type d | sort | tail -n 1)
fi
export ANDROID_HOME ANDROID_NDK_HOME
targets=${1:-android/arm64,android/amd64}
mkdir -p "$here/app/libs"
cd "$here/../beluga-go/mobile"
# -checklinkname=0: wlynxg/anet (libp2p's Android interface lookup) links to a Go internal (see the CI cross-compile).
# -s -w: no symbol table or DWARF, about a third of the library; panics still name functions (Go keeps its own table).
gomobile bind -target="$targets" -androidapi 26 -javapkg io.github.marinohq.beluga.core \
  -ldflags="-s -w -checklinkname=0" -trimpath -o "$here/app/libs/beluga-core.aar" .
echo "built $here/app/libs/beluga-core.aar ($targets)"

#!/bin/sh
# Puts the Tor Project's tor program for one platform in <dir>/tor/ (tor, or tor.exe, plus the libraries it needs and
# their licences), for the onion route (ADR 0018). The bundle is the Tor Browser expert bundle; its SHA-256 is pinned
# in SHA256SUMS, copied from the Tor Browser release's sha256sums-signed-build.txt after checking that file's
# signature (Tor Browser signing key EF6E 286D DA85 EA2A 4BA7 DE68 4E2C 6E87 9329 8290). To move to a new release:
# check the new file's signature the same way, replace SHA256SUMS and VERSION below.
#   beluga-go/tor/fetch.sh <goos> <goarch> <dir>
# A platform Tor doesn't build for gets no tor: the node then works without the onion route.
set -eu
VERSION=16.0.3
here=$(cd "$(dirname "$0")" && pwd)
goos=$1 goarch=$2 dest=$3
case "$goos/$goarch" in
  linux/amd64) p=linux-x86_64 ;;
  linux/arm64) p=linux-aarch64 ;;
  darwin/amd64) p=macos-x86_64 ;;
  darwin/arm64) p=macos-aarch64 ;;
  windows/amd64) p=windows-x86_64 ;;
  android/arm64) p=android-aarch64 ;;
  android/arm) p=android-armv7 ;;
  android/amd64) p=android-x86_64 ;;
  *) echo "no tor for $goos/$goarch: this build has no onion route"; exit 0 ;;
esac
file="tor-expert-bundle-$p-$VERSION.tar.gz"
want=$(awk -v f="$file" '$2 == f { print $1 }' "$here/SHA256SUMS")
[ -n "$want" ] || { echo "$file is not pinned in SHA256SUMS" >&2; exit 1; }
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
for base in https://dist.torproject.org/torbrowser https://archive.torproject.org/tor-package-archive/torbrowser; do
  if curl -fsSL --proto '=https' --tlsv1.2 --retry 3 -o "$work/$file" "$base/$VERSION/$file"; then break; fi
done
[ -s "$work/$file" ] || { echo "could not download $file" >&2; exit 1; }
if command -v sha256sum >/dev/null; then got=$(sha256sum "$work/$file"); else got=$(shasum -a 256 "$work/$file"); fi
got=${got%% *}
[ "$got" = "$want" ] || { echo "$file: SHA-256 $got, pinned $want" >&2; exit 1; }
mkdir "$work/x"
tar -xzf "$work/$file" -C "$work/x"
out="$dest/tor"
mkdir -p "$out/licenses"
case $p in
  windows-*) cp "$work/x/tor/tor.exe" "$out/" ;;
  android-*) cp "$work/x/tor/libTor.so" "$out/tor" ;; # Android ships it as a library; a phone app renames it back
  *)
    cp "$work/x/tor/tor" "$out/"
    for lib in "$work"/x/tor/*.so* "$work"/x/tor/*.dylib; do
      if [ -f "$lib" ]; then cp "$lib" "$out/"; fi
    done ;;
esac
for doc in tor openssl libevent zlib zstd-bsd; do
  if [ -f "$work/x/docs/$doc.txt" ]; then cp "$work/x/docs/$doc.txt" "$out/licenses/"; fi
done
# The bundle's own modes are owner-only: whoever installs a package must be able to run it.
find "$out" -type f -exec chmod 644 {} +
chmod 755 "$out"/tor*
echo "tor $VERSION ($p) in $out"

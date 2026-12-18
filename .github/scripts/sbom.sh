#!/usr/bin/env bash
# SPDX SBOMs for a release (release.yml, job sbom):
#   <file>.spdx.json for every release file, read from the file itself: it is unpacked and syft lists what is in it
#     (the Go modules in each binary's build info, the Python package, Tor, …).
#   beluga-<version>-source.spdx.json from the lock files of what ships (Go modules, the desktop's pnpm lock, uv.lock):
#     what a binary can't show, such as the JavaScript bundled into the desktop app.
# A file type with no unpack rule below, or an SBOM that lists nothing, fails the run: no release goes out with a gap.
#   sbom.sh <syft> <version> <dist dir> <out dir>        (run from the repository root)
# POSIX sh code run by bash; tools: tar with zstd, unzip, dpkg-deb, rpm2cpio + cpio, 7z, jq.
set -eu
syft=$1 version=$2 dist=$3 out=$4
work=$(mktemp -d)
trap 'command rm -rf "$work"' EXIT
mkdir -p "$out"

# The SBOM must list something besides the scanned folder itself.
scan() { # <syft source> <name> [syft flags…]
  src=$1 sbom=$2
  shift 2
  "$syft" scan "$src" --quiet --source-name "$sbom" --source-version "$version" -o "spdx-json=$out/$sbom.spdx.json" "$@"
  n=$(jq '[.packages[] | select(.SPDXID | startswith("SPDXRef-DocumentRoot") | not)] | length' "$out/$sbom.spdx.json")
  [ "$n" -gt 0 ] || { echo "::error::the SBOM for $sbom lists no packages"; exit 1; }
  echo "$sbom: $n packages"
}

for f in "$dist"/*; do
  name=$(basename "$f")
  u="$work/$name"
  mkdir -p "$u"
  case $name in
    *.pkg.tar.zst) tar --zstd -xf "$f" -C "$u" ;;
    beluga_p2p-*.tar.gz) # the Python sdist: its metadata is a top-level PKG-INFO, which syft reads only in an .egg-info
      tar -xzf "$f" -C "$u"
      for m in "$u"/*/PKG-INFO; do mkdir -p "${m%/PKG-INFO}/sdist.egg-info" && command cp -f "$m" "${m%/PKG-INFO}/sdist.egg-info/"; done ;;
    *.tar.gz) tar -xzf "$f" -C "$u" ;;
    *.zip | *.apk | *.whl) unzip -q "$f" -d "$u" ;;
    *.deb) dpkg-deb -x "$f" "$u" ;;
    *.rpm) rpm2cpio "$f" | (cd "$u" && cpio -idm --quiet) ;;
    *.AppImage) # its runtime unpacks it (no FUSE needed): a copy made runnable, since artifacts lose the mode
      command cp -f "$f" "$work/app" && chmod +x "$work/app" && (cd "$u" && "$work/app" --appimage-extract >/dev/null) ;;
    *-setup.exe) 7z x -bd -y -o"$u" "$f" >/dev/null ;; # an NSIS installer
    *.exe) command cp -f "$f" "$u/" ;;
    *) echo "::error::no SBOM rule for $name: add one to .github/scripts/sbom.sh"; exit 1 ;;
  esac
  scan "dir:$u" "$name"
done

# Only what ships: not the website, the testbed or the benchmark tools.
scan dir:. "beluga-$version-source" \
  --exclude='./beluga-web/**' --exclude='./testbed/**' --exclude='./beluga-go/internal/bench/**' --exclude='./assets/**'

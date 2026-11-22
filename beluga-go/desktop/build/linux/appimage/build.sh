#!/usr/bin/env bash
# Copyright (c) 2018-Present Lea Anthony
# SPDX-License-Identifier: MIT
# POSIX sh code run by bash (CI checks it with shellcheck --shell=sh). The glob in the final rename was quoted
# and never expanded; fixed.

# Fail on any error or unset variable; trace commands.
set -eux

APP_DIR="${APP_NAME}.AppDir"

# Create the AppDir structure
mkdir -p "${APP_DIR}/usr/bin"
cp -r "${APP_BINARY}" "${APP_DIR}/usr/bin/"
cp "${ICON_PATH}" "${APP_DIR}/"
cp "${DESKTOP_FILE}" "${APP_DIR}/"

case $(uname -m) in
    *x86_64*) arch=x86_64 ;;
    *) arch=aarch64 ;;
esac

# Download linuxdeploy, make it executable, and bundle the application
tool="linuxdeploy-${arch}.AppImage"
wget -q -4 -N "https://github.com/linuxdeploy/linuxdeploy/releases/download/continuous/${tool}"
chmod +x "${tool}"
"./${tool}" --appdir "${APP_DIR}" --output appimage

# Rename the generated AppImage
for f in "${APP_NAME}"*.AppImage; do
    [ "$f" = "${APP_NAME}.AppImage" ] || mv "$f" "${APP_NAME}.AppImage"
done

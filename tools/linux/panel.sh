#!/bin/sh
# SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
#
# The panel for a Linux desktop, with yamabiko beside it:
#
#   sh tools/linux/panel.sh OUT [VERSION]
#
# On a Linux of the processor that it is for (Flutter builds for no other), with
# Go, Flutter and what that needs: clang, cmake, ninja, pkg-config, the headers of
# GTK 3 and bash. It leaves OUT/yamabiko-VERSION-linux-ARCH-panel.tar.gz, the
# archive of a release for that system (deploy/build-release.sh) with the panel in
# it. The panel runs where the C library is at least as new as here: build it on an
# old system.
set -eu
out=${1:?usage: panel.sh OUT [VERSION]}
version=${2:-dev}
cd "$(dirname "$0")/../.."
mkdir -p "$out"
out=$(cd "$out" && pwd)
case $(uname -m) in
x86_64) arch=amd64 its=x64 ;;
aarch64) arch=arm64 its=arm64 ;;
*) echo "panel.sh: Flutter builds for no $(uname -m)" >&2; exit 1 ;;
esac
(cd gui && flutter pub get && flutter build linux --release)
PANEL_DIR="$PWD/gui/build/linux/$its/release/bundle" bash deploy/build-release.sh "$version" "linux/$arch"
mv dist/*"-$version-linux-$arch-panel.tar.gz" "$out/"
rm "dist/SHA256SUMS-$version"
ls -l "$out"

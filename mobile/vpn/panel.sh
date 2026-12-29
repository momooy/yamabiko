#!/bin/sh
# SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
#
#     sh mobile/vpn/panel.sh [release|debug]
#
# builds the panel (gui) and the engine it is drawn by into Frameworks, App.xcframework and
# Flutter.xcframework, which the application holds: on a Mac with Xcode and Flutter. A simulator
# runs the debug one alone.
set -eu
mode=${1:-release}
here=$(cd "$(dirname "$0")" && pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
# Flutter asks for a folder of the system's own, and the panel is no application of its own here:
# it is given one for the while.
cp -R "$here/../../gui" "$work/gui"
cd "$work/gui"
flutter create --platforms=ios --project-name yamabiko_gui . > /dev/null
flags=
for m in debug profile release; do
  [ "$m" = "$mode" ] || flags="$flags --no-$m"
done
flutter build ios-framework $flags --no-plugins --no-codesign --output="$work/out"
mkdir -p "$here/Frameworks"
for f in App Flutter; do
  rm -rf "$here/Frameworks/$f.xcframework"
  mv "$work"/out/*/$f.xcframework "$here/Frameworks/"
done
ls "$here/Frameworks"

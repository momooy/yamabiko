#!/bin/sh
# SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
#
#     sh pack.sh YamabikoVPN.app yamabiko-vpn-unsigned.ipa
#
# packs the application, built without signing, for the holder of a developer identity to
# sign or for TrollStore as it is.
#
# TrollStore goes by the entitlements that a binary carries, and one built unsigned carries
# none: they are put in here. Two of them are in no .entitlements file, since an identity
# puts in its own: who the application is, and whose. Without those two the system runs
# the tunnel and lets the application ask it nothing ("process ... is not entitled to
# establish IPC with plugins of type ..."), and TrollStore adds them only to an
# application that has no entitlement at all.
set -eu
here=$(cd "$(dirname "$0")" && pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
mkdir "$work/Payload"
cp -R "$1" "$work/Payload/"
app=$work/Payload/$(basename "$1")
team=TROLLTROLL # nobody's, and what TrollStore writes for it

entitle() { # entitle FILE BUNDLE
  id=$(/usr/libexec/PlistBuddy -c "Print :CFBundleIdentifier" "$2/Info.plist")
  bin=$2/$(/usr/libexec/PlistBuddy -c "Print :CFBundleExecutable" "$2/Info.plist")
  cp "$1" "$work/entitlements"
  /usr/libexec/PlistBuddy -c "Add :application-identifier string $team.$id" \
    -c "Add :com.apple.developer.team-identifier string $team" "$work/entitlements"
  ldid "-S$work/entitlements" "$bin"
  for has in "<string>$team.$id</string>" "<string>$team</string>" packet-tunnel-provider; do
    ldid -e "$bin" | grep -qF "$has" || { echo "$bin does not carry $has" >&2; exit 1; }
  done
}
for f in "$app"/Frameworks/*.framework; do # the panel, and what draws it
  ldid -S "$f/$(basename "$f" .framework)"
done
entitle "$here/App/App.entitlements" "$app"
entitle "$here/Tunnel/Tunnel.entitlements" "$app/PlugIns/YamabikoTunnel.appex"

rm -f "$2"
out=$(cd "$(dirname "$2")" && pwd)/$(basename "$2")
(cd "$work" && zip -qr "$out" Payload)
ls -la "$out"

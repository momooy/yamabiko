#!/bin/sh
# SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
#
#     sh mobile/bind.sh [OPTION OF gomobile bind ...]
#
# builds the Go core for iOS, Yamabiko.xcframework at the root of the repository, on a Mac with
# Xcode.
#
# Go's standard library knows that a Mac's processor has instructions for AES, and does not look on
# iOS: it did AES in Go there, some forty times slower, and all that the tunnel carries is under it.
# Every processor that iOS runs on has them, so one line of the library says so here.
set -eu
cd "$(dirname "$0")/.."
export GOTOOLCHAIN=local # one that go fetches is where no file can be replaced
work=$(mktemp -d)
cp go.mod go.sum "$work" # go get has them ask for what x/mobile does
trap 'cp "$work/go.mod" "$work/go.sum" .; rm -rf "$work"' EXIT
cpu=$(go env GOROOT)/src/internal/cpu/cpu_arm64_other.go
sed 's/^func osInit() {$/& ARM64.HasAES, ARM64.HasPMULL, ARM64.HasSHA1, ARM64.HasSHA2 = true, true, true, true/' "$cpu" > "$work/cpu.go"
if cmp -s "$cpu" "$work/cpu.go"; then
  echo "bind.sh: $cpu is written otherwise than it was: does this Go look for AES on iOS?" >&2
  exit 1
fi
echo "{\"Replace\": {\"$cpu\": \"$work/cpu.go\"}}" > "$work/overlay.json"
go install golang.org/x/mobile/cmd/gomobile@latest
go install golang.org/x/mobile/cmd/gobind@latest
go get golang.org/x/mobile/bind@latest
PATH=$(go env GOPATH)/bin:$PATH
gomobile init
gomobile bind -target=ios -iosversion=15.0 -overlay "$work/overlay.json" "$@" -o Yamabiko.xcframework ./mobile

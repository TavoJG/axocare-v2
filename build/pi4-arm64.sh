#!/bin/sh
# Cross-build using the compiler/sysroot pinned for the commissioned Pi 4 OS.
set -eu
: "${AXO_CC:?Set AXO_CC to the matching AArch64 C compiler}"
: "${AXO_SYSROOT:?Set AXO_SYSROOT to the pinned Raspberry Pi OS 64-bit sysroot}"
: "${AXO_RELEASE:?Set AXO_RELEASE to the release identifier}"
case "$AXO_SYSROOT" in *' '*|*'"'*|*"'"*) echo 'Sysroot path must not contain spaces or quotes' >&2; exit 1;; esac
if [ "$(go env GOVERSION)" != go1.27.3 ]; then
  echo 'Build requires pinned Go 1.27.3' >&2
  exit 1
fi
mkdir -p dist
export GOOS=linux GOARCH=arm64 CGO_ENABLED=1
export CC="$AXO_CC"
export CGO_CFLAGS="--sysroot=$AXO_SYSROOT -march=armv8-a -O2"
export CGO_LDFLAGS="--sysroot=$AXO_SYSROOT -march=armv8-a"
go build -mod=readonly -trimpath -ldflags "-X main.version=$AXO_RELEASE" -o dist/axocare-pi ./cmd/axocare-pi
go build -mod=readonly -trimpath -o dist/axocare-camera ./cmd/axocare-camera
go version -m dist/axocare-pi > dist/pi4-build.txt
go version -m dist/axocare-camera >> dist/pi4-build.txt
"$AXO_CC" --version >> dist/pi4-build.txt
printf '%s\n' "sysroot=$AXO_SYSROOT" >> dist/pi4-build.txt

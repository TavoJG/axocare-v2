#!/bin/sh
# Build off-device using an explicitly supplied ARMv6 hard-float compiler/sysroot.
set -eu
: "${AXO_CC:?Set AXO_CC to an ARMv6-compatible C compiler}"
: "${AXO_SYSROOT:?Set AXO_SYSROOT to the matching Raspberry Pi OS sysroot}"
: "${AXO_RELEASE:?Set AXO_RELEASE to the release identifier}"
case "$AXO_SYSROOT" in *' '*|*'"'*|*"'"*) echo 'Sysroot path must not contain spaces or quotes' >&2; exit 1;; esac
if [ "$(go env GOVERSION)" != go1.27.3 ]; then
  echo 'Build requires pinned Go 1.27.3' >&2
  exit 1
fi
mkdir -p dist
export GOOS=linux GOARCH=arm GOARM=6 CGO_ENABLED=1
export CC="$AXO_CC"
export CGO_CFLAGS="--sysroot=$AXO_SYSROOT -march=armv6 -mfpu=vfp -mfloat-abi=hard -O2"
export CGO_LDFLAGS="--sysroot=$AXO_SYSROOT -march=armv6 -mfpu=vfp -mfloat-abi=hard"
go build -mod=readonly -trimpath -ldflags "-X main.version=$AXO_RELEASE" -o dist/axocare-pi ./cmd/axocare-pi
go version -m dist/axocare-pi > dist/axocare-pi.build.txt
"$AXO_CC" --version >> dist/axocare-pi.build.txt
printf '%s\n' "sysroot=$AXO_SYSROOT" >> dist/axocare-pi.build.txt

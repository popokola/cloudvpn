#!/bin/bash
set -euo pipefail

export PATH="/opt/homebrew/bin:/usr/local/bin:$PATH"
source_dir="${SRCROOT:?}/build/dependencies/wireguard-apple/Sources/WireGuardKitGo"
if [[ ! -f "$source_dir/go.mod" ]]; then
    echo "error: Sources WireGuardKit introuvables dans $source_dir"
    exit 1
fi

work="$PROJECT_TEMP_DIR/wireguard"
mkdir -p "$work" "$BUILT_PRODUCTS_DIR"
export GOCACHE="$work/cache" GOMODCACHE="$work/modules"
export CGO_ENABLED=1 GOOS=darwin
cd "$source_dir"

libraries=()
for arch in $ARCHS; do
    case "$arch" in
        arm64) export GOARCH=arm64 ;;
        x86_64) export GOARCH=amd64 ;;
        *) echo "error: Architecture non prise en charge : $arch"; exit 1 ;;
    esac
    export CGO_CFLAGS="-isysroot \"$SDKROOT\" -arch $arch -mmacosx-version-min=$MACOSX_DEPLOYMENT_TARGET"
    export CGO_LDFLAGS="$CGO_CFLAGS"
    output="$work/libwg-go-$arch.a"
    go build -trimpath -buildmode=c-archive -o "$output" .
    libraries+=("$output")
done

xcrun lipo -create "${libraries[@]}" -output "$BUILT_PRODUCTS_DIR/libwg-go.a"

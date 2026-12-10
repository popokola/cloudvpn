#!/bin/bash
set -euo pipefail

root="$(cd "$(dirname "$0")" && pwd)"
revision=2fec12a6e1f6e3460b6ee483aa00ad29cddadab1
dependency="$root/build/dependencies/wireguard-apple"

if [[ ! -d "$dependency/.git" ]]; then
    mkdir -p "$(dirname "$dependency")"
    checkout="$(mktemp -d "$(dirname "$dependency")/checkout.XXXXXX")"
    trap 'rm -rf "$checkout"' EXIT
    git -C "$checkout" init -q
    git -C "$checkout" fetch -q --depth 1 https://github.com/WireGuard/wireguard-apple.git "$revision"
    git -C "$checkout" checkout -q --detach FETCH_HEAD
    mv "$checkout" "$dependency"
fi
if [[ "$(git -C "$dependency" rev-parse HEAD)" != "$revision" ]]; then
    echo "La révision WireGuardKit dans $dependency ne correspond pas à celle du projet." >&2
    exit 1
fi

# The upstream manifest uses macOS 12 and iOS 15 constants introduced in Swift 5.5.
sed -i '' '1s/swift-tools-version:5\.3/swift-tools-version:5.5/' "$dependency/Package.swift"
# Recent Darwin SDKs require an explicit import for the BSD integer aliases here.
header="$dependency/Sources/WireGuardKitC/WireGuardKitC.h"
if ! grep -Fq '#include <sys/types.h>' "$header"; then
    sed -i '' '/^#include "key.h"/i\
#include <sys/types.h>
' "$header"
fi
xcodegen generate --spec "$root/project.yml"

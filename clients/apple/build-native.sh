#!/bin/bash
set -euo pipefail

root="$(cd "$(dirname "$0")" && pwd)"
project="$root/CloudVPNTunnel.xcodeproj"
derived_data="$root/build"
if [[ "${1:-}" == "--check" ]]; then
    derived_data="$derived_data/unsigned"
fi
bundle="$derived_data/Build/Products/Release/CloudVPNTunnel.app"

if [[ "$(uname -s)" != Darwin ]]; then
    echo "La compilation du module VPN nécessite Xcode sur macOS." >&2
    exit 1
fi

if [[ -x "$root/build/tools/xcodegen/bin/xcodegen" ]]; then
    export PATH="$root/build/tools/xcodegen/bin:$PATH"
fi
if [[ ! -d "$project" || "$root/project.yml" -nt "$project/project.pbxproj" ||
      "$root/Host/SystemExtension.swift" -nt "$project/project.pbxproj" ||
      "$root/Tunnel/main.swift" -nt "$project/project.pbxproj" ]]; then
    if ! command -v xcodegen >/dev/null; then
        echo "Installe XcodeGen (brew install xcodegen) pour générer le projet VPN." >&2
        exit 1
    fi
    bash "$root/prepare.sh"
fi

build_args=(
    -project "$project" -scheme CloudVPNTunnel -configuration Release
    -destination 'platform=macOS,arch=arm64' -derivedDataPath "$derived_data"
    'CODE_SIGN_IDENTITY=Apple Development'
)
if [[ "${1:-}" == "--check" ]]; then
    build_args+=("CODE_SIGNING_ALLOWED=NO")
elif [[ $# -ne 0 ]]; then
    echo "Usage: bash clients/apple/build-native.sh [--check]" >&2
    exit 1
elif [[ -n "${CLOUDVPN_APPLE_TEAM:-}" ]]; then
    if [[ ! "$CLOUDVPN_APPLE_TEAM" =~ ^[A-Z0-9]{10}$ ]]; then
        echo "CLOUDVPN_APPLE_TEAM doit contenir le Team ID Apple de 10 caractères." >&2
        exit 1
    fi
    build_args+=("DEVELOPMENT_TEAM=$CLOUDVPN_APPLE_TEAM")
fi

if ! xcodebuild "${build_args[@]}" build; then
    echo "Le module VPN macOS n’a pas compilé. Vérifie l’erreur Xcode ci-dessus et la signature des deux cibles." >&2
    exit 1
fi

provider="dev.c6x.cloudvpn.tunnelhost.packet-tunnel"
extension="$bundle/Contents/Library/SystemExtensions/$provider.systemextension"
plist="$extension/Contents/Info.plist"
if [[ ! -x "$bundle/Contents/MacOS/CloudVPNTunnel" ||
      ! -x "$extension/Contents/MacOS/$provider" ||
      -d "$bundle/Contents/PlugIns/PacketTunnel.appex" ]]; then
    echo "Le bundle VPN attendu est incomplet : $bundle" >&2
    exit 1
fi

[[ "$(plutil -extract CFBundlePackageType raw "$plist")" == SYSX ]]
[[ "$(plutil -extract CFBundleIdentifier raw "$plist")" == "$provider" ]]
[[ "$(plutil -extract CFBundleShortVersionString raw "$plist")" == "$(plutil -extract CFBundleShortVersionString raw "$bundle/Contents/Info.plist")" ]]
[[ "$(plutil -extract NetworkExtension.NEMachServiceName raw "$plist")" == *dev.c6x.cloudvpn.network.PacketTunnel ]]
[[ "$(/usr/libexec/PlistBuddy -c 'Print :NetworkExtension:NEProviderClasses:com.apple.networkextension.packet-tunnel' "$plist")" == "PacketTunnel.PacketTunnelProvider" ]]
if [[ "${1:-}" != "--check" ]]; then
    codesign --verify --deep --strict "$bundle"
fi

#!/bin/bash
set -euo pipefail

root="$(cd "$(dirname "$0")" && pwd)"
project="$root/CloudVPNTunnel.xcodeproj"
derived_data="$root/build"
bundle="$derived_data/Build/Products/Release/CloudVPNTunnel.app"

if [[ "$(uname -s)" != Darwin ]]; then
    echo "La compilation du module VPN nécessite Xcode sur macOS." >&2
    exit 1
fi

if [[ ! -d "$project" ]]; then
    if ! command -v xcodegen >/dev/null; then
        echo "Installe XcodeGen (brew install xcodegen) pour générer le projet VPN." >&2
        exit 1
    fi
    bash "$root/prepare.sh"
    echo "Projet généré. Ouvre $project et sélectionne ton équipe Apple dans Signing & Capabilities pour les deux cibles." >&2
    exit 1
fi

build_args=(
    -project "$project" -scheme CloudVPNTunnel -configuration Release
    -destination 'platform=macOS,arch=arm64' -derivedDataPath "$derived_data"
    'CODE_SIGN_IDENTITY=Apple Development'
)
if [[ -n "${CLOUDVPN_APPLE_TEAM:-}" ]]; then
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

if [[ ! -x "$bundle/Contents/MacOS/CloudVPNTunnel" ||
      ! -d "$bundle/Contents/PlugIns/PacketTunnel.appex" ]]; then
    echo "Le bundle VPN attendu est incomplet : $bundle" >&2
    exit 1
fi

codesign --verify --deep --strict "$bundle"

# CloudVPN Desktop

Le client Electron utilise l’API `https://apicloudvpn.c6x.dev`. Il affiche les sessions VPN du compte et, sur macOS avec le module signé, démarre et arrête le tunnel de la session choisie. Crée d’abord un VPS depuis le dashboard web pour avoir une session à connecter.

## Démarrer l’interface

Depuis la racine du dépôt, avec Node.js 22.12 ou plus récent.

```sh
cd clients/desktop
pnpm install
pnpm start
```

Le mot de passe sert à la connexion, puis le processus Electron conserve le cookie en mémoire jusqu’à la déconnexion ou à la fermeture de l’app. Pour utiliser une autre API en développement, définis `CLOUDVPN_API_ORIGIN` avec une origine HTTPS sans barre finale.

## Compiler le module VPN sur un Mac Apple Silicon

Prérequis de développement : macOS 14 ou plus récent, Xcode, XcodeGen, Go et une équipe inscrite à l’Apple Developer Program avec la capacité Network Extensions. Une Personal Team gratuite ne peut pas provisionner cette extension. XcodeGen peut s’installer avec `brew install xcodegen`.

Depuis la racine du dépôt :

```sh
bash clients/apple/prepare.sh
open clients/apple/CloudVPNTunnel.xcodeproj
```

Dans **Signing & Capabilities** de Xcode, sélectionne la même équipe pour `CloudVPNTunnel` et `PacketTunnel`. Utilise les identifiants de bundle de ton équipe si les identifiants `dev.c6x.cloudvpn.tunnelhost` et `dev.c6x.cloudvpn.tunnelhost.packet-tunnel` ne sont pas disponibles. Dans ce cas, reporte également l’identifiant de l’extension dans `providerID` de `clients/apple/Host/CloudVPNTunnel.swift`.

Si l’identité `Apple Development` manque, ajoute ton compte dans **Xcode → Settings → Accounts**, puis crée ou récupère le certificat via **Manage Certificates…**. Active **Automatically manage signing** sur les deux cibles.

Tu peux aussi passer l’identifiant Apple de l’équipe pour les deux cibles via `CLOUDVPN_APPLE_TEAM`. Remplace `TON_TEAM_ID` et lance la commande suivante depuis `clients/desktop`.

```sh
CLOUDVPN_APPLE_TEAM=TON_TEAM_ID pnpm run package:mac
```

```sh
bash clients/apple/build-native.sh
pnpm --dir clients/desktop start
```

Sélectionne un profil disponible dans **Sessions actives**, clique sur **Connecter**, puis autorise la configuration VPN si macOS le demande. Le client transmet le profil à l’extension native en mémoire. Le tunnel se ferme à l’échéance de la session.

Pour compiler le module signé et assembler un bundle de développement local, lance ces commandes depuis la racine du dépôt.

```sh
cd clients/desktop
pnpm run package:mac
```

Le bundle est généré dans `release/`. La signature et la distribution publique de l’application complète nécessitent une configuration Apple adaptée au canal de distribution. L’interface Electron est commune. Les modules VPN Windows et Linux restent à intégrer.

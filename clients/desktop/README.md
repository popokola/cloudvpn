# CloudVPN Desktop

Le client Electron utilise l’API `https://apicloudvpn.c6x.dev`. Après l’écran de démarrage, connecte-toi à ton compte pour choisir un VPN parmi tes profils prêts, individuels ou partagés. Si aucun profil n’est prêt, l’app affiche « Aucun VPN disponible ». Les profils se préparent depuis le tableau de bord web.

## Démarrer l’interface

Depuis la racine du dépôt, avec Node.js 22.12 ou plus récent et pnpm.

```sh
cd clients/desktop
pnpm install
pnpm start
```

Dans l’application macOS assemblée, le couple de jetons est enregistré automatiquement dans un fichier chiffré. La clé de déchiffrement est protégée par Secure Enclave et son utilisation ne déclenche pas d’authentification locale. L’app vérifie la session auprès de l’API à la relance. Le jeton d’accès dure 15 minutes. À son expiration, l’app renouvelle les deux jetons automatiquement. Le jeton de renouvellement est à usage unique et expire après 30 jours sans renouvellement. La déconnexion efface les jetons locaux et demande leur révocation au serveur. Les anciennes sessions et les anciennes API conservent la limite de 12 heures jusqu’à une nouvelle connexion sur une API à jour. Le mot de passe sert uniquement à la connexion.

Dans **Compte → Apparence**, choisis le mode système, clair ou sombre. Le bouton d’ouverture du tableau de bord web est réservé aux admins. Pour utiliser une autre API en développement, définis `CLOUDVPN_API_ORIGIN` avec une origine HTTPS sans barre finale.

## Compiler l’application macOS

Depuis `clients/desktop`, sur un Mac Apple Silicon avec Xcode ou les Command Line Tools.

```sh
pnpm run package:mac
```

L’application est générée dans `release/CloudVPN-darwin-arm64/CloudVPN.app`. Ce build destiné au développement local utilise une signature ad hoc et désactive le Hardened Runtime pour permettre à macOS de charger le framework Electron sans identifiant d’équipe Apple. La connexion au tunnel est suspendue.

## Reprendre le développement du tunnel macOS

Les sources de l’extension restent dans `clients/apple/`. Pour compiler ce module séparément, utilise macOS 14 ou plus récent, Xcode, XcodeGen, Go et une équipe inscrite à l’Apple Developer Program avec la capacité Network Extensions.

Depuis la racine du dépôt.

```sh
bash clients/apple/prepare.sh
open clients/apple/CloudVPNTunnel.xcodeproj
```

Dans **Signing & Capabilities** de Xcode, sélectionne la même équipe pour `CloudVPNTunnel` et `PacketTunnel`. Si tu changes les identifiants de bundle, reporte celui de l’extension dans `providerID` de `clients/apple/Host/CloudVPNTunnel.swift`. Tu peux aussi passer l’identifiant de l’équipe avec la variable `CLOUDVPN_APPLE_TEAM` lors de la compilation.

```sh
bash clients/apple/build-native.sh
```

Les gestionnaires Electron du tunnel sont conservés en commentaire dans `main.mjs`.

## Windows x64

Le workflow CloudVPN Windows génère un installateur de test non signé dans les artefacts GitHub Actions. Il ne crée aucune release. Pour le construire localement sous Windows x64 avec Node 24, Go 1.25, PowerShell 7 et Inno Setup 6, lancer depuis la racine du dépôt :

```powershell
pwsh -File clients/windows/build.ps1
```

Lancer `clients/desktop/release/CloudVPN-Setup-x64.exe` avec les droits administrateur. Le paquet contient WireGuardNT et installe CloudVPNControl ainsi qu’un unique service de tunnel WireGuardTunnel$CloudVPN. Electron reste sans élévation. Les commandes sont réservées à la session console locale. Le profil temporaire est chiffré par Windows sous le compte du service. Fermer l’app coupe le tunnel. Les jetons de connexion sont chiffrés par Electron avec le compte Windows et renouvelés à la relance si nécessaire. Si le téléchargement du profil répond 404, le client demande le QR authentifié du même VPS, puis le décode en mémoire et vérifie l’adresse du serveur avant de contacter le service.

Pour tester, choisir un VPS, cliquer sur Connecter puis vérifier l’adresse de sortie et les DNS. Choisir ensuite un deuxième VPS et confirmer la bascule. Le tunnel précédent est arrêté avant le démarrage du suivant. Du trafic peut sortir hors VPN pendant cette transition ou après un échec. Vérifier également l’expiration, la fermeture, la déconnexion et le retour aux routes normales. Le test automatisé de l’installateur n’utilise aucun vrai profil.

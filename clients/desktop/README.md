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

## Tunnel natif macOS

Le projet XcodeGen dans `clients/apple` produit une application hôte `CloudVPNTunnel.app`. Elle contient le fournisseur WireGuardKit dans `Contents/Library/SystemExtensions/dev.c6x.cloudvpn.tunnelhost.packet-tunnel.systemextension`. La préversion Electron publique reste indépendante de cet hôte et son tunnel est désactivé.

### Vérification sans compte Apple

Avec macOS 14 ou plus récent sur Apple Silicon, Xcode, XcodeGen et Go dans le PATH, exécuter depuis la racine du dépôt.

```sh
bash clients/apple/build-native.sh --check
```

Le script prépare WireGuardKit et génère le projet si nécessaire. Il compile dans `clients/apple/build/unsigned` et vérifie le dossier d’intégration, les exécutables, la version, le service Mach et la classe du fournisseur. Ce contrôle ne demande aucune activation à macOS. Relancer `bash clients/apple/prepare.sh` après ajout de fichiers Swift pour régénérer le projet.

### Développement signé

Sélectionner la même équipe dans les deux cibles de `clients/apple/CloudVPNTunnel.xcodeproj` ou définir `CLOUDVPN_APPLE_TEAM`. Vérifier les profils Network Extensions, la capacité System Extension de l’hôte et le groupe d’applications de l’extension. Puis exécuter `bash clients/apple/build-native.sh`. Le résultat signé est attendu dans `clients/apple/build/Build/Products/Release`.

L’intégration prévue utilise un hôte signé dans `/Applications/CloudVPNTunnel.app`. L’hôte accepte les commandes `activate`, `deactivate`, `status`, `connect` et `disconnect`. La première connexion soumet une demande d’activation à macOS et attend au plus deux minutes pour l’autorisation. Le profil passe par l’entrée standard. Une déconnexion conserve l’extension installée. Les commandes de modification exigent un tunnel inactif.

### Avant distribution directe

- Pour les profils Developer ID, régler `CLOUDVPN_NETWORK_CAPABILITY` sur `packet-tunnel-provider-systemextension` dans les deux cibles. Le projet utilise `packet-tunnel-provider` pour Apple Development. Vérifier les droits effectifs des deux signatures et la notarisation.
- Incrémenter `MARKETING_VERSION` ou, pour une même version, `CURRENT_PROJECT_VERSION` pour permettre le remplacement. Tester l’autorisation, le refus, la mise à niveau et la désactivation sur un Mac avec profils valides.
- Prévoir l’installation et la mise à jour de l’hôte avec Electron. Vérifier la signature et l’équipe de l’hôte avant de lui transmettre un profil. Réactiver ensuite les gestionnaires macOS dans `main.mjs` et `preload.cjs` et tester la connexion réelle, l’expiration et la déconnexion.

## Windows x64

Le workflow CloudVPN Windows génère un installateur de test non signé dans les artefacts GitHub Actions. Il ne crée aucune release. Pour le construire localement sous Windows x64 avec Node 24, Go 1.25, PowerShell 7 et Inno Setup 6, lancer depuis la racine du dépôt :

```powershell
pwsh -File clients/windows/build.ps1
```

Lancer `clients/desktop/release/CloudVPN-Setup-x64.exe` avec les droits administrateur. Le paquet contient WireGuardNT et installe CloudVPNControl ainsi qu’un unique service de tunnel WireGuardTunnel$CloudVPN. Electron reste sans élévation. Les commandes sont réservées à la session console locale. Le profil temporaire est chiffré par Windows sous le compte du service. Fermer l’app coupe le tunnel. Les jetons de connexion sont chiffrés par Electron avec le compte Windows et renouvelés à la relance si nécessaire. Si le téléchargement du profil répond 404, le client demande le QR authentifié du même VPS, puis le décode en mémoire et vérifie l’adresse du serveur avant de contacter le service.

Pour tester, choisir un VPS, cliquer sur Connecter puis vérifier l’adresse de sortie et les DNS. Choisir ensuite un deuxième VPS et confirmer la bascule. Le tunnel précédent est arrêté avant le démarrage du suivant. Du trafic peut sortir hors VPN pendant cette transition ou après un échec. Vérifier également l’expiration, la fermeture, la déconnexion et le retour aux routes normales. Le test automatisé de l’installateur n’utilise aucun vrai profil.

## Statistiques d’utilisation

Sur Windows, le service lit les compteurs WireGuardNT quand le tunnel a reçu une réponse WireGuard récente. Le client calcule les octets reçus et envoyés, le temps observé et le temps de connexion confirmé. Le pourcentage de temps sous VPN est le rapport des deux durées cumulées sur les appareils suivis. Une même heure passée sur deux appareils représente deux heures de suivi. Ce pourcentage ne mesure ni les menaces bloquées ni la sécurité d’un site.

Les deux applications affichent les totaux du compte par jour, mois et année. La version Mac sans extension signée consulte les mesures synchronisées par les autres appareils. Les périodes suivent le calendrier local à partir de tranches horaires UTC. Seules les données mesurées après installation sont disponibles.

Le client conserve un fichier de compteurs par compte dans son dossier de données. Chaque minute, il envoie les tranches modifiées à `POST /api/me/usage` avec un identifiant aléatoire propre à l’installation et au compte. Aucun site consulté, nom de VPS, clé ou adresse IP ne figure dans ces mesures. Le serveur conserve le maximum par compteur et par tranche pour tolérer les reprises. `GET /api/me/usage` renvoie les agrégats du compte authentifié. Le client exclut sa propre installation via `except` pour ajouter ses compteurs locaux en temps réel.

Déployer le backend avant les clients. La table `cloudvpn_usage` est créée au démarrage de l’API Turso. En mode fichier, les données sont incluses dans `dashboard.json`. La fenêtre consultable est de 400 jours. Les anciennes mesures sont purgées lors des mises à jour du compte concerné. Sans accès à l’API, les mesures locales restent en attente de synchronisation.

## Publier une version desktop

La [page des téléchargements](https://github.com/popokola/cloudvpn/releases/latest) reste accessible sans compte. Pour une nouvelle version, mettre à jour le numéro dans `clients/desktop/package.json` et son verrou npm avec `npm version patch --no-git-tag-version` depuis ce dossier. Après vérification et commit, créer un tag annoté sur le commit à publier. Exemple depuis la racine pour la prochaine correction après 0.1.4.

```sh
git tag -a v0.1.5 -m "CloudVPN 0.1.5"
git push origin refs/tags/v0.1.5
```

Le workflow CloudVPN Desktop Release vérifie la concordance du tag et de la version Electron. Il réutilise les tests Windows et contrôle la signature ad hoc et la version du paquet macOS. La publication attend les deux builds. La release contient l’installateur Windows x64, la préversion macOS 14+ Apple Silicon sans tunnel et `SHA256SUMS.txt`. Les empreintes vérifient l’intégrité des fichiers. La signature de l’éditeur reste à mettre en place avant l’installation automatique.

## Consulter la dernière version

Après déploiement du backend, ces requêtes publiques renvoient les métadonnées du paquet correspondant.

```sh
curl -fsS 'https://apicloudvpn.c6x.dev/api/updates?platform=windows&arch=x64'
curl -fsS 'https://apicloudvpn.c6x.dev/api/updates?platform=macos&arch=arm64'
```

La réponse contient `version` sans préfixe v, `platform`, `arch`, `preview`, `downloadUrl` et `sha256`. Le serveur lit la dernière release GitHub publique et conserve la réponse cinq minutes en mémoire par instance. Il renvoie HTTP 400 pour une cible inconnue et 503 si GitHub ou le paquet est indisponible.

Le serveur limite cette route à 10 appels par minute par IP et par instance. La réponse HTTP 429 indique le délai dans `Retry-After`. Derrière un proxy, configurer `CLOUDVPN_TRUSTED_PROXIES` pour identifier les visiteurs. Prévoir aussi un filtrage en amont contre les attaques distribuées.

## Mises à jour dans l’application

Installer manuellement la version 0.1.4 depuis la 0.1.3. Ensuite, le client vérifie les versions au lancement, toutes les six heures et dans **Compte**. Si la route renvoie 404, il consulte directement la dernière release publique GitHub. Une limitation HTTP 429 ne déclenche aucun repli sur GitHub.

Une notification permet de télécharger le paquet en arrière-plan. Le processus principal construit lui-même le lien GitHub et vérifie SHA-256 après téléchargement et avant installation. Sans signature d’éditeur, ces contrôles reposent sur la confiance accordée aux métadonnées de la release. L’installation demande toujours confirmation.

- **Windows x64** — Déconnecter le VPN avant de confirmer. L’application ouvre Inno Setup et se ferme. Accepter l’élévation Windows et suivre l’assistant pour relancer CloudVPN.
- **macOS 14+ Apple Silicon** — Conserver le nom CloudVPN.app dans un dossier accessible en écriture. La préversion sans tunnel vérifie le bundle, la version et la signature ad hoc avant l’échange atomique et le redémarrage.

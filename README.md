# CloudVPN Go

CloudVPN est un tableau de bord multi-utilisateur pour créer des VPS WireGuard temporaires sur Vultr, Hetzner ou Linode. Chaque utilisateur standard peut avoir un seul VPS à la fois, pendant quatre heures maximum. L’administrateur peut créer plusieurs VPS et choisir une durée allant jusqu’à 32 jours. Il gère les comptes, consulte les sessions de tous les utilisateurs, peut supprimer des VPS et voit le journal des créations et des suppressions. Chaque profil WireGuard est accessible à son propriétaire.

## Client desktop

[Télécharger CloudVPN sur GitHub Releases](https://github.com/popokola/cloudvpn/releases/latest). Choisis `CloudVPN-Setup-x64.exe` pour Windows x64 (installateur non signé). Sur Mac Apple Silicon, la préversion permet uniquement de tester l’interface. **Aucun trafic ne passe par un VPN sur cette préversion macOS.**

Le [client Electron](clients/desktop/README.md) utilise l’API CloudVPN. Son module VPN macOS et le projet Xcode se trouvent dans `clients/apple/`.

## Client mobile

Le [client Expo pour iOS et Android](clients/mobile/README.md) utilise la même API pour la connexion au compte et la liste des sessions.

## Démarrer en local

Le frontend React est dans `frontend/`. L’API Go, ses tests et son schéma SQL sont dans `backend/`. Lance les commandes Go depuis la racine du projet pour que `./state` désigne le bon dossier de travail.

Il faut Go 1.25 ou plus récent et Node.js 22 ou plus récent. Copie `.env.example` dans `.env` si tu n’as pas déjà ce fichier, puis renseigne les variables suivantes.

| Variables | Usage |
| --- | --- |
| `CLOUDVPN_ADMIN_EMAIL`, `CLOUDVPN_ADMIN_PASSWORD` | Premier compte administrateur. Choisis un mot de passe d’au moins 12 caractères. Après le premier démarrage, les changements se font dans **Mon profil**. |
| `VULTR_API_KEY`, `VULTR_OS_ID` | Clé API Vultr et ID de l’image Ubuntu 24.04. |
| `HCLOUD_TOKEN`, `HCLOUD_SERVER_TYPE` | Jeton de projet Hetzner en lecture et écriture. Le type par défaut est `cx23`. |
| `LINODE_TOKEN`, `LINODE_PLAN` | Jeton Linode avec accès en lecture et écriture aux instances. Le plan par défaut est `g6-nanode-1`. |

Dans **Administration → Réglages**, définis le plafond Vultr par VPS pour la durée sélectionnée (par défaut 0,95 $ US) et le plan préféré. Avant le premier enregistrement, CloudVPN reprend le premier ID de l’ancienne variable `VULTR_PLAN` si elle est renseignée. Un champ vide active le choix du moins cher à chaque création.

CloudVPN compare les offres Cloud Compute avec stockage local et IPv4, les deux variantes VX1 NVMe et, s’il est compatible, le plan préféré. Il retient le plan préféré disponible dans le budget ou l’offre compatible disponible la moins chère. Au choix de la ville, CloudVPN vérifie la disponibilité régionale et utilise un catalogue tarifaire conservé une heure. Le formulaire recalcule le total quand la durée change, hors remises, taxes et frais annexes. Un avertissement s’affiche au-delà de 5 $ US par mois au tarif catalogue. À la création, l’API recharge les prix et les disponibilités en direct pour vérifier le plafond.

```sh
chmod 600 .env
set -a
source .env
set +a
go run ./backend
```

Dans un autre terminal, lance le frontend.

```sh
cd frontend
npm ci
npm run dev
```

Ouvre [le tableau de bord local](http://127.0.0.1:5173). En développement, Vite transmet les appels `/api` au backend Go sur `127.0.0.1:8080`. Garde `VITE_API_ORIGIN` vide pour utiliser ce proxy. Pour appeler directement une autre API, renseigne `VITE_API_ORIGIN` côté Vite et autorise l’origine du frontend avec `CLOUDVPN_WEB_ORIGINS` côté API.

Pour utiliser CloudVPN, connecte-toi avec le compte initial, puis utilise **Utilisateurs** pour créer et gérer les comptes standards. Désactiver un compte révoque ses connexions au tableau de bord et laisse le nettoyage des VPS suivre son échéance. Avant de supprimer un compte, nettoie ses sessions VPS dans **Sessions actives**. Le compte administrateur est protégé. Le mot de passe actuel est demandé pour modifier l’e-mail ou le mot de passe. Une seule instance de CloudVPN doit utiliser le dossier de données. Le premier lancement du tableau de bord affecte une éventuelle session de l’ancienne version à l’administrateur.

### Sessions et appareils connectés

Dans **Mon profil → Sécurité → Appareils connectés**, chaque ligne correspond à une session. Deux navigateurs sur le même ordinateur peuvent donc apparaître séparément. La date indique la dernière émission des jetons. Déconnecter une session révoque son accès au compte et son renouvellement. Les profils WireGuard et les VPS ont leur propre cycle de vie.

Le web utilise `POST /api/login?client=web` puis `POST /api/web/refresh` avec deux cookies HttpOnly, SameSite Strict et Secure en production. L’accès dure 15 minutes. Chaque renouvellement remplace les deux jetons et ouvre une nouvelle période de 30 jours. Les sessions classiques restent limitées à 12 heures. Déployer l’API avant le frontend. Au démarrage, la migration Turso ajoute automatiquement `device_id` et `client` à `cloudvpn_login_sessions`.

### Statistiques web

Chaque membre consulte son trafic et son temps sous VPN par jour, mois ou année. Les administrateurs voient le cumul de tous les appareils et les dix comptes qui ont transféré le plus de données sur la période. Le taux de protection correspond au temps cumulé sous VPN divisé par le temps suivi sur les appareils. Plusieurs appareils actifs en même temps cumulent leurs durées.

Les mesures horaires conservées 400 jours proviennent des clients. Elles peuvent différer de la consommation facturée par les fournisseurs. Déploie d’abord l’API, puis le client Windows 0.1.4 qui transmet les volumes par fournisseur. Les mesures antérieures restent dans « Non attribué ».

### Limitation des connexions

Sur `POST /api/login`, chaque paire IP et e-mail dispose de cinq tentatives par minute. Une adresse IP peut cumuler vingt échecs en dix minutes, tous comptes confondus. Le serveur réserve une place pendant chaque vérification et répond en cas de dépassement avec HTTP 429 et le délai restant dans `Retry-After`. Les compteurs en mémoire sont propres à chaque instance et repartent à zéro au redémarrage. Le renouvellement des sessions et les opérations VPN restent inchangés.

Sur Coolify avec `CLOUDVPN_BEHIND_PROXY=true`, renseigne dans `CLOUDVPN_TRUSTED_PROXIES` uniquement les adresses CIDR des proxys qui renseignent correctement `X-Forwarded-For`, séparées par des virgules. Utilise /32 pour une IPv4 unique ou /128 pour une IPv6 unique. Si la liste est vide, tous les utilisateurs qui passent par le même proxy partagent son quota IP.

## Base Turso

Configure les variables suivantes dans le fichier `.env` local, ou dans l’environnement de la Machine Fly.io. Utilise l’URL de ta base Turso pour `TURSO_DATABASE_URL`. Garde le jeton dans un secret Fly ou un fichier `.env` privé.

| Variable | Valeur |
| --- | --- |
| `TURSO_DATABASE_URL` | `libsql://ma-base-mon-organisation.turso.io` |
| `TURSO_AUTH_TOKEN` | Jeton de la base CloudVPN avec accès en lecture et écriture. Crée-le depuis le tableau de bord Turso ou avec `turso db tokens create cloudvpn`. |

CloudVPN applique le [schéma SQL](backend/turso-schema.sql) au démarrage. Tu peux aussi exécuter ce fichier dans la console SQL de Turso. Le démarrage ajoute également la colonne `preferences` aux bases existantes. Turso conserve le thème et le dernier choix de fournisseur, de destination, de durée et de mode de connexion par compte. Le schéma crée les tables `cloudvpn_users`, `cloudvpn_login_sessions`, `cloudvpn_vps_sessions`, `cloudvpn_audit_log` et `cloudvpn_store_state`. Le journal enregistre les connexions réussies, les déconnexions, les créations et modifications de comptes et les opérations sur les VPS. Seules les empreintes des mots de passe et des jetons de connexion sont stockées. Les profils WireGuard contiennent des clés privées, donc limite l’accès à cette base.

Pour transférer les données locales, lance d’abord CloudVPN sur la machine qui possède le dossier `state`, avec les réglages Turso actifs. À la première connexion à une base vide, il importe les comptes, les VPS et le journal en une transaction. Les identifiants restent valides et les connexions actives seront persistantes dans Turso après la prochaine connexion. Une base déjà initialisée prend le relais au démarrage. Le fichier `dashboard.json` reste disponible comme sauvegarde de la migration.

### Profils WireGuard

Depuis **Sessions actives**, télécharge le profil `cloudvpn-<destination>.conf`, importe-le dans WireGuard, puis active le tunnel. Depuis le tableau de bord exécuté sur ton Mac, le bouton **Importer dans WireGuard** devient disponible après le lancement du téléchargement. Si l’automatisation macOS est bloquée, utilise ⌘O dans WireGuard et sélectionne le profil téléchargé. Pour générer un QR localement, installe `qrencode`. Le conteneur Fly.io l’inclut déjà.

Depuis Coolify sur macOS, télécharge le profil, ouvre WireGuard depuis le Mac et utilise ⌘O pour sélectionner le fichier téléchargé et confirmer l’import.

Le mode automatique est réservé à l’administrateur sur un hôte Linux local avec `wireguard-tools`, `resolvconf`, `iputils-ping` et les privilèges nécessaires à `wg-quick`. En mode import, l’affichage du profil indique que le VPS a reçu une adresse IP. L’initialisation WireGuard peut encore être en cours côté VPS.

## Préparer le déploiement sur Fly.io

Le `Dockerfile` et `fly.toml` configurent l’API en HTTPS derrière Fly Proxy. Le frontend se déploie séparément. Turso conserve les comptes, les connexions, les sessions VPS, le journal et les préférences. Le volume fournit le dossier de travail local. Garde **une seule Machine**. Elle doit rester allumée pour supprimer les VPS lorsqu’ils expirent.

1. Remplace `cloudvpn-dashboard` dans `fly.toml` par un nom d’application Fly.io unique. La région configurée est Paris (`cdg`).
2. Crée l’application et le volume dans ton organisation Fly.io.

   ```sh
   APP=ton-nom-unique
   fly apps create "$APP"
   fly volumes create cloudvpn_data --app "$APP" --region cdg --size 1
   ```

3. Enregistre `TURSO_AUTH_TOKEN`, les clés fournisseurs et, si la base est vide, les identifiants du premier administrateur avec [Fly Secrets](https://fly.io/docs/apps/secrets/). Tu peux utiliser un fichier local `.env.fly` de lignes `NOM=valeur` sans guillemets d’enveloppe, puis lancer `fly secrets import --app "$APP" < .env.fly`. Renseigne seulement les fournisseurs que tu veux utiliser.
4. Déploie une première Machine et vérifie qu’elle est seule.

   ```sh
   fly deploy --app "$APP" --ha=false
   fly scale count 1 --app "$APP"
   fly status --app "$APP"
   ```

Le nom `<application>.fly.dev` est accepté automatiquement pour l’API. Pour les connexions du frontend, utilise deux domaines HTTPS du même site. Configure le domaine personnalisé de l’API sur Fly.io, renseigne `CLOUDVPN_HOST` avec ce nom et autorise l’origine du frontend avec `CLOUDVPN_WEB_ORIGINS`.

Pour reprendre les VPS déjà gérés en local, importe le dossier local vers Turso avant le premier démarrage sur Fly.io, puis arrête l’instance locale.

## Déployer sur Coolify

Le fichier [compose.yaml](compose.yaml) lance deux services. Configure les deux domaines sur le proxy Coolify et fais pointer leur DNS vers le serveur.

| Service Compose | Domaine HTTPS | Port interne |
| --- | --- | --- |
| `web` | `https://cloudvpn.c6x.dev` | `80` |
| `cloudvpn` | `https://apicloudvpn.c6x.dev` | `8080` |

Le cookie est lié à l’API. Les deux domaines restent sur le même site, et le navigateur envoie le cookie aux requêtes HTTPS autorisées. Renseigne ces valeurs dans Coolify avec le [modèle de variables](.env.coolify.example).

```dotenv
CLOUDVPN_HOST=apicloudvpn.c6x.dev
CLOUDVPN_WEB_ORIGINS=https://cloudvpn.c6x.dev
```

L’origine CORS comprend le protocole et le domaine, sans barre oblique finale. Pour plusieurs frontends, sépare les origines exactes par des virgules. Renseigne sur le service API `TURSO_DATABASE_URL`, `TURSO_AUTH_TOKEN` et les clés des fournisseurs. Si Turso est vide, utilise les identifiants d’administration au premier démarrage ou le dossier de données de l’ancienne instance pour importer son état.

Garde une seule instance d’API pour cette base afin qu’une seule instance traite les expirations. Si une ancienne instance utilise la même base, arrête-la avant le basculement. Conserve le volume existant si tu dois encore importer son état. Une fois l’API déployée, `https://apicloudvpn.c6x.dev/healthz` doit répondre `204`.

### Publication automatique avec GitHub Actions

Sur `main`, le [workflow Docker](.github/workflows/publish-images.yml) construit uniquement les images dont les fichiers ont changé, pour `linux/amd64` et `linux/arm64`. Un changement limité aux clients ou à la documentation ne déclenche aucune publication. Depuis **Actions**, un lancement manuel sur `main` reconstruit les deux images.

Le [build Windows](.github/workflows/windows.yml) s’exécute sur les branches de travail quand le code Windows, le client Electron partagé ou l’icône commune change. Un nouveau push pertinent remplace le build en cours sur la même branche. Le merge sur `main` ne relance pas le build Windows. Un lancement manuel reste possible.

Dans **Settings → Secrets and variables → Actions** sur GitHub, ajoute `DOCKERHUB_USERNAME` et `DOCKERHUB_TOKEN`. Le token doit pouvoir pousser les images `popokola/cloudvpn-web` et `popokola/cloudvpn-api`.

Chaque image est publiée sous `sha-<SHA complet>`. Le workflow met à jour le tag `:coolify` de chaque image construite si ses fichiers sont encore à jour sur `main`. Il publie aussi le tag de version du frontend lors d’un build web. Compose suit `:coolify` par défaut. Pour fixer une version dans Coolify, renseigne `CLOUDVPN_WEB_IMAGE_TAG` et `CLOUDVPN_API_IMAGE_TAG` avec les tags SHA voulus.

Si la ressource Coolify utilise une copie de Compose saisie dans l’interface, actualise cette copie avec le fichier `compose.yaml` du dépôt.

Pour déclencher automatiquement le redéploiement après la publication d’une ou des deux images, ajoute aussi ces deux secrets GitHub.

- `COOLIFY_DEPLOY_WEBHOOK` contient l’URL HTTPS du webhook de déploiement authentifié de la ressource Compose.
- `COOLIFY_TOKEN` contient un jeton API Coolify doté de la permission de déploiement.

Garde les tags `:coolify` pour suivre chaque publication et désactive le déclenchement Coolify au push Git si tu utilises le webhook GitHub Actions. Sans les deux secrets Coolify, redéploie la ressource manuellement après publication. Compare le SHA affiché sous le profil avec le dernier commit publié du frontend pour vérifier le déploiement. [Documentation Coolify sur les webhooks de déploiement](https://coolify.io/docs/core/automation/deploy-webhooks)

### Publication manuelle des images Docker

Exécute les deux commandes depuis la racine du dépôt. Elles construisent les images pour `linux/amd64` et `linux/arm64`, puis les publient sur Docker Hub.

#### Backend Go

```sh
docker buildx build \
  --builder cloudvpn-builder \
  --platform linux/amd64,linux/arm64 \
  --tag popokola/cloudvpn-api:coolify \
  --push .
```

#### Frontend web

Le Dockerfile du frontend utilise `https://apicloudvpn.c6x.dev` par défaut. Pour une autre API, ajoute `--build-arg VITE_API_ORIGIN=…` avec son origine publique.

La version du frontend commence à `0.40.0`. Pour préparer une nouvelle version, mets à jour `frontend/package.json` et son fichier de verrouillage avec `npm --prefix frontend version <version> --no-git-tag-version`, puis committe les deux fichiers. Construis l’image depuis le commit à publier pour que le SHA affiché sous le profil corresponde au code embarqué.

```sh
web_version=$(node -p "require('./frontend/package.json').version")
web_revision=$(git rev-parse HEAD)

docker buildx build \
  --builder cloudvpn-builder \
  --platform linux/amd64,linux/arm64 \
  --build-arg VITE_BUILD_SHA="$web_revision" \
  --tag "popokola/cloudvpn-web:$web_version" \
  --tag popokola/cloudvpn-web:coolify \
  --push ./frontend
```

Après publication manuelle, redéploie l’application Compose dans Coolify pour qu’elle récupère les images actualisées.

Pour l’API Vultr, autorise l’adresse publique **de sortie du serveur Coolify** dans la liste d’accès Vultr. Vérifie la connexion depuis **Administration → Solde**.

## Activer Linode dans Coolify

1. Dans Akamai Cloud Manager, crée un jeton API pour un utilisateur autorisé à créer, consulter et supprimer les instances. Donne au jeton l’accès `linodes:read_write`.
2. Dans les variables du service API CloudVPN, renseigne `LINODE_TOKEN`. Le plan `LINODE_PLAN` est facultatif et vaut `g6-nanode-1` par défaut. Si tu as collé Compose dans Coolify, actualise-le pour transmettre les deux variables au conteneur API.
3. Redéploie les images web et API du même commit. Vérifie **Administration → Réglages**, puis choisis Linode et une destination dans **Créer un VPN**.

CloudVPN crée à la demande une instance Ubuntu 24.04 et l’initialise avec WireGuard via cloud-init. Le catalogue Linode est mis en cache pendant dix minutes. CloudVPN affiche une entrée par ville parmi les régions principales opérationnelles compatibles avec cloud-init où le plan est disponible. Si plusieurs sites conviennent, CloudVPN retient celui au tarif horaire le plus bas et affiche ce tarif. Les réglages affichent les plans configurés pour Hetzner et Linode. Leurs valeurs se changent dans les variables du service API.

Pour chaque nouveau VPS, CloudVPN enregistre une suppression prévue une minute avant la durée demandée. Pour une heure, le compte à rebours part du moment de la demande et vise 59 minutes, provisionnement inclus. Linode continue de facturer une instance éteinte. La suppression met fin à la facturation. Une indisponibilité de l’API ou un `429` qui dépasse la marge peut entraîner une heure supplémentaire.

La file Linode donne la priorité aux suppressions en attente, espace les créations d’au moins 1,5 seconde et respecte `Retry-After` sur les `429`. Les suppressions à retenter restent enregistrées avec la session. Garde une seule réplique de l’API CloudVPN pour la même base. [Documentation sur les limites Linode](https://techdocs.akamai.com/linode-api/reference/rate-limits)

Dans **Administration → Solde**, CloudVPN estime le coût d’instance des VPS Linode qu’il a créés pendant le mois civil UTC. L’estimation utilise les tarifs enregistrés à la commande, la durée de présence et le plafond mensuel du plan le cas échéant. Les autres instances du compte sont exclues. Les VPS antérieurs dont le tarif n’a pas été enregistré sont signalés. Les taxes, crédits et éventuels frais réseau figurent dans la facturation officielle du compte.

## VPN partagés

Depuis le tableau de bord web, un administrateur peut créer un VPN **Partagé · 5 places**. Dans **VPN actifs**, il voit le nombre de places occupées et peut en attribuer une à un compte actif par son e-mail ou révoquer son profil. Un client peut aussi choisir un serveur libre, puis télécharger son propre profil WireGuard une fois synchronisé. Une place correspond à un profil individuel à importer sur un seul appareil.

Le mode partagé s’applique aux nouveaux VPS créés avec cette option. Il nécessite une API CloudVPN publique en HTTPS, joignable depuis les VPS via `CLOUDVPN_HOST`. Le serveur Ubuntu reçoit à la création un service qui récupère les clés publiques des clients par HTTPS. Le service utilise WireGuard et HTB avec FQ-CoDel si le noyau le permet. Sinon, il utilise une file FIFO courte par client. Il classe le trafic entrant vers les clients sur l’interface WireGuard et marque les envois des clients avant le NAT pour limiter leur débit sur l’interface réseau du VPS. Une instance apparaît comme prête après son premier contact avec l’API, après installation des limites de débit.

Le débit par client est limité séparément dans chaque sens, à 10 Mbit/s par défaut. L’administrateur peut choisir de 1 à 100 Mbit/s à la création du VPS. Les files FQ-CoDel réduisent l’accumulation de paquets sur le VPS quand un client sature sa limite. Le débit total disponible et la latence dépendent aussi du VPS et du trajet réseau.

Les places et les profils sont conservés dans le même stockage que les VPS. La suppression du serveur et son échéance s’appliquent à tous ses profils. Une place révoquée est retirée du serveur à la prochaine synchronisation, normalement toutes les cinq secondes. Si l’API reste inaccessible pendant deux minutes, le service retire temporairement les profils actifs du VPS jusqu’au rétablissement du lien.

CloudVPN vérifie automatiquement l’attribution de l’adresse IP. Sur les nouveaux VPS, `cloudvpn-setup.service` retente l’installation après un échec et `cloudvpn-agent.service` réessaie de joindre l’API. Depuis **VPN actifs**, **Vérifier le serveur** distingue l’adresse IP attribuée par le fournisseur du premier contact de l’agent. Si l’agent reste injoignable, consulte `cloud-init status --long` et `sudo journalctl -u cloudvpn-setup -u cloudvpn-agent -u wg-quick@wg0 -n 80 --no-pager` dans la console du VPS.

### VPN publics

Dans **Créer un VPN → Public**, l’administrateur peut créer un VPS sur Linode, Vultr ou Hetzner avec 1 à 100 places et une limite de 0,1 à 1 000 Mbit/s par client, dans chaque sens. Les comptes CloudVPN réservent une place depuis **VPN actifs**, puis activent le profil téléchargé dans WireGuard. **Se déconnecter et libérer la place** invalide le profil côté serveur. Après environ trois minutes sans signe de connexion WireGuard, y compris si le profil n’a jamais été activé, la place est libérée automatiquement. Chaque nouvelle réservation génère un profil.

Avec un débit sortant de référence de 1 000 Mbit/s et un budget de 85 %, le calculateur propose 85 Mbit/s pour 10 connexions ou 8,5 Mbit/s pour 100 connexions si un sens domine. Si un client envoie et télécharge simultanément, les deux flux mobilisent le débit sortant du VPS. Le quota mensuel affiché correspond au plan du fournisseur. Le débit réel dépend du CPU et du réseau, et le quota de transfert peut dépendre de la durée de service et du solde disponible chez le fournisseur.

Dans **VPN actifs → Modifier les limites**, change les places et le débit à tout moment. Si une place supprimée est occupée, la réduction est refusée. L’agent confirme l’application après une possible brève interruption du trafic public. Pour un ancien agent, exécute une seule fois la commande SSH proposée sur la fiche du VPS.

Windows réserve une place publique à la connexion et la libère à la déconnexion. Sur iOS et Android, réserve ta place dans l’application puis ouvre le tableau de bord pour importer le profil dans WireGuard.

### Rattacher un VPS existant

Garde la page de rattachement ouverte pendant l’installation. Dès que l’agent est prêt, elle ouvre automatiquement la [fiche du VPS dans VPN actifs](docs/cloudvpn-ready.png).

Dans **Administration → Rattacher un VPS**, saisis le nom, l’IPv4 publique, le port UDP, le nombre de places et le débit par client. Ouvre le port dans le pare-feu de l’hébergeur, puis copie la commande dans une session SSH sur le VPS Debian ou Ubuntu, avec les droits root ou sudo. Le jeton d’inscription expire au bout de 15 minutes et ne peut servir qu’une fois. L’agent utilise ensuite une autre authentification pour joindre l’API CloudVPN en HTTPS.

L’installation crée l’interface WireGuard `cvpn-public` avec le port choisi (51821 par défaut) et les sous-réseaux `10.78.0.0/24` et `fd78::/64`. Elle s’arrête si l’interface, le port ou ces réseaux sont déjà utilisés. Le pare-feu utilise son propre service systemd et la règle de routage cible les paquets reçus sur `cvpn-public`. Une sortie IPv4 directe dans la table principale est requise. La clé privée WireGuard est générée sur le VPS. Le VPS apparaît comme prêt après le premier contact de l’agent. En cas d’échec, vérifie `sudo journalctl -u wg-quick@cvpn-public -u cloudvpn-attached-firewall -u cloudvpn-attached-agent -n 80 --no-pager`.

Si une ancienne installation échoue sur `/bin/bash: Permission denied` dans le hook `PostUp`, récupère l’installateur mis à jour depuis `/api/attachments/installer` sur ton API CloudVPN en HTTPS. Exécute-le avec `sudo bash ./installateur-cloudvpn.sh --repair` sur le VPS. Il réutilise la clé et le rattachement existants.

**VPN actifs → Détacher le VPS** révoque ses profils et arrête l’interface dédiée au prochain contact de l’agent. Le rattachement dure jusqu’à cette action. CloudVPN laisse la machine chez son hébergeur, et les fichiers d’installation dédiés restent sur le VPS. Une installation détachée peut être rattachée de nouveau avec une nouvelle commande.

## Facturation et expiration

CloudVPN vérifie les échéances toutes les 15 secondes. Il supprime les VPS qu’il gère à la durée demandée ou à 32 jours d’âge, selon la première échéance. En cas d’échec chez le fournisseur, le service retente la suppression. La date de création et l’échéance sont enregistrées avant l’appel au fournisseur, dans Turso si configuré, ou dans `dashboard.json` sur le volume local. Au démarrage, le service traite les échéances dépassées et reprend les suppressions enregistrées. Si le service est arrêté au moment de l’échéance, le VPS reste actif jusqu’à la reprise du traitement.

**Administration → Solde** affiche le solde et les frais en attente du compte Vultr associé à la clé API. La facturation Hetzner reste disponible dans la console du fournisseur. Les informations du tableau de bord n’incluent pas les frais Fly.io.

Autorise UDP `51820` sur les pare-feu cloud associés aux VPS. CloudVPN configure aussi cette règle dans UFW lorsqu’il est installé sur le VPS. Si la clé Vultr est limitée à certaines adresses IP, l’accès depuis le serveur Fly.io doit être autorisé. Les profils contiennent des clés privées, conserve les fichiers `.conf`, le dossier de données et ses sauvegardes dans un espace privé.

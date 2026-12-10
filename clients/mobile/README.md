# CloudVPN Mobile

Client Expo pour iOS et Android dans le même dépôt que l’API Go. Il utilise par défaut `https://apicloudvpn.c6x.dev`, avec le même compte que le dashboard web. La première version permet de se connecter et de retrouver ses sessions VPS.

## Essayer l’interface

Depuis la racine du dépôt, avec Node.js et pnpm :

```sh
cd clients/mobile
pnpm install
pnpm start
```

- **iOS** : appuie sur `i` dans le terminal pour ouvrir le simulateur iOS installé avec Xcode. Cet essai de l’interface ne nécessite pas d’adhésion Apple Developer.
- **Android** : scanne le QR code avec Expo Go sur ton téléphone, ou appuie sur `a` avec un émulateur Android démarré.
- Pour une autre API HTTPS, définis `EXPO_PUBLIC_API_ORIGIN` avant de lancer Expo.

## Tunnel VPN

Cette version permet de valider l’interface et la connexion à l’API. Le module WireGuard sera intégré dans un build de développement Android, puis dans une extension iOS. Le test du tunnel iOS sur iPhone nécessitera une équipe Apple avec la capacité Network Extensions. Expo Go sert ici à tester l’interface.

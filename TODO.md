# Mises à jour CloudVPN

## Desktop

- [x] Compiler Windows x64 et macOS Apple Silicon sur tag Git vX.Y.Z et publier les deux fichiers avec leurs empreintes dans GitHub Releases.
- [x] Ajouter la route publique de consultation des versions et ses tests Go.
- [ ] Intégrer la branche à main, déployer le backend et vérifier les deux réponses en production.
- [ ] Ajouter dans Electron la recherche au démarrage et le bouton « Rechercher des mises à jour ». Comparer les versions numériques, refuser les rétrogradations et réserver les préversions aux volontaires.
- [ ] Windows — signer l’installateur et vérifier l’identité de l’éditeur et l’intégrité du téléchargement avant toute élévation.
- [ ] Windows — proposer « Plus tard » ou « Installer et redémarrer », différer si le VPN est actif et tester la migration des services, la conservation de la session et la reprise après échec.
- [ ] macOS — après activation Apple Developer, préparer la System Extension pour distribution directe, tester le tunnel, signer avec Developer ID et notariser. Actualiser le nom du paquet, le statut de préversion, les tests et les notes de publication.
- [ ] macOS — intégrer et tester les mises à jour signées de l’application et de son extension.
- [ ] Prévoir le retour à une version fonctionnelle, les canaux stable et bêta, les déploiements progressifs et la gestion des versions minimales depuis le dashboard.

## Mobile

- [ ] Configurer Expo EAS Update avec signature, versions de runtime compatibles et retour arrière pour les corrections JavaScript et ressources autorisées.
- [ ] Android — intégrer Google Play In-App Updates pour les versions natives.
- [ ] iOS — orienter vers l’App Store pour les changements natifs et les nouvelles fonctionnalités. Tester sur TestFlight.

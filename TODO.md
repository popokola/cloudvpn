# Mises à jour CloudVPN

## Desktop

- [x] Compiler Windows x64 et macOS Apple Silicon sur tag Git vX.Y.Z et publier les deux fichiers avec leurs empreintes dans GitHub Releases.
- [x] Ajouter la route publique de consultation des versions et ses tests Go.
- [ ] Intégrer la branche à main, déployer le backend et vérifier les deux réponses en production.
- [x] Limiter GET /api/updates à 10 appels par minute par IP et par instance, toutes cibles confondues.
- [x] Rechercher les mises à jour au démarrage, toutes les six heures et depuis Compte. Refuser les rétrogradations et séparer Windows de la préversion Mac.
- [x] Télécharger sur demande, vérifier SHA-256, demander confirmation et bloquer l’installation si le tunnel est actif.
- [x] Ouvrir Inno Setup sous Windows et remplacer atomiquement la préversion sous macOS.
- [ ] Windows — signer l’installateur et vérifier l’identité de l’éditeur et l’intégrité du téléchargement avant toute élévation.
- [ ] Windows — tester la migration des services, la conservation de la session et la reprise après échec.
- [x] macOS — migrer le fournisseur WireGuardKit vers une System Extension et vérifier le bundle avec `build-native.sh --check`.
- [ ] macOS — après activation Apple Developer, vérifier profils, droits et approbation système. Tester le tunnel, le remplacement et la désactivation. Signer avec Developer ID et notariser.
- [ ] macOS — intégrer l’hôte signé dans la distribution, contrôler son identité avant envoi du profil, puis réactiver le tunnel dans Electron. Actualiser le nom du paquet, le statut de préversion, les tests et les notes de publication.
- [ ] macOS — intégrer et tester les mises à jour signées de l’application et de son extension.
- [ ] Prévoir le retour à une version fonctionnelle, les canaux stable et bêta, les déploiements progressifs et la gestion des versions minimales depuis le dashboard.

## Mobile

- [ ] Configurer Expo EAS Update avec signature, versions de runtime compatibles et retour arrière pour les corrections JavaScript et ressources autorisées.
- [ ] Android — intégrer Google Play In-App Updates pour les versions natives.
- [ ] iOS — orienter vers l’App Store pour les changements natifs et les nouvelles fonctionnalités. Tester sur TestFlight.

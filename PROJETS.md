# Projets à venir

## Cache des photos de canaux

En pause depuis le 23 décembre 2026. La galerie masque la corbeille sur ordinateur, Android et iOS. Les versions de test ont montré que la galerie pouvait télécharger de nouveau les photos dès sa réouverture.

À reprendre avant de réactiver la commande dans **Médias → Photos et vidéos → Canaux**.

- Confirmer la suppression des seules copies locales des photos de canaux. Préserver les messages, les originaux, les fichiers partagés avec des conversations, les vidéos, les vocaux et les documents.
- Vérifier la place libérée, y compris après une synchronisation ou un téléchargement en cours.
- Tester la réouverture de Canaux et Tous après redémarrage, l’arrivée de nouvelles photos et le chargement à la demande dans le fil.
- Harmoniser le comportement sur les trois interfaces. Android mémorise la date du dernier vidage depuis la version 692.

La commande est masquée par `CORBEILLE_CANAUX` dans `src/medias.rs` et `ui/Fil.kt`, et par `corbeilleCanaux` dans `ios/Jasette/Vues/Medias.swift`.

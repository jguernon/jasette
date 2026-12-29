# Assistants personnels sur le serveur Jasette

Le serveur Linux lance un processus Node par compte configuré. Les appareils
utilisent les conversations habituelles de Jasette. Aucun port supplémentaire
ni profil Chrome du propriétaire du serveur n’est nécessaire.

## Installation

Placer ce dossier à côté de `jasette-serveur`, sous le même compte Linux.
Copier aussi `connexion/jasette-connexion-dots.py` dans le dossier frère `connexion`. Dots utilise Python 3, PyGObject, GTK 4 et WebKit 6.0.
Installer Node 22.13 ou plus récent, npm, curl, flock et Google Chrome
avec son bac à sable pour Muse. Dans ce dossier, exécuter `sh installer.sh`. Redémarrer le serveur après la première installation.
Jasette et le serveur doivent utiliser le même dossier de données.

## Connexion

Dans Jasette en mode serveur, ouvrir **Réglages → Comptes → Assistants**.
Choisir **Ajouter** ou **Connecter** sur la ligne de l’assistant voulu.
La connexion peut aussi commencer dans **Nouveau message → Ajouter un assistant**.

- **Grok Bot** utilise le [SDK non officiel](https://github.com/RongleCat/grok-bot-sdk/tree/42c75eb13f24630d1b689629502d4320c4219cdb)
  avec une nouvelle autorisation sur cursor.com. Un seul bot personnel
  admissible doit être présent. Jasette ne conserve que le jeton d’accès
  et la sélection de l’équipe pour cette connexion. À expiration, déconnecter
  puis reconnecter le même bot.
- **Muse** ouvre un profil Chrome dédié. Se connecter, ouvrir un fil personnel
  contenant déjà un message envoyé et confirmer le fil dans la boîte de dialogue.
  Les sélecteurs s'appuient sur les observations publiques de
  [muse-chat-mcp](https://github.com/muoiplus/muse-chat-mcp).
  La session doit rester utilisable en mode sans fenêtre. Sur systemd,
  la première connexion active `jasette-muse.socket` pour le compte du serveur.
  Pour une session déjà enregistrée, `sh muse-service.sh` installe le même
  service sans nouvelle connexion. Le serveur communique avec le navigateur
  par le socket privé `serveur/muse/relais.sock` (0600). Le processus Chrome
  conserve son bac à sable et dispose de son propre répertoire temporaire.
  En cas d’échec, `serveur/muse/etat.txt` indique la dernière étape en erreur
  sans enregistrer le contenu de la conversation.
- **ChatGPT Dots** utilise la même session que le parcours intégré de Jasette.
  Si le Dot est déjà connecté, la ligne affiche son état sans demander une
  nouvelle connexion. Sinon, se connecter dans la fenêtre dédiée et choisir
  **Relier mon Dot**. La déconnexion concerne tous les appareils et conserve
  le fil. Jasette communique avec le serveur par le socket local privé
  `serveur/dots.sock`.

L’écriture est activée après lecture du fil par le serveur. Les identifiants
de fil restent associés à l’historique après une déconnexion pour éviter de
mélanger deux comptes. Déconnecter supprime la session locale. Pour révoquer
une autorisation à la source, utiliser les réglages du fournisseur.

## Limites du prototype

Grok et Muse prennent en charge le texte. Le relais interroge le fil toutes
les cinq secondes et lit au plus 50 réponses récentes par cycle. Une longue
coupure peut laisser des trous. Les messages envoyés dans l’application du
fournisseur ne sont pas importés comme messages sortants. Muse confirme
l’apparition du texte dans la page, sans accusé de livraison réseau. Une
modification de l’interface, une réponse en cours de rédaction ou une
demande de confirmation peuvent interrompre le relais. Les identifiants
Muse sont déduits du texte et de son occurrence dans la page visible.

Exécuter `node --test relais.test.mjs` ici et `go test ./...` dans
`serveur`. Les tests n’utilisent aucun compte réel.

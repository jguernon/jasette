# Suppressions dans Jasette

Ce relevé décrit le code vérifié avec des données fictives. Les applications
d’origine ne transmettent pas toutes les suppressions. La disparition d’un
élément dans une page partielle ne suffit pas à prouver son effacement.

## Quel bouton utiliser ?

- **Masquer dans Jasette** range le fil dans la corbeille de Jasette. Ce choix
  est réversible. Vider la corbeille ne supprime rien chez le fournisseur.
- **Supprimer sur…** demande, après confirmation, le retrait du fil de ton
  compte Google Messages, Messenger ou Instagram. Les autres participants
  peuvent conserver leur copie. Le client attend la réponse du pont.
- **Retirer un message** peut le retirer pour tout le monde. Les délais et
  les autorisations du service restent applicables.
- Le **nettoyage automatique** est une autre fonction. Il traite les messages
  du compte sur les services compatibles. Un drapeau protège du nettoyage
  configuré pour le respecter. Il ne bloque pas une suppression dans l’autre app.

## Vérification par pont

La colonne centrale identifie les signaux que le pont sait traiter, quand
le service les fournit et que le pont peut retrouver le message. La dernière
colonne décrit les actions prises en charge par le code. Un tiret indique
qu’aucune suppression distante manuelle n’est proposée pour ce cas.

| Service | Application d’origine vers Jasette | Jasette vers le service |
|---|---|---|
| Google Messages | Message supprimé, conversation supprimée ou envoyée à la corbeille | Fil du compte et du téléphone jumelé. Nettoyage automatique possible. |
| Messenger | Retrait de message ou suppression du fil | Fil du compte si l’identifiant Facebook est disponible |
| Instagram | Retrait de message ou suppression du fil | Retrait du fil de la boîte du compte |
| Threads | Retrait du message | Retrait de ses propres messages. Effacer un brouillon de fil reste local. |
| WhatsApp | Révocation, suppression pour soi et suppression du fil identifié | Nettoyage automatique sur l’historique connu du pont. Pas de suppression manuelle du fil. |
| Signal | Retrait pour tous, suppression pour soi avec identifiants reconnus, suppression complète d’un fil identifié | — |
| X | Événement de suppression d’un message | — |
| Telegram | Identifiants de messages retirés dans une discussion ou un canal | Nettoyage automatique en privé et groupes classiques |
| Bluesky | Événement ou marqueur de message retiré | — |
| Discord | Suppression simple ou groupée, disparition de salons | — |
| Reddit | Retrait de message, sortie d’un salon | — |
| TikTok | Retrait envoyé par le service | — |
| LinkedIn | Retrait de message, suppression du fil signalée | — |
| Slack | Suppression de message ou fermeture du canal | Retrait de ses propres messages |
| GroupMe | Événement de suppression et historique | Retrait de ses propres messages |
| IRC | Retrait si le serveur prend en charge REDACT | Retrait selon les capacités du serveur. Quitter un salon conserve l’historique distant. |
| Matrix | Caviardage d’un événement | Caviardage de ses messages selon les droits |
| Mastodon | Événement de suppression de publication | Retrait de ses publications. Le retrait d’une conversation de la liste ne supprime pas les publications. |
| XMPP | Rétractation reçue | Retrait selon la prise en charge de XEP-0424 |
| Zulip | Suppression de message | Retrait selon les règles de l’organisation |
| Snapchat | Pas de signal fiable identifié pour un message ordinaire | — |
| iMessage | Message dont le retrait est inscrit dans la base du Mac | — |

### Cas à part

- **SMS et MMS locaux sur Android** — La version complète relit le fournisseur
  du téléphone. La suppression se fait dans l’application SMS par défaut.
  Le raccourci ouvre cette application sans envoyer de message. Pour un groupe,
  il ouvre sa liste plutôt que de cibler un seul destinataire. La version Play
  ne lit pas la base SMS locale. Les messages Seca Link ne sont pas des SMS.
- **Assistants** — Aucun contrat de suppression bidirectionnelle de l’historique
  distant n’a été établi pour Dots, Grok ou Muse. Retirer la conversation dans
  Jasette ne garantit aucun effacement auprès du fournisseur.

## Portée des essais

Les tests du serveur simulent un message supprimé, une ancienne mise à jour
qui arrive en retard et un fil supprimé, avec deux clients sur chaque route.
Ils vérifient que le même identifiant dans un autre fil reste intact. Des
tests locaux couvrent les statuts Google Messages et les caches SQLite de
WhatsApp et Signal. Il reste à vérifier sur des comptes de test la livraison
effective des événements, le retour après une longue déconnexion et les
effacements partiels comme « Vider la discussion » sur WhatsApp.

Le cache du serveur garde des identifiants de suppression dans sa fenêtre
d’historique. Ce mécanisme ne garantit pas l’effacement des sauvegardes,
des fichiers exportés, des citations déjà envoyées ou des copies d’autres
personnes. Une version plus ancienne du client peut afficher « Message retiré ».
